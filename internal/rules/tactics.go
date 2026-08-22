package rules

import "math/rand/v2"

// Enemy behaviour, decided in Go.
//
// Four enemies at five seconds each is twenty seconds of a player watching a spinner between
// their own turns, so no enemy ever gets a model call. Go decides every enemy action and ONE
// Narrator call describes the whole round — which is already its job, and the only part of a
// fight a model is actually good at.
//
// Pure and deterministic, like the dice: seeded from (seed, turn, index), so a fight replays
// identically from the campaign seed alone and a bug report is reproducible.

// Sides. Two, because a three-way fight is a different feature and pretending otherwise would
// leave the targeting rule quietly wrong.
const (
	SideFriend = "friend"
	SideFoe    = "foe"
)

// Stance is how a combatant means to fight, chosen once when the fight opens.
//
// It is deliberately about INTENT rather than capability: nothing here says what a character
// can do, only what they will try, so a stance is something the story can justify rather than
// a stat block.
type Stance string

const (
	// StancePress closes and attacks. The default, and what most enemies do.
	StancePress Stance = "press"
	// StanceHold stays put and attacks whatever comes into reach. A guard on a door.
	StanceHold Stance = "hold"
	// StanceFlank prefers whoever is already busy, and closes on them.
	StanceFlank Stance = "flank"
	// StanceRanged attacks from wherever it is and backs off when engaged.
	StanceRanged Stance = "ranged"
	// StanceFlee withdraws every round and attacks nobody.
	StanceFlee Stance = "flee"
)

// ValidStances lists the stances, in the order a picker should offer them.
func ValidStances() []Stance {
	return []Stance{StancePress, StanceHold, StanceFlank, StanceRanged, StanceFlee}
}

// NormalizeStance maps whatever was supplied onto the vocabulary, defaulting to press.
//
// Defaulted rather than refused, for the reason an unknown action kind becomes "other": the
// skirmish agent picks these, and a fight that would not open because one enemy's stance was
// misspelled is a worse failure than a bandit who advances when it meant to hang back.
func NormalizeStance(raw string) Stance {
	for _, s := range ValidStances() {
		if string(s) == raw {
			return s
		}
	}
	return StancePress
}

// Combatant is one participant, as the tactics engine sees them.
//
// Rung comes from the wound ladder on their tags rather than from a column: a wound survives
// the fight, shows on the sheet and heals by the ordinary path, and duplicating it here would
// give a fight its own idea of how hurt somebody is.
type Combatant struct {
	ID     string
	Side   string
	Zone   int
	Stance Stance
	Rung   int
}

// Board is where a fight is happening.
//
// Zones are an ORDERED LIST and range is index distance — no grid, because this frontend has
// no libraries by design and a grid is a rendering problem before it is a rules one. "The
// doorway, the taproom, the stairs" is enough geometry to make closing and withdrawing mean
// something, which is all the tactics need.
type Board struct {
	Zones      []string
	Combatants []Combatant
}

// What a combatant does with its one action.
type Act string

const (
	ActAttack   Act = "attack"
	ActClose    Act = "close"
	ActWithdraw Act = "withdraw"
	ActHold     Act = "hold"
	// ActSkip is someone who is down. Not an action they chose.
	ActSkip Act = "skip"
)

// Move is one combatant's action for the round.
type Move struct {
	Actor  string
	Act    Act
	Target string // for attack
	Zone   int    // destination, for close and withdraw
}

// Plan decides what one combatant does this round.
//
// The policy, in order, and the order is the whole of it:
//
//  1. Down: skip. They are out, and nothing they intended matters any more.
//  2. Badly wounded and not pressing: withdraw. Anyone whose stance was not "keep going
//     whatever happens" stops when it starts going badly, which is what makes a fight feel
//     like people rather than tokens.
//  3. Someone reachable: attack. Reach is the same zone, or any zone for a ranged stance.
//  4. Otherwise: close one zone, which COSTS the action. Crossing the room is a thing you
//     spend a round on; without that, zones are decoration.
//
// rng breaks ties only. Every branch above is deterministic, so a fight replays identically
// and the randomness never decides whether something happens, only which of two equals it
// happens to.
func Plan(b Board, idx int, rng *rand.Rand) Move {
	if idx < 0 || idx >= len(b.Combatants) {
		return Move{}
	}
	me := b.Combatants[idx]
	move := Move{Actor: me.ID, Act: ActHold, Zone: me.Zone}

	if me.Rung >= len(woundLadder) {
		move.Act = ActSkip
		return move
	}

	enemies := b.standing(me.Side, false)
	if len(enemies) == 0 {
		// Nobody left to fight. Holding rather than inventing something to do: the caller
		// ends the fight, and a last flourish from a bandit alone in a room is prose the
		// Narrator would have to explain.
		return move
	}

	hurt := me.Rung >= len(woundLadder)-1 // one rung from down
	if me.Stance == StanceFlee || (hurt && me.Stance != StancePress) {
		move.Act, move.Zone = ActWithdraw, b.awayFrom(me, enemies)
		if move.Zone == me.Zone {
			// Cornered: nowhere further to go. Holding is the honest answer, and it is also
			// the one that gives the story somewhere to put "there is no way out".
			move.Act = ActHold
		}
		return move
	}

	if target, ok := b.pick(me, enemies, rng); ok {
		move.Act, move.Target = ActAttack, target.ID
		// A ranged fighter backs off once someone is on top of them, rather than trading
		// blows they chose a stance specifically to avoid.
		if me.Stance == StanceRanged && target.Zone == me.Zone {
			if away := b.awayFrom(me, enemies); away != me.Zone {
				return Move{Actor: me.ID, Act: ActWithdraw, Zone: away}
			}
		}
		return move
	}

	// Out of reach, and willing to close.
	if me.Stance == StanceHold || me.Stance == StanceRanged {
		return move
	}
	move.Act, move.Zone = ActClose, b.toward(me, enemies)
	if move.Zone == me.Zone {
		move.Act = ActHold
	}
	return move
}

// standing returns the combatants on the other side (or the same, when same is true) who are
// still in the fight.
func (b Board) standing(side string, same bool) []Combatant {
	out := make([]Combatant, 0, len(b.Combatants))
	for _, c := range b.Combatants {
		if (c.Side == side) != same {
			continue
		}
		if c.Rung >= len(woundLadder) {
			continue // down; not worth hitting and not a threat
		}
		out = append(out, c)
	}
	return out
}

// pick chooses who to attack, and reports whether anyone is in reach.
//
// Reach is the same zone, except for a ranged stance, which reaches anywhere. Among those in
// reach, a flanker prefers somebody already engaged with one of its allies; everyone else
// prefers whoever is furthest up the wound ladder, because finishing someone is worth more
// than spreading damage when a rung replaces rather than stacks.
func (b Board) pick(me Combatant, enemies []Combatant, rng *rand.Rand) (Combatant, bool) {
	inReach := make([]Combatant, 0, len(enemies))
	for _, e := range enemies {
		if me.Stance == StanceRanged || e.Zone == me.Zone {
			inReach = append(inReach, e)
		}
	}
	if len(inReach) == 0 {
		return Combatant{}, false
	}

	best, bestScore := inReach[0], -1
	ties := 0
	for _, e := range inReach {
		score := e.Rung
		if me.Stance == StanceFlank && b.engaged(me.Side, e.Zone) {
			// Worth more than any wound rung, so a flanker goes where the fight already is.
			score += len(woundLadder) + 1
		}
		switch {
		case score > bestScore:
			best, bestScore, ties = e, score, 1
		case score == bestScore:
			ties++
			// Reservoir sampling over the tied candidates: one rng draw per tie, and the
			// same draw sequence for the same seed.
			if rng != nil && rng.IntN(ties) == 0 {
				best = e
			}
		}
	}
	return best, true
}

// engaged reports whether anyone on side is standing in this zone.
func (b Board) engaged(side string, zone int) bool {
	for _, c := range b.Combatants {
		if c.Side == side && c.Zone == zone && c.Rung < len(woundLadder) {
			return true
		}
	}
	return false
}

// toward returns the zone one step closer to the nearest enemy.
func (b Board) toward(me Combatant, enemies []Combatant) int {
	target, ok := b.nearest(me, enemies)
	if !ok {
		return me.Zone
	}
	return b.step(me.Zone, target.Zone)
}

// awayFrom returns the zone one step further from the nearest enemy, clamped to the board.
func (b Board) awayFrom(me Combatant, enemies []Combatant) int {
	target, ok := b.nearest(me, enemies)
	if !ok {
		return me.Zone
	}
	away := me.Zone - sign(target.Zone-me.Zone)
	if target.Zone == me.Zone {
		// Standing on top of each other: any direction is away. Prefer back down the list,
		// falling forward when there is no room, so a cornered fighter is really cornered.
		away = me.Zone - 1
		if away < 0 {
			away = me.Zone + 1
		}
	}
	if away < 0 || away >= len(b.Zones) {
		return me.Zone
	}
	return away
}

// nearest returns the closest enemy by zone distance, ties going to the earliest listed so the
// result does not depend on map ordering anywhere.
func (b Board) nearest(me Combatant, enemies []Combatant) (Combatant, bool) {
	if len(enemies) == 0 {
		return Combatant{}, false
	}
	best, bestDist := enemies[0], abs(enemies[0].Zone-me.Zone)
	for _, e := range enemies[1:] {
		if d := abs(e.Zone - me.Zone); d < bestDist {
			best, bestDist = e, d
		}
	}
	return best, true
}

// step returns the zone one move from `from` in the direction of `to`.
func (b Board) step(from, to int) int {
	next := from + sign(to-from)
	if next < 0 || next >= len(b.Zones) {
		return from
	}
	return next
}

func sign(n int) int {
	switch {
	case n > 0:
		return 1
	case n < 0:
		return -1
	default:
		return 0
	}
}
