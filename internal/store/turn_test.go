package store

import (
	"context"
	"errors"
	"testing"
)

func TestTurnOutcomeSurvivesReload(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	readout := "2d6 (4+3) +1 wounded = 8 — partial"
	if _, err := s.AppendTurn(ctx, c.ID, "", RolePlayer, "", "I swing at the bandit.", "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendTurn(ctx, c.ID, "", RoleNarrator, "", "The blade bites.", readout, 0); err != nil {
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

	if _, err := s.AppendTurn(ctx, c.ID, "", RolePlayer, "", "I knock.", "", 0); err != nil {
		t.Fatal(err)
	}
	reply, err := s.AppendTurn(ctx, c.ID, "", RoleNarrator, "", "Nobody answers.", "", 0)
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

	replacement, err := s.AppendTurn(ctx, c.ID, "", RoleNarrator, "", "The door swings open.", "", 0)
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

	turn, err := s.AppendTurn(ctx, one.ID, "", RolePlayer, "", "Mine.", "", 0)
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
