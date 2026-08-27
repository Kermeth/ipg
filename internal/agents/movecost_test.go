package agents

import (
	"testing"

	"ipg/internal/rules"
)

// Only a hard move whose gloss already names something mechanical carries a cost, and the slug
// has to be one the condition catalog holds — loadMoves panics otherwise, so reaching this test
// at all is half the assertion.
func TestOnlyHardMovesCostAnything(t *testing.T) {
	armed := 0
	for slug, m := range moveCatalog {
		if m.Condition == "" {
			continue
		}
		armed++
		if !m.Hard {
			t.Errorf("%s is soft and costs %q", slug, m.Condition)
		}
		c, known := rules.Canonical(m.Condition)
		if !known {
			t.Errorf("%s costs %q, which is not in the condition catalog", slug, m.Condition)
			continue
		}
		if c.Polarity >= 0 {
			t.Errorf("%s costs %q, polarity %+d — a move that helps is not pressure",
				slug, m.Condition, c.Polarity)
		}
	}
	// A guard against the arm quietly spreading. Most moves have no honest slug for what they
	// do, and a generic one would be worse than none.
	if armed == 0 {
		t.Fatal("no move carries a condition; the arm is inert")
	}
	if armed > 3 {
		t.Errorf("%d moves carry a condition — that is more than the catalog has glosses for", armed)
	}
}

// A cost may only follow a beat the world was ALLOWED to press hard on. Every armed move is
// hard, and AllowedMoves already refuses hard moves on a full success — so the arm cannot fire
// on a beat that went the player's way.
func TestAnArmedMoveIsNeverAllowedOnAFullSuccess(t *testing.T) {
	for _, slug := range AllowedMoves(bandFull, nil, PaceEven) {
		if got := MoveCondition(slug); got != "" {
			t.Errorf("%s carries the cost %q and is allowed on a full success", slug, got)
		}
	}
}

// MoveCondition is a lookup, so an unknown slug answers "nothing" rather than panicking on the
// turn loop's behalf: direct() falls back to a seeded move, and a slug that somehow escaped the
// catalog must cost the player nothing at all.
func TestMoveConditionIsSilentOnAnUnknownSlug(t *testing.T) {
	if got := MoveCondition("no-such-move"); got != "" {
		t.Errorf("MoveCondition on an unknown slug = %q, want empty", got)
	}
	if got := MoveCondition(""); got != "" {
		t.Errorf("MoveCondition on an empty slug = %q, want empty", got)
	}
	if got := MoveCondition("take-away-their-footing"); got != "exposed" {
		t.Errorf("MoveCondition = %q, want exposed", got)
	}
}
