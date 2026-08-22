package store

import (
	"context"
	"testing"

	"ipg/internal/rules"
)

func twoSides(pc, foe string) []NewCombatant {
	return []NewCombatant{
		{EntityID: pc, Side: rules.SideFriend, Zone: 0, Stance: "press", Acts: ActsBefore},
		{EntityID: foe, Side: rules.SideFoe, Zone: 1, Stance: "press", Acts: ActsAfter},
	}
}

// Two boards claiming the same round is a bug, and resolving it by discarding whichever came
// first would lose a fight the player was in the middle of.
func TestOnlyOneFightRunsAtATime(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)
	foe, _ := s.CreateNPC(ctx, c.ID, "Bandit", "A road-thief.", "Terse.")

	zones := []string{"the doorway", "the taproom"}
	if _, err := s.OpenFight(ctx, c.ID, "", zones, twoSides(pc.ID, foe.ID), 3); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenFight(ctx, c.ID, "", zones, twoSides(pc.ID, foe.ID), 4); err == nil {
		t.Error("a second fight opened while one was running")
	}

	if err := s.EndFight(ctx, c.ID, "they ran", 6); err != nil {
		t.Fatal(err)
	}
	open, err := s.OpenFightOf(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if open.Open() {
		t.Errorf("the fight is still running: %+v", open)
	}
	// And once it is closed, another can start.
	if _, err := s.OpenFight(ctx, c.ID, "", zones, twoSides(pc.ID, foe.ID), 7); err != nil {
		t.Errorf("a fight could not start after the last one ended: %v", err)
	}
}

// A fight with nothing to fight would open, never resolve, and hold the campaign's one fight
// slot until somebody noticed.
func TestAFightNeedsSomebodyOnEachSide(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	only := []NewCombatant{{EntityID: pc.ID, Side: rules.SideFriend, Zone: 0}}
	if _, err := s.OpenFight(ctx, c.ID, "", []string{"here"}, only, 1); err == nil {
		t.Error("a fight opened with nobody to fight")
	}
	if _, err := s.OpenFight(ctx, c.ID, "", []string{"here"}, nil, 1); err == nil {
		t.Error("an empty fight opened")
	}
}

// No hit points anywhere. A rung is a tag on the character, so a wound survives the fight,
// shows on their sheet and heals by the ordinary path — and a fight-shaped second idea of how
// hurt somebody is would disagree with it the first time anyone was hurt outside one.
func TestAWoundOutlivesTheFightItCameFrom(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)
	foe, _ := s.CreateNPC(ctx, c.ID, "Bandit", "A road-thief.", "Terse.")

	if _, err := s.OpenFight(ctx, c.ID, "", []string{"here"}, twoSides(pc.ID, foe.ID), 1); err != nil {
		t.Fatal(err)
	}
	wounded, _ := rules.Canonical("wounded")
	if _, err := s.AddTag(ctx, c.ID, rules.Tag{
		Slug: "wounded", Polarity: wounded.Polarity, Scope: wounded.Scope,
		OwnerID: foe.ID, CreatedTurn: 2,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.EndFight(ctx, c.ID, "they broke", 5); err != nil {
		t.Fatal(err)
	}
	// A scene ends too, which retires scene-scoped tags. A wound is until-healed and stays.
	if _, err := s.ExpireBoundary(ctx, c.ID, rules.BoundaryScene, 6); err != nil {
		t.Fatal(err)
	}

	held, err := s.ActiveTags(ctx, c.ID, foe.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rules.Rung(held) == rules.Unhurt {
		t.Errorf("the wound went away with the fight: %+v", held)
	}
}

// The manual path is what makes the layout agent optional rather than required: if the call
// fails, the board is ticked in by hand.
func TestABoardCanBeCorrectedByHand(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)
	foe, _ := s.CreateNPC(ctx, c.ID, "Bandit", "A road-thief.", "Terse.")
	other, _ := s.CreateNPC(ctx, c.ID, "Second", "Another.", "Terse.")

	fight, err := s.OpenFight(ctx, c.ID, "", []string{"the doorway", "the taproom"},
		twoSides(pc.ID, foe.ID), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetCombatant(ctx, fight.ID, NewCombatant{
		EntityID: other.ID, Side: rules.SideFoe, Zone: 1, Stance: "ranged",
	}); err != nil {
		t.Fatal(err)
	}
	// Setting the same person again corrects them rather than adding a second row.
	if err := s.SetCombatant(ctx, fight.ID, NewCombatant{
		EntityID: other.ID, Side: rules.SideFoe, Zone: 0, Stance: "flee",
	}); err != nil {
		t.Fatal(err)
	}

	combatants, err := s.Combatants(ctx, fight.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(combatants) != 3 {
		t.Fatalf("combatants = %+v", combatants)
	}
	for _, cb := range combatants {
		if cb.EntityID == other.ID && (cb.Zone != 0 || cb.Stance != "flee") {
			t.Errorf("the correction did not land: %+v", cb)
		}
	}

	if err := s.RemoveCombatant(ctx, fight.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	combatants, _ = s.Combatants(ctx, fight.ID)
	if len(combatants) != 2 {
		t.Errorf("combatants after removal = %+v", combatants)
	}
}

// An unparseable board leaves one zone rather than none: with no zones every index is out of
// range, nobody can stand anywhere, and the fight becomes unresolvable rather than merely flat.
func TestABrokenBoardStillHasSomewhereToStand(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)
	foe, _ := s.CreateNPC(ctx, c.ID, "Bandit", "A road-thief.", "Terse.")

	fight, err := s.OpenFight(ctx, c.ID, "", []string{"here"}, twoSides(pc.ID, foe.ID), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE fights SET zones = ? WHERE id = ?`, "{not json", fight.ID); err != nil {
		t.Fatal(err)
	}

	open, err := s.OpenFightOf(ctx, c.ID)
	if err != nil {
		t.Fatalf("a malformed board made the fight unreadable: %v", err)
	}
	if len(open.Zones) == 0 {
		t.Error("the board has nowhere to stand")
	}
}
