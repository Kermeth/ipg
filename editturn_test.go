package main

import (
	"context"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

func aTurnToFix(t *testing.T) (*SessionService, *store.Store, context.Context, store.Campaign, store.Turn) {
	t.Helper()
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	scene, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	detail := rules.Describe(rules.KindAttack, "", "the bandit", rules.Result{
		Outcome: rules.Outcome{Dice: [2]int{4, 3}, Total: 8, Band: rules.Partial},
	})
	turn, err := st.AppendTurn(ctx, store.TurnDraft{
		CampaignID: c.ID, SceneID: scene.ID, Role: store.RoleNarrator,
		Content: "The blade bits.", Outcome: "2d6=7  = 7 -> PARTIAL",
		Move: "inflict-a-cost", Roll: &detail,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, st, ctx, c, turn
}

// Editing is a director's tool for fixing prose. Everything the engine decided has to survive
// it: the roll was applied to the world when it happened, the beat is what the pacing rule
// reads back, and the index is the (seed, turn) point the dice came from.
func TestEditingATurnChangesTheWordsAndNothingElse(t *testing.T) {
	s, st, ctx, c, turn := aTurnToFix(t)

	fixed, err := s.EditTurn(ctx, c.ID, turn.ID, "The blade bites.")
	if err != nil {
		t.Fatal(err)
	}
	if fixed.Content != "The blade bites." {
		t.Errorf("content = %q", fixed.Content)
	}
	if fixed.Outcome != turn.Outcome || fixed.Move != turn.Move || fixed.Idx != turn.Idx ||
		fixed.Role != turn.Role || fixed.Speaker != turn.Speaker {
		t.Errorf("the engine's record moved:\n got %+v\nwant %+v", fixed, turn)
	}
	if fixed.Roll == nil || fixed.Roll.Total != 8 || fixed.Roll.Band != "PARTIAL" {
		t.Errorf("the roll did not survive the edit: %+v", fixed.Roll)
	}

	// And it is on disk, not only in the returned copy.
	reloaded, err := st.RecentTurns(ctx, c.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded) != 1 || reloaded[0].Content != "The blade bites." {
		t.Errorf("reloaded %+v", reloaded)
	}
}

// The counter seeds every roll and measures every tag lifetime. Rewinding it would put two
// generations at one (seed, turn) point; the honest cost is a gap in idx, which no reader
// counts.
func TestRemovingATurnLeavesTheCounterWhereItIs(t *testing.T) {
	s, st, ctx, c, turn := aTurnToFix(t)

	before, err := st.Campaign(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveTurn(ctx, c.ID, turn.ID); err != nil {
		t.Fatal(err)
	}
	after, err := st.Campaign(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.TurnCounter != before.TurnCounter {
		t.Errorf("turn counter moved from %d to %d", before.TurnCounter, after.TurnCounter)
	}

	turns, err := st.RecentTurns(ctx, c.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 0 {
		t.Errorf("the turn is still there: %+v", turns)
	}
}

// A turn in flight is reading this transcript to build its prompt and will append to it when
// it lands. Refused rather than queued, and refused as a code the UI can render — the player
// waits the few seconds rather than racing the model.
func TestNeitherEditNorDeleteRunsDuringATurn(t *testing.T) {
	s, _, ctx, c, turn := aTurnToFix(t)

	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = s.queueFor(c.ID).Run(ctx, func(context.Context) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started

	if _, err := s.EditTurn(ctx, c.ID, turn.ID, "Rewritten mid-turn."); apperr.CodeOf(err) != apperr.CodeBusy {
		t.Errorf("EditTurn during a turn returned %v, want %s", err, apperr.CodeBusy)
	}
	if err := s.RemoveTurn(ctx, c.ID, turn.ID); apperr.CodeOf(err) != apperr.CodeBusy {
		t.Errorf("RemoveTurn during a turn returned %v, want %s", err, apperr.CodeBusy)
	}

	close(release)
	<-done
}

// Empty prose is not an edit, it is a delete with no confirmation behind it.
func TestATurnCannotBeEditedIntoNothing(t *testing.T) {
	s, _, ctx, c, turn := aTurnToFix(t)

	if _, err := s.EditTurn(ctx, c.ID, turn.ID, "   "); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("blanking a turn returned %v, want %s", err, apperr.CodeInvalidInput)
	}
}

// Ids come from the screen, and a screen can be stale — the turn may have been deleted in
// another window, or belong to a campaign this one does not own.
func TestEditingSomethingThatIsNotThereFails(t *testing.T) {
	s, _, ctx, c, _ := aTurnToFix(t)

	if _, err := s.EditTurn(ctx, c.ID, "trn_nothing", "Words."); err == nil {
		t.Error("editing a turn that does not exist succeeded")
	}
	if err := s.RemoveTurn(ctx, c.ID, "trn_nothing"); err == nil {
		t.Error("deleting a turn that does not exist succeeded")
	}
}
