package rules

// The wound ladder: four rungs a character climbs as a fight goes badly for them.
//
// A rung REPLACES the one below it — advancing is a remove and an add, never a second tag.
// That keeps the unique index untroubled, but the real reason is the dice.
//
// Target tags INVERT: a condition on the person being hit helps whoever is hitting them. A
// stacking ladder would therefore hand the attacker +1, then +2, then +3 as the enemy weakens,
// and on a 2d6 bell curve a +3 is not a modifier but an answer — the first solid hit would
// decide the fight and the remaining rounds would be a formality.
//
// The cost of replacing, stated plainly: a badly-wounded bandit is exactly as easy to hit as a
// grazed one. The track is narrative depth plus a countdown to `down`, not escalating
// advantage. Nothing in the engine forbids stacking — polarity is per-tag and modifiers
// already sum — so this is a dice-curve judgement rather than a constraint. If escalation is
// wanted, `bleeding` already exists as a separate referee consequence and stacks with any rung.
var woundLadder = []string{"grazed", "wounded", "badly-wounded", "down"}

// WoundLadder returns the rungs, lightest first. A fresh slice: it feeds a UI and a validator.
func WoundLadder() []string {
	out := make([]string, len(woundLadder))
	copy(out, woundLadder)
	return out
}

// Unhurt is the rung of someone with nothing from the ladder on them.
const Unhurt = 0

// Rung reports how far up the ladder a set of tags reaches: 0 for unhurt, 1 for grazed, up to
// len(woundLadder) for down.
//
// The HIGHEST rung present wins, rather than the first found. Advancing replaces, so two rungs
// should never coexist — but a chronicler pass, a hand edit or an item grant could put a second
// one there, and reading the lighter of the two would let a `down` enemy go on fighting.
func Rung(held []Tag) int {
	best := Unhurt
	for _, t := range held {
		for i, slug := range woundLadder {
			if t.Slug == slug && i+1 > best {
				best = i + 1
			}
		}
	}
	return best
}

// IsDown reports whether someone has run out of ladder.
//
// Not "dead": what `down` means is the story's business, and the engine's only interest is
// that they stop acting and stop being worth attacking.
func IsDown(held []Tag) bool { return Rung(held) >= len(woundLadder) }

// Advance moves someone one rung up the ladder, as ops for the store to apply.
//
// Returns the remove and the add together so they land in one pass: an add without the remove
// is a stack, and a remove without the add is a free heal.
//
// At the top of the ladder it returns nothing. There is nothing worse than down, and repeating
// the top rung would write the same tag twice — which AddTag treats as a no-op anyway, but
// silently, and a caller counting ops would think something happened.
func Advance(held []Tag, owner string) []TagOp {
	rung := Rung(held)
	if rung >= len(woundLadder) {
		return nil
	}

	ops := make([]TagOp, 0, 2)
	if rung > Unhurt {
		ops = append(ops, TagOp{Op: OpRemove, Owner: owner, Slug: woundLadder[rung-1]})
	}
	next := woundLadder[rung]
	c, ok := catalog[next]
	if !ok {
		// The ladder and the catalog are declared in different files and could drift. A rung
		// with no canonical entry would otherwise become a tag with polarity zero, which
		// Valid() rejects — so the whole advance is dropped rather than half applied.
		return nil
	}
	ops = append(ops, TagOp{
		Op: OpAdd, Owner: owner, Slug: next,
		Polarity: c.Polarity, Scope: c.Scope, Label: CanonicalLabel(next, "en"),
	})
	return ops
}
