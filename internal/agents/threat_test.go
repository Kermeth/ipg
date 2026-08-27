package agents

import "testing"

// A clock reaches every prompt as words, and the bands are a FRACTION rather than an index
// because a clock's length varies per threat. A six-segment threat and a twelve-segment one at
// the same fraction are the same distance away in the fiction, and a model told "segment 7"
// would have to know how long the clock was to make anything of it.
func TestNearnessIsBandedByFractionNotByCount(t *testing.T) {
	// The same three-quarters of the way, on two very different clocks.
	if short, long := NearnessWord(3, 4), NearnessWord(9, 12); short != long {
		t.Errorf("the same distance reads %q on a short clock and %q on a long one", short, long)
	}
	// Empty is the far end of both.
	if got := NearnessWord(0, 12); got != nearnessWords[0] {
		t.Errorf("an untouched clock reads %q", got)
	}
	// And a full one is not a distance at all: "here" has to read differently from "almost
	// here", or an opening beat has no way to tell an arrival from a warning.
	if got := NearnessWord(4, 4); got != "here" {
		t.Errorf("a full clock reads %q", got)
	}
	if NearnessWord(3, 4) == NearnessWord(4, 4) {
		t.Error("the last segment before arriving reads the same as having arrived")
	}
}

// Nothing here may panic or read past the end of the ladder, whatever it is handed. The clock
// bounds live in the store and the words live here, so this function is the seam between them.
func TestNearnessSurvivesNonsense(t *testing.T) {
	for _, tc := range []struct{ filled, segments int }{
		{0, 0}, {-1, 4}, {99, 4}, {1, -1}, {0, 1}, {1, 1},
	} {
		if got := NearnessWord(tc.filled, tc.segments); got == "" {
			t.Errorf("NearnessWord(%d, %d) is empty", tc.filled, tc.segments)
		}
	}
}

// Only a soft move may wind, and the two that do are the two the complaint was about.
//
// TestOnlyItemStatesSuppress's discipline: pin that a flag is set where it is meant to be and
// nowhere else, because the risk is somebody copying an entry between files and giving the flag
// a second meaning nothing implements. The load-time panic covers the hardness rule; this
// covers the catalog actually carrying it.
func TestOnlyForeshadowingMovesWind(t *testing.T) {
	winds := 0
	for slug, m := range moveCatalog {
		if !m.Winds {
			continue
		}
		winds++
		if m.Hard {
			t.Errorf("%s is hard and winds a clock, so a beat charges twice", slug)
		}
	}
	if winds != 2 {
		t.Errorf("%d moves wind a clock, want the two that foreshadow", winds)
	}
	for _, slug := range []string{"show-a-sign-of-an-approaching-threat", "announce-offscreen-badness"} {
		if !MoveWinds(slug) {
			t.Errorf("%s does not wind, so the world can foreshadow forever again", slug)
		}
	}
	// An unknown slug does not wind, matching MoveCondition and VoicedMove: a grammar
	// KoboldCpp cannot parse is discarded silently, so a move slug is untrusted text.
	if MoveWinds("not-a-move") || MoveWinds("") {
		t.Error("an unknown slug winds a clock")
	}
}
