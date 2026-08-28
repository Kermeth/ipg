package main

import (
	"context"
	"fmt"

	"ipg/internal/agents"
	"ipg/internal/kobold"
	"ipg/internal/store"
)

// The summary pyramid: scenes fold into chapters, chapters fold into arcs.
//
// Everything here is about one number — how much of a campaign's past can reach a prompt. The
// verbatim window is HistoryTurns of the CURRENT scene, and before this the only thing behind
// it was the last six scene summaries. That is a memory of roughly six scenes, forever, however
// long the campaign runs.
//
// Folding is what makes the window cover more without costing more. Six scene summaries is six
// scenes; three arcs, three chapters and six scenes is up to eighty-one, in about the same
// number of tokens, because each level up is a compression of the one below it.

// How many summaries make one of the next size up.
//
// The pyramid exists because a campaign had no memory of its own shape: the Narrator got the
// last six SCENE summaries and nothing else, so scene thirty could not know what scene three
// was about. store.LevelSession and store.LevelArc were declared in M0, accepted by the
// store's validator, and written by nothing.
//
// Five and four, which is one fold per five scene closes and one per twenty. The numbers are a
// budget as much as a shape: a fold is a generation on a close that already costs ~18s, so the
// cost is one extra call on one close in five rather than on all of them. Small enough that a
// campaign reaches its first fold in an evening; large enough that folding is never most of
// what the pass is doing.
const (
	SessionEvery = 5
	ArcEvery     = 4
)

// How much of each level reaches a prompt. Together these bound the story block: at most three
// arcs, three chapters and six scenes, whatever the campaign's length.
const (
	ArcsShown    = 3
	SessionShown = 3
	ScenesShown  = 6
)

// lastCovered is the turn the newest summary at a level reaches, or -1 when there is none.
//
// -1 rather than 0, because turn zero is a real turn and `covers_from > 0` would silently skip
// the first scene of every campaign.
func (s *SessionService) lastCovered(ctx context.Context, campaignID, level string) int {
	newest, err := s.st.Summaries(ctx, campaignID, level, 1)
	if err != nil || len(newest) == 0 {
		return -1
	}
	return newest[len(newest)-1].CoversTo
}

// storySoFar is what the campaign remembers, layered so nothing is told twice.
//
// The layering is the correctness point, not a refinement. Once five scenes have been folded
// into a chapter, handing the Narrator both the chapter AND the five scene summaries inside it
// would say the same events twice at two levels of detail — which is worse than either alone,
// because a model reading a compressed account beside its own source treats them as two
// separate stretches of history. So each level is read only from where the level above it
// stops.
//
// Best-effort throughout, like every other enrichment on the prompt path: a storage hiccup
// costs the Narrator some of its memory for one turn and must never cost the turn.
func (s *SessionService) storySoFar(ctx context.Context, campaignID string) []store.Summary {
	out := []store.Summary{}

	arcs, _ := s.st.Summaries(ctx, campaignID, store.LevelArc, ArcsShown)
	out = append(out, arcs...)

	afterArcs := -1
	if len(arcs) > 0 {
		afterArcs = arcs[len(arcs)-1].CoversTo
	}
	sessions, _ := s.st.SummariesAfter(ctx, campaignID, store.LevelSession, afterArcs, SessionShown)
	out = append(out, sessions...)

	afterSessions := afterArcs
	if len(sessions) > 0 {
		afterSessions = sessions[len(sessions)-1].CoversTo
	}
	scenes, _ := s.st.SummariesAfter(ctx, campaignID, store.LevelScene, afterSessions, ScenesShown)
	return append(out, scenes...)
}

// rollUp folds whatever is ready, coarsest last.
//
// Sessions before arcs in the same pass, so a fold that completes the fourth chapter can be
// folded into an arc immediately rather than waiting for another five scenes. In practice that
// second fold is rare — it needs the twentieth scene close — and it costs a second generation
// when it happens, which is the right trade against leaving an arc a whole session late.
//
// Returns what it wrote, for the scene report. An error is deliberately NOT returned: unlike a
// failed chronicle, which loses a scene permanently, a failed fold loses nothing at all. The
// summaries it would have folded are still stored, still reach the prompt through storySoFar,
// and still meet the threshold at the next scene close — so the pass retries itself, and
// reporting it would be an alarm about something that is already fixing itself.
func (s *SessionService) rollUp(
	ctx context.Context, client *kobold.Client, campaignID string, c store.Campaign,
) []string {
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return nil
	}
	historian := agents.NewHistorian(client)

	var wrote []string
	if line := s.fold(ctx, historian, campaignID, c, pc,
		store.LevelScene, store.LevelSession, SessionEvery, agents.SpanScenes); line != "" {
		wrote = append(wrote, line)
	}
	if line := s.fold(ctx, historian, campaignID, c, pc,
		store.LevelSession, store.LevelArc, ArcEvery, agents.SpanSessions); line != "" {
		wrote = append(wrote, line)
	}
	return wrote
}

// fold folds one level into the next when enough of the finer one has accumulated.
//
// The coarser level is its own boundary: what is still pending is everything at `from` starting
// after the newest `into` summary ends. That is what makes a fold idempotent with no "folded"
// column on the row — the turn range a summary records IS the record of what it consumed.
func (s *SessionService) fold(
	ctx context.Context, historian *agents.Historian, campaignID string,
	c store.Campaign, pc store.Character, from, into string, every int, span string,
) string {
	// Everything at the finer level that the coarser level has not already absorbed. No limit:
	// the count is the trigger, so capping the read would make a campaign that missed a fold
	// unable to catch up.
	pending, err := s.st.SummariesAfter(ctx, campaignID, from, s.lastCovered(ctx, campaignID, into), 0)
	if err != nil || len(pending) < every {
		return ""
	}
	// The oldest `every` of them, so a run of six folds five and leaves one waiting rather than
	// folding all six and making the chapters uneven.
	pending = pending[:every]

	parts := make([]string, 0, len(pending))
	for _, p := range pending {
		parts = append(parts, p.Text)
	}

	text, err := historian.Fold(ctx, agents.HistoryInput{
		NarrativeLang: c.NarrativeLang,
		CampaignName:  c.Name,
		Brief:         c.Brief,
		PlayerName:    pc.Name,
		Parts:         parts,
		Span:          span,
	})
	if err != nil || text == "" {
		return ""
	}

	// The span comes from the parts, not from the turn counter: it has to line up exactly with
	// what was folded, or the next pass reads the boundary wrong and folds something twice.
	sum, err := s.st.AddSummary(ctx, store.Summary{
		CampaignID: campaignID, Level: into,
		CoversFrom: pending[0].CoversFrom,
		CoversTo:   pending[len(pending)-1].CoversTo,
		Text:       text,
	})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s summary: %s", into, sum.Text)
}
