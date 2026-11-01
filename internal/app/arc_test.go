package app

import (
	"encoding/json"
	"strings"
	"testing"

	"ipg/internal/agents"
	"ipg/internal/store"
)

// The campaign's spine, and the two things a scene may now propose about it.
//
// The rule the whole table rests on is that a STAGE CITES AND DOES NOT RESTATE: it has no clock
// and no ladder, because `objectives` and `threats` already are an intention with a ladder. What
// that buys is tested here indirectly — there is nothing to assert about a counter that does not
// exist — so what these cover is the half that does move: which stage is current, that only a
// player moves it, and that nothing else in the app can.

func arcCampaign(t *testing.T) (*SessionService, *store.Store, store.Campaign) {
	t.Helper()
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	return s, st, c
}

func threeStages() store.NewArc {
	return store.NewArc{
		Title:   "The Drowned Ledger",
		Premise: "A debt older than the harbour, and a tide that is finally coming for it.",
		Stages: []store.NewArcStage{
			{Intent: "Kess learns the debt is not hers", EndsWhen: "She reads the ledger"},
			{Intent: "The harbourmaster moves against her", EndsWhen: "He shows his hand"},
			{Intent: "The tide takes one of them", EndsWhen: "Somebody drowns or is spared"},
		},
	}
}

// A spine arrives with its first stage live: a stage list nobody has entered is one the planner
// cannot read a current stage from, which is indistinguishable from having no arc at all.
func TestAnArcStartsInItsFirstStage(t *testing.T) {
	_, st, c := arcCampaign(t)
	ctx := t.Context()

	arc, err := st.SetArc(ctx, c.ID, threeStages())
	if err != nil {
		t.Fatal(err)
	}
	if len(arc.Stages) != 3 {
		t.Fatalf("%d stages, want 3", len(arc.Stages))
	}
	current, live := arc.Current()
	if !live || current.Intent != "Kess learns the debt is not hers" {
		t.Fatalf("current stage = %+v, want the first", current)
	}
}

// Composing twice REPLACES, for SetPlan's reason: two spines would be two opinions about what
// the campaign is about and nothing downstream could choose between them.
func TestComposingAnArcTwiceReplacesIt(t *testing.T) {
	_, st, c := arcCampaign(t)
	ctx := t.Context()

	if _, err := st.SetArc(ctx, c.ID, threeStages()); err != nil {
		t.Fatal(err)
	}
	second := store.NewArc{
		Title: "Something Else", Premise: "A different story.",
		Stages: []store.NewArcStage{{Intent: "It begins again"}},
	}
	if _, err := st.SetArc(ctx, c.ID, second); err != nil {
		t.Fatal(err)
	}

	arc, ok, err := st.Arc(ctx, c.ID)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if arc.Title != "Something Else" || len(arc.Stages) != 1 {
		t.Fatalf("the old spine survived: %+v", arc)
	}
	var n int
	if err := st.DB().QueryRowContext(ctx, `SELECT count(*) FROM story_arcs`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("%d arcs, want 1", n)
	}
}

// Advancing finishes the stage and moves to the next, in one step — a stage closed without the
// campaign moving on would be a spine with nothing live in it.
func TestAdvancingMovesToTheNextStage(t *testing.T) {
	_, st, c := arcCampaign(t)
	ctx := t.Context()
	arc, err := st.SetArc(ctx, c.ID, threeStages())
	if err != nil {
		t.Fatal(err)
	}

	moved, err := st.AdvanceArc(ctx, c.ID, arc.Stages[0].ID, 12)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Stages[0].Status != store.GoalAchieved {
		t.Errorf("the finished stage is %q", moved.Stages[0].Status)
	}
	if moved.Stages[0].SpentTurn == nil || *moved.Stages[0].SpentTurn != 12 {
		t.Errorf("spent turn = %v, want 12", moved.Stages[0].SpentTurn)
	}
	current, live := moved.Current()
	if !live || current.ID != arc.Stages[1].ID {
		t.Fatalf("current = %+v, want the second stage", current)
	}
}

// Playing out the spine closes the ARC and invents nothing further: a campaign that has reached
// the end of its shape is a real thing, and what happens next is the player's decision.
func TestPlayingOutTheSpineClosesTheArc(t *testing.T) {
	_, st, c := arcCampaign(t)
	ctx := t.Context()
	arc, err := st.SetArc(ctx, c.ID, threeStages())
	if err != nil {
		t.Fatal(err)
	}

	for _, stage := range arc.Stages {
		if _, err := st.AdvanceArc(ctx, c.ID, stage.ID, 20); err != nil {
			t.Fatal(err)
		}
	}
	done, ok, err := st.Arc(ctx, c.ID)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if done.Status != store.GoalAchieved {
		t.Errorf("arc status = %q, want achieved", done.Status)
	}
	if _, live := done.Current(); live {
		t.Error("a played-out arc still has a live stage")
	}
	if len(done.Stages) != 3 {
		t.Error("the stages were not kept as the record of where the campaign has been")
	}
}

// A quest proposal creates an objective at NO progress, which is the proposed item's rule in
// different clothes: a model deciding a quest was already half done would have decided the shape
// of the next three scenes.
func TestAcceptingAQuestCreatesAnObjectiveAtNothing(t *testing.T) {
	_, st, c := arcCampaign(t)
	ctx := t.Context()
	proposals := NewProposalService(st)

	payload, err := json.Marshal(map[string]string{
		"title": "Recover the drowned ledger", "detail": "It names who really owes.",
		"nextStep": "Ask the harbour clerk who kept the books",
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.AddProposal(ctx, c.ID, store.NewProposal{
		Kind: store.ProposalQuest, Payload: string(payload),
		Source: store.SourceChronicler, AtTurn: 3, Reason: "the scene turned this up",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := proposals.Accept(ctx, AcceptProposal{CampaignID: c.ID, ID: p.ID}); err != nil {
		t.Fatal(err)
	}

	pc, err := st.PlayerCharacter(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	open, err := st.Objectives(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 {
		t.Fatalf("%d objectives, want 1", len(open))
	}
	got := open[0]
	if got.Title != "Recover the drowned ledger" {
		t.Errorf("title = %q", got.Title)
	}
	if got.Progress != 0 {
		t.Errorf("progress = %d, want 0 — a proposed quest has not been worked on", got.Progress)
	}
	if got.NextStep == "" {
		t.Error("the first move was lost")
	}
	if got.PlaceID != "" {
		t.Error("a proposed quest arrived with a place")
	}
}

// Accepting a stage proposal is the ONE way the spine moves apart from the player's own button.
func TestAcceptingAStageAdvancesTheArc(t *testing.T) {
	_, st, c := arcCampaign(t)
	ctx := t.Context()
	proposals := NewProposalService(st)

	arc, err := st.SetArc(ctx, c.ID, threeStages())
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]string{
		"stageId": arc.Stages[0].ID, "intent": arc.Stages[0].Intent,
		"note": "She read it aloud in the counting house.",
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.AddProposal(ctx, c.ID, store.NewProposal{
		Kind: store.ProposalStage, Payload: string(payload),
		Source: store.SourceChronicler, AtTurn: 9, Reason: "the ledger was read",
	})
	if err != nil {
		t.Fatal(err)
	}

	// The review renders it by its intent, a stretch of a story having no name.
	entry := entryForProposal(p)
	if entry.Name != arc.Stages[0].Intent {
		t.Errorf("the review would show %q", entry.Name)
	}
	if entry.StageID != arc.Stages[0].ID {
		t.Errorf("the entry lost which stage it is about")
	}

	if err := proposals.Accept(ctx, AcceptProposal{CampaignID: c.ID, ID: p.ID}); err != nil {
		t.Fatal(err)
	}
	moved, _, err := st.Arc(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	current, live := moved.Current()
	if !live || current.ID != arc.Stages[1].ID {
		t.Fatalf("the spine did not move: current = %+v", current)
	}
}

// Only the CURRENT stage reaches the planner, never the ones still to come — a planner shown
// them plans them, which is the spine being spent by an agent asked about one scene.
func TestThePlannerSeesOnlyTheStageTheCampaignIsIn(t *testing.T) {
	s, st, c := arcCampaign(t)
	ctx := t.Context()
	if _, err := st.SetArc(ctx, c.ID, threeStages()); err != nil {
		t.Fatal(err)
	}

	in, _, err := s.planInput(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if in.Arc == "" {
		t.Fatal("the planner is not told what the campaign is about")
	}
	if !strings.Contains(in.Arc, "Kess learns the debt is not hers") {
		t.Errorf("the current stage is missing:\n%s", in.Arc)
	}
	for _, later := range []string{"The harbourmaster moves against her", "The tide takes one of them"} {
		if strings.Contains(in.Arc, later) {
			t.Errorf("the planner can see a stage that has not been reached: %q", later)
		}
	}
}

// A campaign with no spine renders nothing anywhere, which is what keeps every campaign written
// before this playing exactly as it did.
func TestNoArcMeansNoArcBlockAnywhere(t *testing.T) {
	s, _, c := arcCampaign(t)
	ctx := t.Context()

	in, _, err := s.planInput(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if in.Arc != "" {
		t.Errorf("a campaign with no spine got an arc block: %q", in.Arc)
	}
	// And the chronicler's stage question is absent, so its grammar is unchanged too.
	if got := agents.BuildChroniclerGrammar(nil, false); strings.Contains(got, "stage_done") {
		t.Error("a campaign with no spine can still emit a stage answer")
	}
	if got := agents.BuildChroniclerGrammar(nil, true); !strings.Contains(got, "stage_done") {
		t.Error("a campaign with a spine cannot emit a stage answer")
	}
}
