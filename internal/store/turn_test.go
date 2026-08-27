package store

import (
	"context"
	"errors"
	"testing"

	"ipg/internal/rules"
)

func TestTurnOutcomeSurvivesReload(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	readout := "2d6 (4+3) +1 wounded = 8 — partial"
	if _, err := s.AppendTurn(ctx, TurnDraft{CampaignID: c.ID, Role: RolePlayer, Content: "I swing at the bandit."}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendTurn(ctx, TurnDraft{CampaignID: c.ID, Role: RoleNarrator, Content: "The blade bites.", Outcome: readout}); err != nil {
		t.Fatal(err)
	}

	turns, err := s.RecentTurns(ctx, c.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 {
		t.Fatalf("turns %+v", turns)
	}
	// The player's line threw no dice of its own, and the reply must carry the arithmetic
	// that produced it — otherwise reopening the campaign leaves prose with nothing behind it.
	if turns[0].Outcome != "" {
		t.Errorf("player turn carried an outcome: %q", turns[0].Outcome)
	}
	if turns[1].Outcome != readout {
		t.Errorf("outcome = %q, want %q", turns[1].Outcome, readout)
	}
}

func TestDeleteTurnDoesNotRewindTheCounter(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	if _, err := s.AppendTurn(ctx, TurnDraft{CampaignID: c.ID, Role: RolePlayer, Content: "I knock."}); err != nil {
		t.Fatal(err)
	}
	reply, err := s.AppendTurn(ctx, TurnDraft{CampaignID: c.ID, Role: RoleNarrator, Content: "Nobody answers."})
	if err != nil {
		t.Fatal(err)
	}

	before, err := s.Campaign(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTurn(ctx, c.ID, reply.ID); err != nil {
		t.Fatalf("DeleteTurn: %v", err)
	}

	after, err := s.Campaign(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Rewinding would put two different generations at the same (seed, turn) point, and tag
	// lifetimes are measured against the same counter. A gap in idx costs nothing.
	if after.TurnCounter != before.TurnCounter {
		t.Errorf("turn counter moved on delete: %d then %d", before.TurnCounter, after.TurnCounter)
	}

	replacement, err := s.AppendTurn(ctx, TurnDraft{CampaignID: c.ID, Role: RoleNarrator, Content: "The door swings open."})
	if err != nil {
		t.Fatal(err)
	}
	if replacement.Idx <= reply.Idx {
		t.Errorf("replacement reused turn %d (original was %d)", replacement.Idx, reply.Idx)
	}

	turns, err := s.RecentTurns(ctx, c.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 || turns[1].Content != "The door swings open." {
		t.Fatalf("transcript after retry: %+v", turns)
	}
}

func TestDeleteTurnIsScopedToItsCampaign(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	one, _ := newCampaign(t, s)
	two, _ := newCampaign(t, s)

	turn, err := s.AppendTurn(ctx, TurnDraft{CampaignID: one.ID, Role: RolePlayer, Content: "Mine."})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTurn(ctx, two.ID, turn.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting across campaigns: %v, want ErrNotFound", err)
	}

	turns, err := s.RecentTurns(ctx, one.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 1 {
		t.Error("the turn was deleted from another campaign")
	}
}

// The move is stored for the same two reasons the roll readout is: the pacing rule reads the
// last few beats back out of the transcript, and a retry reuses the beat verbatim rather than
// letting the world re-decide how hard to press.
func TestAMoveSurvivesTheRoundTrip(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	scene, err := s.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range []struct{ role, move string }{
		{RolePlayer, ""},
		{RoleNarrator, "inflict-a-cost"},
		{RolePlayer, ""},
		{RoleNarrator, "a-quiet-moment"},
	} {
		if _, err := s.AppendTurn(ctx, TurnDraft{
			CampaignID: c.ID, SceneID: scene.ID,
			Role: spec.role, Content: "Something happens.", Move: spec.move,
		}); err != nil {
			t.Fatal(err)
		}
	}

	turns, err := s.SceneTurns(ctx, c.ID, scene.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := turns[len(turns)-1].Move; got != "a-quiet-moment" {
		t.Errorf("the last turn's move came back %q", got)
	}

	// Most recent first, and beats only. The player's lines interleave with every beat there
	// is, so returning them made the newest entry an empty string on every turn in the game —
	// and agents.runOf stops at the first slug it does not recognise, which left every run
	// length zero and the pacing rule permanently inert.
	moves, err := s.RecentMoves(ctx, c.ID, scene.ID, 4)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a-quiet-moment", "inflict-a-cost"}
	if len(moves) != len(want) {
		t.Fatalf("got %v, want %v", moves, want)
	}
	for i := range want {
		if moves[i] != want[i] {
			t.Errorf("move %d = %q, want %q (%v)", i, moves[i], want[i], moves)
		}
	}
}

// Another scene's beats are another scene's pacing. The rule asks "how hard has this scene
// been pressing", and a scene that has just opened has not been pressing at all.
func TestRecentMovesStopAtTheSceneBoundary(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	first, err := s.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendTurn(ctx, TurnDraft{
		CampaignID: c.ID, SceneID: first.ID,
		Role: RoleNarrator, Content: "The roof gives way.", Move: "inflict-a-cost",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.EndScene(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	second, err := s.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}

	moves, err := s.RecentMoves(ctx, c.ID, second.ID, 6)
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 0 {
		t.Errorf("a new scene inherited %v", moves)
	}
}

// The structured roll is what the play screen takes apart, and it is only worth storing if it
// comes back the way it went in. Nil for turns that threw no dice is the other half: a Detail
// full of zeroes is a legible roll, so the screen cannot use emptiness to mean absence.
func TestTheStructuredRollSurvivesReload(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	detail := rules.Describe(rules.KindAttack, "", "the bandit", rules.Result{
		Outcome: rules.Outcome{Dice: [2]int{4, 3}, Net: 1, Total: 8, Band: rules.Partial},
		Modifiers: []rules.Modifier{
			{Source: rules.SourceTargetTag, Slug: "wounded", Label: "wounded", Value: 1},
		},
	})

	if _, err := s.AppendTurn(ctx, TurnDraft{
		CampaignID: c.ID, Role: RolePlayer, Content: "I swing at the bandit.",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendTurn(ctx, TurnDraft{
		CampaignID: c.ID, Role: RoleNarrator, Content: "The blade bites.",
		Outcome: rules.Readout(rules.Result{}), Roll: &detail,
	}); err != nil {
		t.Fatal(err)
	}

	turns, err := s.RecentTurns(ctx, c.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 {
		t.Fatalf("turns %+v", turns)
	}
	if turns[0].Roll != nil {
		t.Errorf("the player's line came back with a roll: %+v", turns[0].Roll)
	}
	got := turns[1].Roll
	if got == nil {
		t.Fatal("the reply came back with no roll")
	}
	if got.Kind != rules.KindAttack || got.Target != "the bandit" || got.Band != "PARTIAL" ||
		got.Dice != [2]int{4, 3} || got.Total != 8 {
		t.Errorf("roll came back changed: %+v", got)
	}
	if len(got.Modifiers) != 1 || !got.Modifiers[0].Inverted() {
		t.Errorf("the target's inverted tag did not survive: %+v", got.Modifiers)
	}
}

// Every turn written before migration 010 has an empty roll column, and there are campaigns
// full of them. They must read back as "no structured roll" rather than as a broken row.
func TestATurnFromBeforeTheColumnStillLoads(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	turn, err := s.AppendTurn(ctx, TurnDraft{
		CampaignID: c.ID, Role: RoleNarrator, Content: "The blade bites.", Outcome: "2d6=8  = 8 -> PARTIAL",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Exactly what an old row looks like: a readout and nothing behind it.
	if _, err := s.db.ExecContext(ctx, `UPDATE turns SET roll = '' WHERE id = ?`, turn.ID); err != nil {
		t.Fatal(err)
	}

	turns, err := s.RecentTurns(ctx, c.ID, 10)
	if err != nil {
		t.Fatalf("an old turn made the scene unreadable: %v", err)
	}
	if len(turns) != 1 || turns[0].Roll != nil || turns[0].Outcome == "" {
		t.Errorf("old turn read back as %+v", turns)
	}
}

// A blob the current Detail cannot parse must cost the arithmetic and nothing else. Losing
// the prose of a whole scene over one unreadable column would be a far worse trade than
// showing a reply with no numbers beside it.
func TestAnUnreadableRollDoesNotLoseTheProse(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	turn, err := s.AppendTurn(ctx, TurnDraft{CampaignID: c.ID, Role: RoleNarrator, Content: "The blade bites."})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE turns SET roll = ? WHERE id = ?`, "{not json", turn.ID); err != nil {
		t.Fatal(err)
	}

	turns, err := s.RecentTurns(ctx, c.ID, 10)
	if err != nil {
		t.Fatalf("a malformed roll made the scene unreadable: %v", err)
	}
	if len(turns) != 1 || turns[0].Content != "The blade bites." || turns[0].Roll != nil {
		t.Errorf("read back as %+v", turns)
	}
}
