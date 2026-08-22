package rules

import "testing"

func held(slugs ...string) []Tag {
	out := make([]Tag, 0, len(slugs))
	for _, s := range slugs {
		c, _ := Canonical(s)
		out = append(out, Tag{Slug: s, Polarity: c.Polarity, Scope: c.Scope})
	}
	return out
}

// A rung REPLACES the one below it, and the reason is the dice rather than the schema. Target
// tags invert, so a stacking ladder hands the attacker +1, +2, +3 as the enemy weakens — and
// on a 2d6 curve a +3 is not a modifier but an answer.
func TestAdvancingReplacesTheRungBelow(t *testing.T) {
	ops := Advance(held("grazed"), OwnerTarget)
	if len(ops) != 2 {
		t.Fatalf("ops = %+v, want a remove and an add", ops)
	}
	if ops[0].Op != OpRemove || ops[0].Slug != "grazed" {
		t.Errorf("first op %+v, want grazed removed", ops[0])
	}
	if ops[1].Op != OpAdd || ops[1].Slug != "wounded" {
		t.Errorf("second op %+v, want wounded added", ops[1])
	}
	// The add carries catalog polarity and scope, so nothing downstream has to look them up
	// and nothing can disagree about what a wound is.
	if ops[1].Polarity != -1 || ops[1].Scope != ScopeUntilHealed {
		t.Errorf("the rung was added as %+v", ops[1])
	}

	// From nothing, there is no remove: an unhurt character has no rung to take away.
	first := Advance(nil, OwnerTarget)
	if len(first) != 1 || first[0].Op != OpAdd || first[0].Slug != "grazed" {
		t.Errorf("the first wound = %+v", first)
	}
}

// The whole point, spelled out against the resolver: three hits leave one tag, not three, so
// the attacker's bonus never compounds.
func TestThreeHitsLeaveOneRungAndOneModifier(t *testing.T) {
	on := []Tag{}
	for i := 0; i < 3; i++ {
		for _, op := range Advance(on, OwnerTarget) {
			switch op.Op {
			case OpRemove:
				kept := on[:0]
				for _, tag := range on {
					if tag.Slug != op.Slug {
						kept = append(kept, tag)
					}
				}
				on = kept
			case OpAdd:
				on = append(on, Tag{Slug: op.Slug, Polarity: op.Polarity, Scope: op.Scope})
			}
		}
	}
	if len(on) != 1 || on[0].Slug != "badly-wounded" {
		t.Fatalf("after three hits: %+v", on)
	}

	// And the attacker gets exactly +1 out of it, not +3.
	res := Resolve(Request{
		Kind: KindAttack, Seed: 1, Turn: 1,
		Actor:       Participant{ID: "chr_1"},
		Target:      &Participant{ID: "chr_2", Tags: on},
		TargetSlugs: []string{"badly-wounded"},
	})
	if res.Outcome.Net != 1 {
		t.Errorf("net %d, want 1 — the ladder is compounding", res.Outcome.Net)
	}
}

// There is nothing worse than down, and repeating the top rung would write the same tag twice.
// AddTag treats that as a no-op, silently — so a caller counting ops would think something
// happened when nothing did.
func TestThereIsNothingBelowDown(t *testing.T) {
	if ops := Advance(held("down"), OwnerTarget); ops != nil {
		t.Errorf("advancing past down returned %+v", ops)
	}
	if !IsDown(held("down")) {
		t.Error("down is not down")
	}
	if IsDown(held("badly-wounded")) {
		t.Error("badly wounded reads as out of the fight")
	}
}

// Advancing replaces, so two rungs should never coexist — but a chronicler pass, a hand edit
// or an item grant could put a second one there, and reading the lighter of the two would let
// a `down` enemy go on fighting.
func TestTheWorstRungWins(t *testing.T) {
	if got := Rung(held("grazed", "down", "wounded")); got != len(woundLadder) {
		t.Errorf("Rung = %d, want %d", got, len(woundLadder))
	}
	if got := Rung(held("bleeding", "exhausted")); got != Unhurt {
		t.Errorf("Rung of unrelated conditions = %d, want %d", got, Unhurt)
	}
	// Advancing from a doubled state still lands one rung past the worst of them.
	ops := Advance(held("grazed", "badly-wounded"), OwnerTarget)
	if len(ops) != 2 || ops[1].Slug != "down" {
		t.Errorf("ops = %+v", ops)
	}
}

// Every rung has to be in the condition catalog, or Advance produces a tag with polarity zero
// that Valid() rejects — a wound that silently does not land.
func TestEveryRungIsCanonicalAndPermanentEnough(t *testing.T) {
	for _, slug := range WoundLadder() {
		c, ok := Canonical(slug)
		if !ok {
			t.Errorf("%q is on the ladder and not in the catalog", slug)
			continue
		}
		if c.Polarity != -1 {
			t.Errorf("%q has polarity %d", slug, c.Polarity)
		}
		// A wound must outlive the exchange that caused it and the scene it happened in.
		// until-healed is the only scope that says so.
		if c.Scope != ScopeUntilHealed {
			t.Errorf("%q has scope %q, want %q", slug, c.Scope, ScopeUntilHealed)
		}
	}
}
