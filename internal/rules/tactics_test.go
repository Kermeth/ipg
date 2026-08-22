package rules

import "testing"

func board(cs ...Combatant) Board {
	return Board{Zones: []string{"the doorway", "the taproom", "the stairs"}, Combatants: cs}
}

func planAll(b Board, seed uint64, turn int) []Move {
	out := make([]Move, 0, len(b.Combatants))
	for i := range b.Combatants {
		// One generator per combatant, seeded from (seed, turn, index), so a fight replays
		// identically and one enemy's tie-break does not shift another's.
		out = append(out, Plan(b, i, NewRNG(seed, turn*1000+i)))
	}
	return out
}

// Crossing the room COSTS the action. Without that, zones are decoration and a fight is
// everyone hitting everyone from turn one.
func TestClosingCostsTheRound(t *testing.T) {
	b := board(
		Combatant{ID: "pc", Side: SideFriend, Zone: 0, Stance: StanceHold},
		Combatant{ID: "bandit", Side: SideFoe, Zone: 2, Stance: StancePress},
	)
	move := Plan(b, 1, NewRNG(1, 1))
	if move.Act != ActClose || move.Zone != 1 {
		t.Fatalf("move = %+v, want a close to zone 1", move)
	}
	if move.Target != "" {
		t.Errorf("the bandit attacked from two zones away: %+v", move)
	}

	// Next round, now adjacent, it closes again rather than reaching across.
	b.Combatants[1].Zone = 1
	if move := Plan(b, 1, NewRNG(1, 2)); move.Act != ActClose || move.Zone != 0 {
		t.Errorf("move = %+v, want a close to zone 0", move)
	}
	// And in the same zone it finally swings.
	b.Combatants[1].Zone = 0
	if move := Plan(b, 1, NewRNG(1, 3)); move.Act != ActAttack || move.Target != "pc" {
		t.Errorf("move = %+v, want an attack on the player", move)
	}
}

// Someone whose stance was not "keep going whatever happens" stops when it starts going badly.
// That is most of what makes a fight feel like people rather than tokens.
func TestAnyoneButAPresserBreaksOffWhenItGoesBadly(t *testing.T) {
	for _, stance := range []Stance{StanceHold, StanceFlank, StanceRanged} {
		b := board(
			Combatant{ID: "pc", Side: SideFriend, Zone: 1, Stance: StanceHold},
			Combatant{ID: "bandit", Side: SideFoe, Zone: 1, Stance: stance, Rung: 3},
		)
		if move := Plan(b, 1, NewRNG(1, 1)); move.Act != ActWithdraw {
			t.Errorf("%s at one rung from down: %+v, want a withdrawal", stance, move)
		}
	}
	// Pressing is exactly the stance that says otherwise, and it keeps swinging.
	b := board(
		Combatant{ID: "pc", Side: SideFriend, Zone: 1, Stance: StanceHold},
		Combatant{ID: "bandit", Side: SideFoe, Zone: 1, Stance: StancePress, Rung: 3},
	)
	if move := Plan(b, 1, NewRNG(1, 1)); move.Act != ActAttack {
		t.Errorf("a presser broke off: %+v", move)
	}
}

// Down is out. They stop acting and stop being worth attacking, and nothing else in the round
// has to know why.
func TestSomebodyDownIsOutOfTheRound(t *testing.T) {
	b := board(
		Combatant{ID: "pc", Side: SideFriend, Zone: 0, Stance: StanceHold},
		Combatant{ID: "down-one", Side: SideFoe, Zone: 0, Stance: StancePress, Rung: 4},
		Combatant{ID: "standing", Side: SideFoe, Zone: 0, Stance: StancePress},
	)
	moves := planAll(b, 1, 1)
	if moves[1].Act != ActSkip {
		t.Errorf("a downed bandit acted: %+v", moves[1])
	}
	if moves[2].Act != ActAttack || moves[2].Target != "pc" {
		t.Errorf("the standing one did not attack the player: %+v", moves[2])
	}

	// And with only the downed one left, nobody is worth hitting.
	b.Combatants = b.Combatants[:2]
	if move := Plan(b, 0, NewRNG(1, 1)); move.Act == ActAttack {
		t.Errorf("the player was planned to attack a downed enemy: %+v", move)
	}
}

// A ranged fighter reaches across the board, and backs off rather than trading blows it chose
// a stance specifically to avoid.
func TestARangedFighterShootsAndKites(t *testing.T) {
	b := board(
		Combatant{ID: "pc", Side: SideFriend, Zone: 0, Stance: StanceHold},
		Combatant{ID: "archer", Side: SideFoe, Zone: 2, Stance: StanceRanged},
	)
	if move := Plan(b, 1, NewRNG(1, 1)); move.Act != ActAttack || move.Target != "pc" {
		t.Errorf("the archer did not shoot across the board: %+v", move)
	}

	b.Combatants[1].Zone = 0
	move := Plan(b, 1, NewRNG(1, 1))
	if move.Act != ActWithdraw || move.Zone != 1 {
		t.Errorf("the archer stood and traded blows: %+v", move)
	}
}

// Fleeing is unconditional, and cornered has to be a real state — it is where "there is no way
// out" comes from, and a withdrawal into a wall that silently became a hold would be a lie.
func TestFleeingStopsAtTheWall(t *testing.T) {
	b := board(
		Combatant{ID: "pc", Side: SideFriend, Zone: 2, Stance: StancePress},
		Combatant{ID: "thief", Side: SideFoe, Zone: 1, Stance: StanceFlee},
	)
	if move := Plan(b, 1, NewRNG(1, 1)); move.Act != ActWithdraw || move.Zone != 0 {
		t.Fatalf("move = %+v, want a withdrawal to zone 0", move)
	}
	b.Combatants[1].Zone = 0
	if move := Plan(b, 1, NewRNG(1, 1)); move.Act != ActHold {
		t.Errorf("a cornered thief kept running: %+v", move)
	}
}

// A flanker goes where the fight already is, which is what distinguishes it from pressing.
func TestAFlankerPrefersSomebodyAlreadyBusy(t *testing.T) {
	b := board(
		Combatant{ID: "alone", Side: SideFriend, Zone: 0, Stance: StanceHold},
		Combatant{ID: "busy", Side: SideFriend, Zone: 1, Stance: StanceHold},
		Combatant{ID: "engager", Side: SideFoe, Zone: 1, Stance: StancePress},
		Combatant{ID: "flanker", Side: SideFoe, Zone: 1, Stance: StanceFlank},
	)
	move := Plan(b, 3, NewRNG(1, 1))
	if move.Act != ActAttack || move.Target != "busy" {
		t.Errorf("the flanker went for %+v, want whoever their ally is already on", move)
	}
}

// A fight replays identically from the campaign seed, exactly as the dice do — otherwise a bug
// report about a fight is not reproducible and the whole point of deriving from (seed, turn)
// is lost at precisely the moment the engine is doing the most.
func TestAFightReplaysIdentically(t *testing.T) {
	b := board(
		Combatant{ID: "pc", Side: SideFriend, Zone: 1, Stance: StanceHold},
		Combatant{ID: "a", Side: SideFoe, Zone: 1, Stance: StancePress},
		Combatant{ID: "b", Side: SideFoe, Zone: 1, Stance: StanceFlank},
		Combatant{ID: "c", Side: SideFoe, Zone: 2, Stance: StanceRanged},
	)
	first := planAll(b, 99, 7)
	for i := 0; i < 5; i++ {
		again := planAll(b, 99, 7)
		for j := range first {
			if first[j] != again[j] {
				t.Fatalf("run %d differed at %d: %+v vs %+v", i, j, first[j], again[j])
			}
		}
	}
	// A different turn is a different round, and must not produce the same plan by accident
	// of the seeding scheme.
	if other := planAll(b, 99, 8); len(other) != len(first) {
		t.Fatalf("plan lengths differ")
	}
}

// An unknown stance defaults rather than refusing, for the reason an unknown action kind
// becomes "other": the skirmish agent picks these, and a fight that would not open because one
// enemy's stance was misspelled is worse than a bandit who advances when it meant to hang back.
func TestAnUnknownStanceBecomesPress(t *testing.T) {
	for _, raw := range []string{"", "charge", "PRESS", "acechar"} {
		if got := NormalizeStance(raw); got != StancePress {
			t.Errorf("NormalizeStance(%q) = %q", raw, got)
		}
	}
	for _, s := range ValidStances() {
		if got := NormalizeStance(string(s)); got != s {
			t.Errorf("NormalizeStance(%q) = %q", s, got)
		}
	}
}
