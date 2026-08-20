package store

import (
	"context"
	"errors"
	"testing"

	"ipg/internal/rules"
)

func TestNPCCreateAndList(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	torvin, err := s.CreateNPC(ctx, c.ID, "Torvin", "A greying smith.", "Blunt.")
	if err != nil {
		t.Fatalf("CreateNPC: %v", err)
	}
	if torvin.Kind != KindNPC {
		t.Errorf("kind %q", torvin.Kind)
	}

	npcs, err := s.NPCs(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(npcs) != 1 || npcs[0].Name != "Torvin" {
		t.Fatalf("npcs %+v", npcs)
	}
	// The player character must never appear in the cast.
	for _, n := range npcs {
		if n.ID == pc.ID {
			t.Error("the PC was listed as an NPC")
		}
	}

	if _, err := s.CreateNPC(ctx, c.ID, "  ", "", ""); err == nil {
		t.Error("a nameless NPC should be rejected")
	}
}

// An NPC can exist before anyone decides what they want, so missing state reads as a
// neutral default rather than an error.
func TestNPCStateDefaultsToNeutral(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)
	torvin, _ := s.CreateNPC(ctx, c.ID, "Torvin", "", "")

	st, err := s.NPCState(ctx, torvin.ID)
	if err != nil {
		t.Fatalf("NPCState: %v", err)
	}
	if st.Disposition != 0 || st.GoalStatus != GoalActive || st.LongTermGoal != "" {
		t.Errorf("default state %+v", st)
	}
}

func TestNPCStateRoundTrip(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)
	torvin, _ := s.CreateNPC(ctx, c.ID, "Torvin", "", "")

	want := NPCState{
		EntityID:      torvin.ID,
		LongTermGoal:  "Reclaim his family's forge",
		ShortTermGoal: "Find leverage over the guild",
		GoalStatus:    GoalBlocked,
		NextStep:      "Question the caravan master",
		Disposition:   2, DispositionReason: "you avenged his captain",
	}
	if err := s.SetNPCState(ctx, want); err != nil {
		t.Fatal(err)
	}

	got, err := s.NPCState(ctx, torvin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got %+v\nwant %+v", got, want)
	}

	// Upsert, not duplicate.
	want.ShortTermGoal = "Buy the guild master a drink"
	want.GoalStatus = GoalActive
	if err := s.SetNPCState(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.NPCState(ctx, torvin.ID); got.ShortTermGoal != want.ShortTermGoal {
		t.Errorf("update lost: %+v", got)
	}
}

// The chronicler moves disposition unattended from M7, so a runaway value must be
// impossible rather than merely unlikely.
func TestDispositionIsClamped(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)
	torvin, _ := s.CreateNPC(ctx, c.ID, "Torvin", "", "")

	for _, spec := range []struct{ set, want int }{{99, DispositionMax}, {-99, DispositionMin}, {1, 1}} {
		if err := s.SetNPCState(ctx, NPCState{EntityID: torvin.ID, Disposition: spec.set}); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.NPCState(ctx, torvin.ID); got.Disposition != spec.want {
			t.Errorf("set %d stored %d, want %d", spec.set, got.Disposition, spec.want)
		}
	}

	// And repeated deltas cannot escape the range either.
	for i := 0; i < 10; i++ {
		if err := s.AdjustDisposition(ctx, torvin.ID, 1, "helped again"); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := s.NPCState(ctx, torvin.ID)
	if got.Disposition != DispositionMax {
		t.Errorf("disposition %d after repeated deltas", got.Disposition)
	}
	if got.DispositionReason != "helped again" {
		t.Errorf("reason %q", got.DispositionReason)
	}

	if err := s.SetNPCState(ctx, NPCState{EntityID: torvin.ID, GoalStatus: "vibing"}); err == nil {
		t.Error("an unknown goal status should be rejected")
	}
	if err := s.SetNPCState(ctx, NPCState{}); err == nil {
		t.Error("state with no entity should be rejected")
	}
}

// Deleting an NPC must take their tags, goals and membership with them, or state stays
// attached to a name nobody remembers and leaks into later prompts.
func TestDeleteCharacterClearsEverything(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)
	torvin, _ := s.CreateNPC(ctx, c.ID, "Torvin", "", "")
	f, _ := s.CreateFaction(ctx, windaFaction(c.ID))

	if _, err := s.AddTag(ctx, c.ID, rules.Tag{
		Slug: "wounded", Label: "wounded", Polarity: -1,
		Scope: rules.ScopeUntilHealed, OwnerID: torvin.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNPCState(ctx, NPCState{EntityID: torvin.ID, LongTermGoal: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMembership(ctx, torvin.ID, f.ID, "captain"); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteCharacter(ctx, c.ID, torvin.ID); err != nil {
		t.Fatal(err)
	}

	if tags, _ := s.ActiveTags(ctx, c.ID, torvin.ID); len(tags) != 0 {
		t.Errorf("tags survived: %+v", tags)
	}
	if got, _ := s.NPCState(ctx, torvin.ID); got.LongTermGoal != "" {
		t.Errorf("state survived: %+v", got)
	}
	if fs, _ := s.FactionsOf(ctx, c.ID, torvin.ID); len(fs) != 0 {
		t.Errorf("membership survived: %+v", fs)
	}
	if err := s.DeleteCharacter(ctx, c.ID, torvin.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
}

func TestCharacterLoadsEitherKind(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)
	torvin, _ := s.CreateNPC(ctx, c.ID, "Torvin", "", "")

	if got, err := s.Character(ctx, pc.ID); err != nil || got.Kind != KindPC {
		t.Errorf("pc: %+v %v", got, err)
	}
	if got, err := s.Character(ctx, torvin.ID); err != nil || got.Kind != KindNPC {
		t.Errorf("npc: %+v %v", got, err)
	}
	if _, err := s.Character(ctx, "chr_missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
}
