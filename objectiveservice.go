package main

import (
	"context"
	"fmt"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/store"
)

// ObjectiveView is what the objectives panel renders.
type ObjectiveView struct {
	Objectives []ObjectiveEntry `json:"objectives"`
	// Statuses is the goal vocabulary, from Go so the UI keeps no copy. It is npc_state's and
	// factions' vocabulary verbatim — a fifth list meaning the same four things is how a
	// codebase acquires two words for one state.
	Statuses []string `json:"statuses"`
	// Places lets an objective be pinned to somewhere, and gives the panel names to show.
	Places []store.Place `json:"places"`
	// Movements is the audit trail, newest first: what was proposed beside what landed.
	Movements []store.ObjectiveMovement `json:"movements"`
	// MaxProgress is the top rung, so the UI does not hardcode the height of the ladder.
	MaxProgress int `json:"maxProgress"`
}

// ObjectiveEntry is one objective plus what the screen needs to show about it.
type ObjectiveEntry struct {
	store.Objective
	// ProgressWord is the rung as the MODEL sees it. Shown to the player too, so the panel
	// and the prompt cannot describe the same objective differently.
	ProgressWord string `json:"progressWord"`
	// PlaceName resolves PlaceID for display; empty when it is pinned nowhere.
	PlaceName string `json:"placeName"`
}

// ObjectiveInput creates or edits an objective.
type ObjectiveInput struct {
	CampaignID string `json:"campaignId"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	Detail     string `json:"detail"`
	Status     string `json:"status"`
	Progress   int    `json:"progress"`
	NextStep   string `json:"nextStep"`
	PlaceID    string `json:"placeId"`
}

// ObjectiveService owns what the player is working on.
//
// The player's, today. objectives.owner_id is free text so an NPC or a faction can hold one
// too, and only the reads would have to change when they do.
type ObjectiveService struct {
	st *store.Store
}

// NewObjectiveService builds the service.
func NewObjectiveService(st *store.Store) *ObjectiveService { return &ObjectiveService{st: st} }

// View loads the objectives panel.
func (s *ObjectiveService) View(ctx context.Context, campaignID string) (ObjectiveView, error) {
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return ObjectiveView{}, codedStorageErr(err)
	}
	objectives, err := s.st.Objectives(ctx, campaignID, pc.ID)
	if err != nil {
		return ObjectiveView{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	places, err := s.st.Places(ctx, campaignID)
	if err != nil {
		places = []store.Place{}
	}
	names := make(map[string]string, len(places))
	for _, p := range places {
		names[p.ID] = p.Name
	}

	entries := make([]ObjectiveEntry, 0, len(objectives))
	for _, o := range objectives {
		entries = append(entries, ObjectiveEntry{
			Objective:    o,
			ProgressWord: agents.ProgressWord(o.Progress),
			PlaceName:    names[o.PlaceID],
		})
	}

	movements, err := s.st.ObjectiveLog(ctx, campaignID, 30)
	if err != nil {
		movements = []store.ObjectiveMovement{}
	}
	return ObjectiveView{
		Objectives: entries, Statuses: store.ValidGoalStatuses(),
		Places: places, Movements: movements, MaxProgress: store.ProgressMax,
	}, nil
}

// Save adds an objective or edits one.
//
// The title goes through agents.ProposedObjectiveTitle even though a person typed it, for the
// reason a place name and an item name do: one validator, one answer, and the same answer
// whether the row came from a player or from a proposal. An objective is a PHRASE with a verb
// in it, so that validator is neither ProposedName nor ProposedItemName — it allows ten words
// and only capitalises the first letter, because title-casing a phrase makes a headline.
func (s *ObjectiveService) Save(ctx context.Context, in ObjectiveInput) (store.Objective, error) {
	title := agents.ProposedObjectiveTitle(in.Title)
	if title == "" {
		return store.Objective{}, apperr.New(apperr.CodeInvalidInput, "that is not an objective")
	}
	c, err := s.st.Campaign(ctx, in.CampaignID)
	if err != nil {
		return store.Objective{}, codedStorageErr(err)
	}

	if in.ID == "" {
		pc, err := s.st.PlayerCharacter(ctx, in.CampaignID)
		if err != nil {
			return store.Objective{}, codedStorageErr(err)
		}
		o, err := s.st.CreateObjective(ctx, in.CampaignID, store.NewObjective{
			OwnerID: pc.ID, Title: title, Detail: in.Detail,
			NextStep: in.NextStep, PlaceID: in.PlaceID, CreatedTurn: c.TurnCounter,
		})
		if err != nil {
			return store.Objective{}, apperr.Wrap(apperr.CodeInvalidInput, err)
		}
		return o, nil
	}

	existing, err := s.st.Objective(ctx, in.CampaignID, in.ID)
	if err != nil {
		return store.Objective{}, codedStorageErr(err)
	}
	proposed := fmt.Sprintf("status=%s progress=%d", in.Status, in.Progress)
	existing.Title = title
	existing.Detail = in.Detail
	existing.NextStep = in.NextStep
	existing.PlaceID = in.PlaceID
	if in.Status != "" {
		existing.Status = in.Status
	}
	existing.Progress = in.Progress
	if err := s.st.UpdateObjective(
		ctx, in.CampaignID, existing, c.TurnCounter, store.MovedByPlayer, proposed,
	); err != nil {
		return store.Objective{}, apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	return existing, nil
}

// Advance moves an objective one rung, up or down, and records who did it.
//
// Its own method rather than a Save carrying the whole row, because nudging progress is the
// operation that happens during play and it should not need the objective's whole description
// on the wire to do it.
func (s *ObjectiveService) Advance(ctx context.Context, campaignID, objectiveID string, delta int) (store.Objective, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return store.Objective{}, codedStorageErr(err)
	}
	o, err := s.st.Objective(ctx, campaignID, objectiveID)
	if err != nil {
		return store.Objective{}, codedStorageErr(err)
	}
	proposed := fmt.Sprintf("progress %+d from %d", delta, o.Progress)
	o.Progress += delta
	if err := s.st.UpdateObjective(
		ctx, campaignID, o, c.TurnCounter, store.MovedByPlayer, proposed,
	); err != nil {
		return store.Objective{}, apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	// Re-read so the caller sees the clamped value rather than what it asked for.
	return s.st.Objective(ctx, campaignID, objectiveID)
}

// Close marks an objective achieved or abandoned.
//
// Completing a quest is the payload of the whole system, so this is a player action with a
// method of its own and no path from an agent to it. When the chronicler is wired in it will
// propose these rather than apply them, for the same reason: a model firing it unattended will
// fire it wrong, and unlike a disposition swing it is not reversible in the player's head.
func (s *ObjectiveService) Close(ctx context.Context, campaignID, objectiveID, status string) error {
	if status != store.GoalAchieved && status != store.GoalAbandoned {
		return apperr.New(apperr.CodeInvalidInput, "an objective closes as achieved or abandoned")
	}
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return codedStorageErr(err)
	}
	o, err := s.st.Objective(ctx, campaignID, objectiveID)
	if err != nil {
		return codedStorageErr(err)
	}
	o.Status = status
	if status == store.GoalAchieved {
		o.Progress = store.ProgressMax
	}
	if err := s.st.UpdateObjective(
		ctx, campaignID, o, c.TurnCounter, store.MovedByPlayer, "close as "+status,
	); err != nil {
		return apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	return nil
}

// Reopen puts a closed objective back into play.
func (s *ObjectiveService) Reopen(ctx context.Context, campaignID, objectiveID string) error {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return codedStorageErr(err)
	}
	o, err := s.st.Objective(ctx, campaignID, objectiveID)
	if err != nil {
		return codedStorageErr(err)
	}
	o.Status = store.GoalActive
	if err := s.st.UpdateObjective(
		ctx, campaignID, o, c.TurnCounter, store.MovedByPlayer, "reopen",
	); err != nil {
		return apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	return nil
}

// Drop deletes an objective outright. Its log entries stay: they are the record of what
// happened to it, and outliving the row is the point of keeping one.
func (s *ObjectiveService) Drop(ctx context.Context, campaignID, objectiveID string) error {
	if err := s.st.DeleteObjective(ctx, campaignID, objectiveID); err != nil {
		return codedStorageErr(err)
	}
	return nil
}
