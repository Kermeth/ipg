package app

import (
	"context"
	"encoding/json"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// ProposalView is the review panel.
type ProposalView struct {
	Pending []ProposalEntry `json:"pending"`
}

// ProposalEntry is one thing waiting to be ruled on, with the payload already unpacked.
//
// Unpacked here rather than parsed in the frontend: the payload's shape belongs to its kind
// and both halves of that knowledge should live in one place, which is Go — the frontend
// renders fields, it does not decide what a place proposal contains.
type ProposalEntry struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Source string `json:"source"`
	AtTurn int    `json:"atTurn"`
	Reason string `json:"reason"`

	// Name is the thing being proposed: a place's name, an item's name, an objective's title.
	// Editable in the review, which is the whole difference between this and a yes/no.
	Name string `json:"name"`
	// Holder is who an item would go to, by name. Empty for the other kinds.
	Holder string `json:"holder"`
	// Lost marks an item the scene said was destroyed, spent or left behind.
	Lost bool `json:"lost"`
	// ObjectiveID and Status carry a proposed close: which quest, and to what.
	ObjectiveID string `json:"objectiveId"`
	Status      string `json:"status"`
	// Detail is what happens when a threat arrives, why a quest matters, or the chronicler's
	// note on why a stage is over. Empty for the other kinds.
	Detail string `json:"detail"`
	// NextStep is a proposed quest's first concrete move. Empty for the other kinds.
	NextStep string `json:"nextStep"`
	// StageID is which stretch of the arc a stage proposal would finish. Empty for the other
	// kinds, and it is NOT editable in the review — the player may reword what they are
	// accepting, but which stage is being closed is a fact about the campaign rather than a
	// field, and an editable one would let a click land on a stretch nobody was reading about.
	StageID string `json:"stageId"`
	// Description and Conditions are a proposed place's, and both are editable in the
	// review — which is the whole difference between this and letting a model write to the
	// world. A condition here is a rider on every roll made in that room.
	Description string   `json:"description"`
	Conditions  []string `json:"conditions"`
}

// AcceptProposal turns a proposal into a real row, with whatever the player corrected.
//
// Named apart from the reader's AcceptInput: they are both "the player said yes to what an
// agent suggested", and every service is in package main, so one of them has to say which.
type AcceptProposal struct {
	CampaignID string `json:"campaignId"`
	ID         string `json:"id"`
	// Name is the corrected name or title. Empty keeps what was proposed.
	Name string `json:"name"`
	// Description is a proposed PLACE's, corrected, and a proposed QUEST's detail. Empty keeps
	// what was proposed, which is the same rule Name follows — a player who did not touch the
	// field has not asked for it to be blank.
	//
	// One field for two kinds because the review panel has one textarea, and the two are the
	// same thing from the panel's side: the editable prose this proposal carries. Which column
	// it lands in is the accept branch's business.
	Description string `json:"description"`
	// Conditions is what the player left ticked on a proposed place. Nil keeps what was
	// proposed; an EMPTY non-nil slice is the player having removed all of them, which has
	// to be tellable from not having touched it — a condition is a rider on every roll made
	// in that room, so "I do not want any" must be expressible.
	Conditions []string `json:"conditions"`
}

// ProposalService is the review: what agents suggested, and what the player did about it.
//
// It is the only place a proposal becomes a row, and it writes the row FIRST and resolves the
// proposal second — a resolve that lands with no row would lose the suggestion silently,
// whereas a row with an unresolved proposal shows up again in the review and is dismissed in
// one click.
type ProposalService struct {
	st *store.Store
}

// NewProposalService builds the service.
func NewProposalService(st *store.Store) *ProposalService { return &ProposalService{st: st} }

// View lists what is waiting.
func (s *ProposalService) View(ctx context.Context, campaignID string) (ProposalView, error) {
	pending, err := s.st.PendingProposals(ctx, campaignID)
	if err != nil {
		return ProposalView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	out := ProposalView{Pending: make([]ProposalEntry, 0, len(pending))}
	for _, p := range pending {
		out.Pending = append(out.Pending, entryForProposal(p))
	}
	return out, nil
}

// Dismiss says no. The row is kept rather than deleted, so a model suggesting the same tavern
// at every scene end is visibly doing that.
func (s *ProposalService) Dismiss(ctx context.Context, campaignID, id string) error {
	if err := s.st.ResolveProposal(ctx, campaignID, id, store.ProposalDismissed); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// Accept turns a proposal into a real row.
//
// The name is revalidated even though it came from a validator, because the player may have
// edited it — and an editable review whose edits skip validation is a validator with a hole
// in it.
//
// A proposed close is the only kind that does not create anything: it changes an objective
// the campaign already holds. Everything else is a new row that nothing but this call makes.
func (s *ProposalService) Accept(ctx context.Context, in AcceptProposal) error {
	p, err := s.st.Proposal(ctx, in.CampaignID, in.ID)
	if err != nil {
		return codedStorageErr(err)
	}
	if p.Status != store.ProposalPending {
		return apperr.New(apperr.CodeInvalidInput, "that has already been ruled on")
	}
	c, err := s.st.Campaign(ctx, in.CampaignID)
	if err != nil {
		return codedStorageErr(err)
	}
	entry := entryForProposal(p)
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = entry.Name
	}

	switch p.Kind {
	case store.ProposalPlace:
		place := agents.ProposedPlaceName(name)
		// The player's corrections win, and an untouched field keeps what was proposed —
		// Name's rule. Conditions are nil-versus-empty rather than length-checked, because
		// removing every one of them is a thing a player must be able to say.
		description := strings.TrimSpace(entry.Description)
		if d := strings.TrimSpace(in.Description); d != "" {
			description = d
		}
		conditions := entry.Conditions
		if in.Conditions != nil {
			conditions = in.Conditions
		}
		if place == "" {
			return apperr.New(apperr.CodeInvalidInput, "that is not a place name")
		}
		created, err := s.st.CreatePlace(ctx, in.CampaignID, store.NewPlace{
			// Ephemeral: the story invented it, and nothing has committed to keeping it yet.
			// Editing it in the Places tab is what promotes it, exactly as with a walk-on.
			Name: place, Description: description,
			Ephemeral: true, CreatedTurn: c.TurnCounter,
		})
		if err != nil {
			return apperr.Wrap(apperr.CodeInvalidInput, err)
		}
		// Re-validated here rather than trusted from the panel, exactly as AcceptPlaces does
		// and for its reason: the frontend is ours, and a place condition is a rider on every
		// roll made in that room. NormalizePlaceCondition is the authored path — campaign
		// scope, and the catalog overruling the polarity — because accepting a proposal is
		// the player authoring it.
		for _, slug := range conditions {
			tag, ok := rules.NormalizePlaceCondition(rules.Tag{
				Slug: slug, OwnerID: created.ID,
			}, c.NarrativeLang)
			if !ok {
				continue
			}
			tag.CreatedTurn = c.TurnCounter
			if _, err := s.st.AddTag(ctx, in.CampaignID, tag); err != nil {
				return apperr.Wrap(apperr.CodeStorage, err)
			}
		}

	case store.ProposalItem:
		item := agents.ProposedItemName(name)
		if item == "" {
			return apperr.New(apperr.CodeInvalidInput, "that is not an item name")
		}
		holder, err := s.holderID(ctx, in.CampaignID, entry.Holder)
		if err != nil {
			return err
		}
		// No grant and a quantity of one. A model that decides an item is worth +1 has
		// decided the difficulty of every future roll, so the mechanical half is left empty
		// for the player to fill in on the sheet.
		if _, err := s.st.CreateItem(ctx, in.CampaignID, store.NewItem{
			OwnerID: holder, Name: item, Kind: store.ItemGear,
			Qty: 1, CreatedTurn: c.TurnCounter,
		}); err != nil {
			return apperr.Wrap(apperr.CodeInvalidInput, err)
		}

	case store.ProposalObjective:
		objective, err := s.st.Objective(ctx, in.CampaignID, entry.ObjectiveID)
		if err != nil {
			return codedStorageErr(err)
		}
		if entry.Status != store.GoalAchieved && entry.Status != store.GoalAbandoned {
			return apperr.New(apperr.CodeInvalidInput, "an objective closes as achieved or abandoned")
		}
		objective.Status = entry.Status
		if entry.Status == store.GoalAchieved {
			objective.Progress = store.ProgressMax
		}
		if err := s.st.UpdateObjective(
			ctx, in.CampaignID, objective, c.TurnCounter,
			store.MovedByPlayer, "accepted the chronicler's "+entry.Status,
		); err != nil {
			return apperr.Wrap(apperr.CodeInvalidInput, err)
		}

	case store.ProposalQuest:
		// The same gate AcceptCanon and ObjectiveService.Save use, re-run because the review
		// lets the player edit the title and an edited one is untrusted input like any other.
		title := agents.ProposedObjectiveTitle(name)
		if title == "" {
			return apperr.New(apperr.CodeInvalidInput, "that is not an objective title")
		}
		pc, err := s.st.PlayerCharacter(ctx, in.CampaignID)
		if err != nil {
			return codedStorageErr(err)
		}
		// Created at NO progress and with no place, which is the proposed item's rule wearing
		// different clothes: a model that decided a quest was already half done would have
		// decided the shape of the next three scenes, exactly as one that set a clock would
		// have decided how long the campaign has.
		// The player's correction wins, and an untouched field keeps what was proposed —
		// Name's rule and Description's.
		detail := entry.Detail
		if edited := strings.TrimSpace(in.Description); edited != "" {
			detail = edited
		}
		if _, err := s.st.CreateObjective(ctx, in.CampaignID, store.NewObjective{
			OwnerID: pc.ID, Title: title,
			Detail: detail, NextStep: entry.NextStep,
			CreatedTurn: c.TurnCounter,
		}); err != nil {
			return apperr.Wrap(apperr.CodeInvalidInput, err)
		}

	case store.ProposalStage:
		// The campaign's spine moving on, and the ONE place it can. Nothing else in the app
		// advances an arc: not the chronicler, which proposes this, and not the planner, which
		// is shown the current stage and never the ones after it.
		if _, err := s.st.AdvanceArc(ctx, in.CampaignID, entry.StageID, c.TurnCounter); err != nil {
			return codedStorageErr(err)
		}

	case store.ProposalThreat:
		// ProposedItemName's licence rather than ProposedName's: a threat's name is often a
		// description, and "the thing in the flooded levels" is exactly what it should be
		// called. Re-validated here as well as in the chronicler, because the review lets
		// the player edit the name and an edited one is untrusted input like any other.
		threat := agents.ProposedItemName(name)
		if threat == "" {
			return apperr.New(apperr.CodeInvalidInput, "that is not a threat name")
		}
		// The DEFAULT clock, and no entity. A model that set the clock would be deciding
		// how many scenes the campaign has before the monster arrives, which is the same
		// arithmetic argument that keeps a grant off a proposed item; and pointing one at a
		// character promotes that character permanently, which is a commitment the player
		// makes in the World tab rather than by clicking accept.
		if _, err := s.st.CreateThreat(ctx, in.CampaignID, store.NewThreat{
			Name: threat, Detail: entry.Detail,
			Segments: store.DefaultSegments, CreatedTurn: c.TurnCounter,
		}); err != nil {
			return apperr.Wrap(apperr.CodeInvalidInput, err)
		}

	default:
		return apperr.New(apperr.CodeInvalidInput, "nothing can accept that yet")
	}

	// Resolved AFTER the row exists. The other order loses the suggestion when the write
	// fails; this one leaves it in the review, where one click clears it.
	if err := s.st.ResolveProposal(ctx, in.CampaignID, in.ID, store.ProposalAccepted); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// holderID resolves an item's holder by name, since the payload carries what the chronicler
// was allowed to say rather than a store id.
func (s *ProposalService) holderID(ctx context.Context, campaignID, name string) (string, error) {
	if pc, err := s.st.PlayerCharacter(ctx, campaignID); err == nil && agents.SameName(pc.Name, name) {
		return pc.ID, nil
	}
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeStorage, err)
	}
	for _, npc := range npcs {
		if agents.SameName(npc.Name, name) {
			return npc.ID, nil
		}
	}
	// The holder was on the whitelist when the proposal was written and is not now — deleted
	// between scene end and the review, or forgotten as a walk-on. Refused rather than given
	// to somebody else.
	return "", apperr.New(apperr.CodeNotFound, "nobody by that name is in the cast any more")
}

// entryForProposal unpacks a payload into the shape the panel renders.
//
// A payload that will not parse still produces an entry, with whatever fields survived. The
// row exists and the player is entitled to dismiss it; refusing to render it would leave
// something in the review that nothing could ever clear.
func entryForProposal(p store.Proposal) ProposalEntry {
	entry := ProposalEntry{
		ID: p.ID, Kind: p.Kind, Source: p.Source, AtTurn: p.AtTurn, Reason: p.Reason,
	}
	var payload struct {
		Name        string   `json:"name"`
		Title       string   `json:"title"`
		Holder      string   `json:"holder"`
		Lost        bool     `json:"lost"`
		ObjectiveID string   `json:"objectiveId"`
		Status      string   `json:"status"`
		Detail      string   `json:"detail"`
		NextStep    string   `json:"nextStep"`
		StageID     string   `json:"stageId"`
		Intent      string   `json:"intent"`
		Note        string   `json:"note"`
		Description string   `json:"description"`
		Conditions  []string `json:"conditions"`
	}
	if err := json.Unmarshal([]byte(p.Payload), &payload); err != nil {
		return entry
	}
	entry.Name = payload.Name
	if entry.Name == "" {
		entry.Name = payload.Title
	}
	entry.Holder, entry.Lost = payload.Holder, payload.Lost
	entry.ObjectiveID, entry.Status = payload.ObjectiveID, payload.Status
	entry.Detail = payload.Detail
	entry.NextStep = payload.NextStep
	entry.StageID = payload.StageID
	entry.Description, entry.Conditions = payload.Description, payload.Conditions
	// A stage carries its intent as the thing to show, since a stretch of a story has no name.
	if entry.Kind == store.ProposalStage {
		entry.Name = payload.Intent
		if entry.Detail == "" {
			entry.Detail = payload.Note
		}
	}
	return entry
}
