package main

import (
	"context"
	"testing"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/store"
)

// An entity with nothing left to want has nothing to advance; ticking them would only
// invent busywork and spend a model call doing it.
func TestGoalIsOpen(t *testing.T) {
	for status, want := range map[string]bool{
		"":                  true, // unset defaults to active
		store.GoalActive:    true,
		store.GoalBlocked:   true, // blocked goals are exactly what a tick might unblock
		store.GoalAchieved:  false,
		store.GoalAbandoned: false,
	} {
		if got := goalIsOpen(status); got != want {
			t.Errorf("goalIsOpen(%q) = %v, want %v", status, got, want)
		}
	}
}

// A tick leaves untouched whatever it declined to fill, rather than blanking a goal the
// model simply had no opinion about.
func TestApplyGoalPreservesUnsetFields(t *testing.T) {
	goal, status, next := "Find leverage", store.GoalActive, "Question the caravan master"

	applyGoal(&goal, &status, &next, agents.TickResult{
		ShortTermGoal: "", GoalStatus: "", NextStep: "",
	})
	if goal != "Find leverage" || status != store.GoalActive || next != "Question the caravan master" {
		t.Fatalf("an empty tick changed state: %q %q %q", goal, status, next)
	}

	applyGoal(&goal, &status, &next, agents.TickResult{
		ShortTermGoal: "Buy the ledger", GoalStatus: store.GoalBlocked,
	})
	if goal != "Buy the ledger" || status != store.GoalBlocked {
		t.Errorf("update did not apply: %q %q", goal, status)
	}
	if next != "Question the caravan master" {
		t.Errorf("next step was blanked when the tick had no opinion: %q", next)
	}
}

func TestNamesExcept(t *testing.T) {
	got := namesExcept([]string{"Torvin", "Barkeep", "Warriors of Winda"}, "Torvin")
	if len(got) != 2 || got[0] != "Barkeep" {
		t.Fatalf("%v", got)
	}
	// Excluding a name that is not present changes nothing.
	if got := namesExcept([]string{"Torvin"}, "Nobody"); len(got) != 1 {
		t.Errorf("%v", got)
	}
}

// A pass must stay bounded: each tick is a model call on a sequential server.
func TestTickCapIsSane(t *testing.T) {
	if MaxTicksPerAdvance < 1 || MaxTicksPerAdvance > 8 {
		t.Fatalf("MaxTicksPerAdvance = %d", MaxTicksPerAdvance)
	}
}

// Bare names are ambiguous: given "Torvin" beside a next step mentioning "the caravan
// master", a real model merged the two into "the caravan master, Torvin".
func TestDescribeKeepsEntitiesDistinct(t *testing.T) {
	if got := describe("Torvin", "A greying smith who lost his forge"); got != "Torvin (A greying smith who lost his forge)" {
		t.Errorf("describe: %q", got)
	}
	// Nothing to say means just the name, not an empty bracket.
	if got := describe("Torvin", "   "); got != "Torvin" {
		t.Errorf("empty detail: %q", got)
	}
	// A faction says so even when no ideology was written for it.
	if got := describe("Warriors of Winda", "a faction"); got != "Warriors of Winda (a faction)" {
		t.Errorf("faction without ideology: %q", got)
	}
	// A long persona is trimmed rather than crowding the prompt.
	long := describe("Torvin", string(make([]rune, 200)))
	if len([]rune(long)) > 110 {
		t.Errorf("description not trimmed: %d runes", len([]rune(long)))
	}
}

func TestNamesExceptMatchesDescribedEntities(t *testing.T) {
	all := []string{
		"Torvin (A greying smith)",
		"Barkeep (A tired publican)",
		"Warriors of Winda (a faction — sworn to a sorceress)",
	}
	got := namesExcept(all, "Torvin")
	if len(got) != 2 {
		t.Fatalf("expected the described Torvin to be excluded, got %v", got)
	}
	for _, g := range got {
		if nameOf(g) == "Torvin" {
			t.Errorf("Torvin survived exclusion: %q", g)
		}
	}
	if nameOf("Plain Name") != "Plain Name" {
		t.Error("a name with no description should pass through")
	}
}

// The world moving on its own is budgeted like the historian's fold, and its trigger is DERIVED
// from stored state rather than kept as a counter — which is what makes it idempotent with
// nothing to migrate and nothing to drift.
func TestThreeClosesBuyAnAdvance(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}

	// A campaign that has never ticked, and no scenes closed behind it.
	if last, err := st.LastWorldTick(ctx, c.ID); err != nil || last != store.NoWorldTick {
		t.Fatalf("a fresh campaign reports its last tick as %d, want the sentinel", last)
	}
	if s.tickDue(ctx, c.ID) {
		t.Error("an advance was due before any scene had closed")
	}

	closeScenes := func(n int) {
		t.Helper()
		for range n {
			if _, err := st.CurrentScene(ctx, c.ID); err != nil {
				t.Fatal(err)
			}
			// A turn, so the counter moves and each scene ends at its own turn.
			scene, _ := st.CurrentScene(ctx, c.ID)
			if _, err := st.AppendTurn(ctx, store.TurnDraft{
				CampaignID: c.ID, SceneID: scene.ID,
				Role: store.RoleNarrator, Content: "Something happens.",
			}); err != nil {
				t.Fatal(err)
			}
			if err := st.EndScene(ctx, c.ID); err != nil {
				t.Fatal(err)
			}
		}
	}

	closeScenes(TickEvery - 1)
	if s.tickDue(ctx, c.ID) {
		t.Errorf("an advance was due after %d closes, one short of TickEvery", TickEvery-1)
	}
	closeScenes(1)
	if !s.tickDue(ctx, c.ID) {
		t.Errorf("%d closes did not buy an advance", TickEvery)
	}
}

// A pass that failed is logged for the record and does NOT consume the closes it would have
// counted, so the next close fires. That satisfies both halves of a rule this codebase states
// twice: best-effort must not mean silent, and a pass that loses nothing should retry itself
// rather than raise an alarm.
func TestAFailedAdvanceDoesNotSpendTheBudget(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}
	for range TickEvery {
		scene, _ := st.CurrentScene(ctx, c.ID)
		if _, err := st.AppendTurn(ctx, store.TurnDraft{
			CampaignID: c.ID, SceneID: scene.ID,
			Role: store.RoleNarrator, Content: "Something happens.",
		}); err != nil {
			t.Fatal(err)
		}
		if err := st.EndScene(ctx, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	if !s.tickDue(ctx, c.ID) {
		t.Fatal("the budget did not fill, so this test proves nothing")
	}

	// A pass that could not reach the model.
	if err := st.LogWorldTick(ctx, store.WorldTick{
		CampaignID: c.ID, AtTurn: 3, ErrorCode: "ERR_NO_MODEL",
	}); err != nil {
		t.Fatal(err)
	}
	if last, _ := st.LastWorldTick(ctx, c.ID); last != store.NoWorldTick {
		t.Errorf("a failed pass moved the counter to %d", last)
	}
	if !s.tickDue(ctx, c.ID) {
		t.Error("a failed pass spent the budget, so the world skips its turn in the rotation")
	}
	// It is still on the record, which is the other half.
	log, err := st.WorldTicks(ctx, c.ID, 10)
	if err != nil || len(log) != 1 || log[0].ErrorCode == "" {
		t.Errorf("the failure was not recorded: %+v", log)
	}

	// And one that succeeded does spend it.
	if err := st.LogWorldTick(ctx, store.WorldTick{
		CampaignID: c.ID, AtTurn: 3, Moved: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if last, _ := st.LastWorldTick(ctx, c.ID); last != 3 {
		t.Errorf("a successful pass left the counter at %d", last)
	}
	if s.tickDue(ctx, c.ID) {
		t.Error("an advance is still due immediately after one ran")
	}
}

// The queue REFUSES rather than blocks — session.Queue.Run returns ERR_BUSY immediately for a
// nested call — and that fact is what forces the split in worldtick.go: the exported
// AdvanceWorld takes a slot, and advanceWorld, the pass a scene close calls, does not.
//
// Pinned here because the failure it prevents would be silent and total. Every stage of EndScene
// runs inside a job, so an automatic tick that called the exported AdvanceWorld would be refused
// on every single close — best-effort, silent by design — and the world would never move on its
// own at all, with nothing anywhere to say why.
func TestTheQueueRefusesANestedJob(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}

	var nested error
	outer := s.queueFor(c.ID).Run(ctx, func(runCtx context.Context) error {
		nested = s.queueFor(c.ID).Run(runCtx, func(context.Context) error { return nil })
		return nil
	})
	if outer != nil {
		t.Fatal(outer)
	}
	if apperr.CodeOf(nested) != apperr.CodeBusy {
		t.Errorf("a nested job returned %v, not ERR_BUSY — either the queue has started "+
			"blocking instead of refusing, or it stopped serialising, and the split in "+
			"worldtick.go is guarding against something that no longer happens", nested)
	}
}
