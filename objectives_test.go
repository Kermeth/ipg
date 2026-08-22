package main

import (
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

// The Narrator knew the player's LONG-TERM goal, which never changes, and nothing about the
// three things they are actually chasing this week.
func TestTheNarratorIsToldWhatThePlayerIsWorkingOn(t *testing.T) {
	play, st, ctx := newSessionService(t)
	objectives := NewObjectiveService(st)

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := objectives.Save(ctx, ObjectiveInput{
		CampaignID: c.ID, Title: "recover the harbour ledger",
		NextStep: "lean on the harbour clerk",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := objectives.Advance(ctx, c.ID, ledger.ID, 2); err != nil {
		t.Fatal(err)
	}

	tc, err := play.buildInput(ctx, c.ID, "I head for the docks.")
	if err != nil {
		t.Fatal(err)
	}
	block := tc.In.Objectives
	if !strings.Contains(block, "Recover the harbour ledger") {
		t.Errorf("the objective is missing:\n%s", block)
	}
	// Words, never the integer: "nearly there" drives prose and "2" does not.
	if !strings.Contains(block, "nearly there") {
		t.Errorf("progress was not rendered as words:\n%s", block)
	}
	// The rung's NUMBER never appears. "2/3" is a value whose meaning lives in a Go source
	// file the model has not got, and a percentage invites arithmetic on a story. (The
	// framing line does say "makes progress", which is the word rather than the value.)
	for _, leak := range []string{"2/3", "progress: 2", "progress=2", "(2)"} {
		if strings.Contains(block, leak) {
			t.Errorf("the integer leaked into the prompt as %q:\n%s", leak, block)
		}
	}
	if !strings.Contains(block, "lean on the harbour clerk") {
		t.Errorf("the next step is missing:\n%s", block)
	}
}

// A closed objective is not a want, and an abandoned one is the opposite of one. Both would
// be prompt spent on something the player has stopped caring about.
func TestOnlyOpenObjectivesReachTheModel(t *testing.T) {
	play, st, ctx := newSessionService(t)
	objectives := NewObjectiveService(st)

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	done, _ := objectives.Save(ctx, ObjectiveInput{CampaignID: c.ID, Title: "find the smith"})
	if err := objectives.Close(ctx, c.ID, done.ID, store.GoalAchieved); err != nil {
		t.Fatal(err)
	}
	if _, err := objectives.Save(ctx, ObjectiveInput{CampaignID: c.ID, Title: "recover the ledger"}); err != nil {
		t.Fatal(err)
	}

	tc, err := play.buildInput(ctx, c.ID, "I keep going.")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(tc.In.Objectives, "smith") {
		t.Errorf("a finished quest is still being pressed:\n%s", tc.In.Objectives)
	}
	if !strings.Contains(tc.In.Objectives, "ledger") {
		t.Errorf("the open one is missing:\n%s", tc.In.Objectives)
	}
}

// The ladder has four rungs, and asking for a fifth means "as far as it goes". Clamped rather
// than refused, because refusing loses a movement that was directionally right.
func TestProgressIsClampedToTheLadder(t *testing.T) {
	_, st, ctx := newSessionService(t)
	objectives := NewObjectiveService(st)

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	o, err := objectives.Save(ctx, ObjectiveInput{CampaignID: c.ID, Title: "recover the ledger"})
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 9; i++ {
		if _, err := objectives.Advance(ctx, c.ID, o.ID, 1); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.Objective(ctx, c.ID, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Progress != store.ProgressMax {
		t.Errorf("progress = %d, want %d", got.Progress, store.ProgressMax)
	}
	// Still open, though: reaching the top rung is not the same as declaring it done, which
	// is a player action with a method of its own.
	if !got.Open() {
		t.Errorf("running the progress bar out closed the quest: %q", got.Status)
	}

	for i := 0; i < 9; i++ {
		if _, err := objectives.Advance(ctx, c.ID, o.ID, -1); err != nil {
			t.Fatal(err)
		}
	}
	got, _ = st.Objective(ctx, c.ID, o.ID)
	if got.Progress != store.ProgressMin {
		t.Errorf("progress = %d, want %d", got.Progress, store.ProgressMin)
	}
}

// Completing a quest is the payload of the whole system. Closing it is a player action, and
// every movement is recorded with who made it — "I do not remember marking that done" is the
// question the log exists to answer.
func TestEveryMovementSaysWhoMadeIt(t *testing.T) {
	_, st, ctx := newSessionService(t)
	objectives := NewObjectiveService(st)

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	o, err := objectives.Save(ctx, ObjectiveInput{CampaignID: c.ID, Title: "recover the ledger"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := objectives.Advance(ctx, c.ID, o.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := objectives.Close(ctx, c.ID, o.ID, store.GoalAchieved); err != nil {
		t.Fatal(err)
	}

	log, err := st.ObjectiveLog(ctx, c.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(log) < 2 {
		t.Fatalf("log = %+v", log)
	}
	for _, m := range log {
		if m.Source != store.MovedByPlayer {
			t.Errorf("movement %+v was not attributed to the player", m)
		}
		if m.Proposed == "" || m.Applied == "" {
			t.Errorf("movement %+v has no before and after", m)
		}
	}

	// Closing as anything other than achieved or abandoned is not closing.
	if err := objectives.Close(ctx, c.ID, o.ID, store.GoalActive); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("Close(active) returned %v", err)
	}

	// And reopening clears the closing turn, so the journal does not claim it finished twice.
	if err := objectives.Reopen(ctx, c.ID, o.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Objective(ctx, c.ID, o.ID)
	if !got.Open() || got.ClosedTurn != 0 {
		t.Errorf("reopened objective = %+v", got)
	}
}

// An objective is a PHRASE with a verb in it, so its validator is neither ProposedName nor
// ProposedItemName — ten words are allowed and only the first letter is capitalised, because
// title-casing a phrase makes a headline.
func TestAnObjectiveTitleIsAPhrase(t *testing.T) {
	_, st, ctx := newSessionService(t)
	objectives := NewObjectiveService(st)

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	o, err := objectives.Save(ctx, ObjectiveInput{
		CampaignID: c.ID, Title: "recover the harbour ledger before the audit",
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.Title != "Recover the harbour ledger before the audit" {
		t.Errorf("title = %q", o.Title)
	}
	for _, bad := range []string{"", "objective", "TBD", "  ", "Recover it, then leave"} {
		if _, err := objectives.Save(ctx, ObjectiveInput{CampaignID: c.ID, Title: bad}); apperr.CodeOf(err) != apperr.CodeInvalidInput {
			t.Errorf("Save(%q) returned %v", bad, err)
		}
	}
}
