package app

import (
	"context"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/canon"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// CanonBudget is the token ceiling for the always-injected canon block.
//
// Canon leads every prompt and never decays, so an unbounded world bible would steadily
// crowd out memory. The authoring UI shows usage against this so the cost is visible while
// writing rather than discovered as degraded play.
const CanonBudget = 600

// CanonView is everything the world-building screen renders.
type CanonView struct {
	Rules    []store.WorldRule `json:"rules"`
	Factions []store.Faction   `json:"factions"`
	// Preview is the assembled block exactly as the model will see it, with its budget
	// accounting.
	Preview canon.Block `json:"preview"`
	// RuleKinds and GoalStatuses come from Go so the UI keeps no copy of the vocabulary.
	RuleKinds    []string `json:"ruleKinds"`
	GoalStatuses []string `json:"goalStatuses"`
	// ActionKinds is what a rider's "the action is one of" may contain.
	//
	// It reaches the UI as a list because the field used to be free text, and a typo in it
	// was an invisible no-op: the rule saved, showed as active, and never fired. The engine
	// matches these keys exactly, so the author must pick from them rather than spell them.
	ActionKinds []string `json:"actionKinds"`
	// Contradictions the plot checker raised, awaiting review. Suggestions only: nothing is
	// rewritten or blocked on their account.
	Contradictions []store.Contradiction `json:"contradictions"`
	// Summaries are the campaign's memory of earlier scenes, newest last.
	Summaries []store.Summary `json:"summaries"`
	// Arc is the campaign's spine, the zero value when it has none.
	//
	// It belongs on this view rather than its own because it is CANON: authored, never
	// decaying, never summarised away, and edited in the same tab as the world rules it sits
	// beside. The whole of it reaches the screen — premise and every stage — unlike the
	// planner and the chronicler, which are shown only the stage the campaign is in.
	Arc store.StoryArc `json:"arc"`
}

// TenetInput adds an article to a faction's code.
type TenetInput struct {
	FactionID string `json:"factionId"`
	Text      string `json:"text"`
	Weight    int    `json:"weight"`
}

// StandingInput sets the player's reputation with a faction.
type StandingInput struct {
	CampaignID string `json:"campaignId"`
	FactionID  string `json:"factionId"`
	Value      int    `json:"value"`
	Reason     string `json:"reason"`
}

// CanonService owns authored world rules and factions.
type CanonService struct {
	st       *store.Store
	settings *SettingsService
	// queues is the per-campaign work queue, shared with play. Composing canon is two model
	// calls, so it must not overlap a turn — and is refused rather than queued if one is
	// running, which is why that refusal comes back as data.
	queues *modelQueues
}

// NewCanonService builds the service. It borrows SettingsService for the KoboldCpp client so
// token counts use the loaded model's own tokeniser when one is reachable.
func NewCanonService(st *store.Store, settings *SettingsService, queues *modelQueues) *CanonService {
	return &CanonService{st: st, settings: settings, queues: queues}
}

// View returns the campaign's canon with a live preview of the prompt block.
func (s *CanonService) View(ctx context.Context, campaignID string) (CanonView, error) {
	worldRules, err := s.st.WorldRules(ctx, campaignID)
	if err != nil {
		return CanonView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	factions, err := s.st.Factions(ctx, campaignID)
	if err != nil {
		return CanonView{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// canon.Estimate, NOT the model's own tokeniser, and the reversal is the point. This block
	// is a PREVIEW of what play will send, and play sends what canon.Build produces under
	// canon.Estimate (prompts.go, sceneclose.go, worldtick.go all pass it explicitly, because
	// a round trip per entry inside a turn is not a cost worth paying for an accounting
	// nicety). Counting here with the real tokeniser made the preview more accurate about
	// tokens and WRONG about the only question it is asked: whether this canon will fit.
	// Estimate errs high at ~3.5 chars a token against a real ~4, so the preview said eight
	// rules fit and the turn quietly sent six, with the omitted count on screen saying nothing
	// was dropped. Same counter both sides; the preview is now exact by construction.
	block, err := canon.Build(entriesFor(worldRules, factions), CanonBudget, canon.Estimate)
	if err != nil {
		return CanonView{}, apperr.Wrap(apperr.CodeInternal, err)
	}

	contradictions, err := s.st.OpenContradictions(ctx, campaignID)
	if err != nil {
		return CanonView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	summaries, err := s.st.Summaries(ctx, campaignID, store.LevelScene, 12)
	if err != nil {
		return CanonView{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// Best-effort: a spine that cannot be read costs the World tab one panel, and failing the
	// whole view over it would cost the author their canon.
	arc, _, _ := s.st.Arc(ctx, campaignID)

	return CanonView{
		Rules: worldRules, Factions: factions, Preview: block,
		RuleKinds: store.ValidRuleKinds(), GoalStatuses: store.ValidGoalStatuses(),
		ActionKinds:    rules.ActionKinds(),
		Contradictions: contradictions, Summaries: summaries,
		Arc: arc,
	}, nil
}

// SaveArc rewrites the spine's own two fields, which is the author editing what a model drafted.
//
// The stages are edited one at a time by SaveArcStage rather than replaced wholesale, because
// replacing them would mean re-deciding which one the campaign is IN — and a player fixing a
// typo in the premise must not silently move the story back to the beginning.
func (s *CanonService) SaveArc(ctx context.Context, campaignID, arcID, title, premise string) (CanonView, error) {
	if err := s.st.SetArcPremise(ctx, campaignID, arcID, title, premise); err != nil {
		return CanonView{}, codedStorageErr(err)
	}
	return s.View(ctx, campaignID)
}

// SaveArcStage rewrites one stage.
func (s *CanonService) SaveArcStage(ctx context.Context, campaignID, stageID, intent, endsWhen string) (CanonView, error) {
	if err := s.st.SetArcStage(ctx, campaignID, stageID, intent, endsWhen); err != nil {
		return CanonView{}, codedStorageErr(err)
	}
	return s.View(ctx, campaignID)
}

// AdvanceStage moves the campaign on to the next stretch of its arc, by hand.
//
// The player's own copy of what a stage proposal does. It exists because the chronicler will
// sometimes miss a stretch ending — the whole prompt is biased toward "not yet", deliberately —
// and a spine nobody can move except by waiting for a model to notice is a spine that stalls.
func (s *CanonService) AdvanceStage(ctx context.Context, campaignID, stageID string) (CanonView, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return CanonView{}, codedStorageErr(err)
	}
	if _, err := s.st.AdvanceArc(ctx, campaignID, stageID, c.TurnCounter); err != nil {
		return CanonView{}, codedStorageErr(err)
	}
	return s.View(ctx, campaignID)
}

// DismissContradiction marks a flagged continuity problem as reviewed.
//
// The player decides, always. The checker raises the question; it never answers it.
func (s *CanonService) DismissContradiction(ctx context.Context, campaignID, id string) (CanonView, error) {
	if err := s.st.DismissContradiction(ctx, id); err != nil {
		return CanonView{}, codedStorageErr(err)
	}
	return s.View(ctx, campaignID)
}

// entriesFor flattens active rules and every faction's tenets into one weighted list.
// Inactive rules are excluded: switching a rule off must remove it from the prompt as well
// as from the engine.
func entriesFor(rules []store.WorldRule, factions []store.Faction) []canon.Entry {
	out := make([]canon.Entry, 0, len(rules)+len(factions))
	for _, r := range rules {
		if !r.Active {
			continue
		}
		out = append(out, canon.Entry{Kind: r.Kind, Text: r.Text, Weight: r.Weight})
	}
	for _, f := range factions {
		for _, t := range f.Tenets {
			out = append(out, canon.Entry{
				Kind: "tenet", Text: t.Text, Weight: t.Weight, Source: f.Name,
			})
		}
	}
	return out
}

// SaveRule creates or updates a world rule, returning the refreshed view so the preview and
// its budget update in the same round trip.
func (s *CanonService) SaveRule(ctx context.Context, r store.WorldRule) (CanonView, error) {
	var err error
	if r.ID == "" {
		_, err = s.st.CreateWorldRule(ctx, r)
	} else {
		err = s.st.UpdateWorldRule(ctx, r)
	}
	if err != nil {
		// Validation failures here are authoring mistakes, not storage faults: an inert
		// rider, a weight out of range, an unknown kind.
		return CanonView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	return s.View(ctx, r.CampaignID)
}

// DeleteRule removes a rule outright.
func (s *CanonService) DeleteRule(ctx context.Context, campaignID, ruleID string) (CanonView, error) {
	if err := s.st.DeleteWorldRule(ctx, ruleID); err != nil {
		return CanonView{}, codedStorageErr(err)
	}
	return s.View(ctx, campaignID)
}

// SaveFaction creates or updates a faction.
func (s *CanonService) SaveFaction(ctx context.Context, f store.Faction) (CanonView, error) {
	var err error
	if f.ID == "" {
		_, err = s.st.CreateFaction(ctx, f)
	} else {
		err = s.st.UpdateFaction(ctx, f)
	}
	if err != nil {
		return CanonView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	return s.View(ctx, f.CampaignID)
}

// DeleteFaction removes a faction and everything hanging off it.
func (s *CanonService) DeleteFaction(ctx context.Context, campaignID, factionID string) (CanonView, error) {
	if err := s.st.DeleteFaction(ctx, factionID); err != nil {
		return CanonView{}, codedStorageErr(err)
	}
	return s.View(ctx, campaignID)
}

// AddTenet appends an article to a faction's code.
func (s *CanonService) AddTenet(ctx context.Context, campaignID string, in TenetInput) (CanonView, error) {
	if strings.TrimSpace(in.Text) == "" {
		return CanonView{}, apperr.New(apperr.CodeInvalidInput, "tenet text is empty")
	}
	if _, err := s.st.AddTenet(ctx, in.FactionID, in.Text, in.Weight); err != nil {
		return CanonView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	return s.View(ctx, campaignID)
}

// DeleteTenet removes one article.
func (s *CanonService) DeleteTenet(ctx context.Context, campaignID, tenetID string) (CanonView, error) {
	if err := s.st.DeleteTenet(ctx, tenetID); err != nil {
		return CanonView{}, codedStorageErr(err)
	}
	return s.View(ctx, campaignID)
}

// SetStanding records the player's reputation with a faction. The value is clamped by the
// store rather than rejected.
func (s *CanonService) SetStanding(ctx context.Context, in StandingInput) (CanonView, error) {
	if err := s.st.SetStanding(ctx, in.CampaignID, in.FactionID, in.Value, in.Reason); err != nil {
		return CanonView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	return s.View(ctx, in.CampaignID)
}
