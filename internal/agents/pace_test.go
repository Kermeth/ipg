package agents

import (
	"slices"
	"strings"
	"testing"
)

// PaceEven has to be today's behaviour exactly, because every measurement recorded on this
// package was taken under it. The proof is mostly the diff — every existing test in
// moves_test.go gained an argument and changed no assertion — and this pins the two numbers
// that diff rests on.
func TestEvenPaceLeavesEveryThresholdWhereItWas(t *testing.T) {
	if got := patienceFor(PaceEven); got != PatienceLimit {
		t.Errorf("patience at an even pace is %d, want PatienceLimit (%d)", got, PatienceLimit)
	}
	if got := reliefAfter(PaceEven); got != ReliefLimit {
		t.Errorf("relief at an even pace is %d, want ReliefLimit (%d)", got, ReliefLimit)
	}
	// And an unrecognised pace is even, which is what makes migration 023's hardcoded default
	// harmless if it ever drifts from the Go vocabulary.
	if got := NormalizePace("loud"); got != PaceEven {
		t.Errorf("an unknown pace resolved to %q, not the safe default", got)
	}
	if got := NormalizePace(""); got != PaceEven {
		t.Errorf("an empty pace resolved to %q, not the safe default", got)
	}
}

// The invariant that decides whether this feature is safe: a bad roll costs something at every
// pace. A calm scene that could make a miss harmless would make the dice decoration, which is
// dropRelief's argument one system over.
//
// It holds by construction rather than by a special case — `patient` is consulted only on
// bandNone and the relief rule already carries `band != bandMiss` — and this is the test that
// says so out loud, because "by construction" is a property of code somebody can edit.
func TestAMissStillCostsSomethingAtEveryPace(t *testing.T) {
	// Six hard beats running: the most relieving history that exists, which at any pace but
	// pressing is well past the point where relief is bought everywhere it can be.
	relieved := slices.Repeat([]string{"inflict-a-cost"}, 6)

	for _, pace := range ValidPaces() {
		allowed := AllowedMoves(bandMiss, relieved, pace)
		costly := 0
		for _, slug := range allowed {
			if MoveCondition(slug) != "" {
				costly++
			}
		}
		if costly == 0 {
			t.Errorf("at pace %q a miss bought no cost at all: %v", pace, allowed)
		}
	}
}

// What pressing actually buys, stated as the thing the player asked for: the world may take
// something away in a scene where nobody rolled, without waiting three beats for permission.
func TestPressingLandsSomethingAfterOneQuietBeat(t *testing.T) {
	oneSoft := []string{"a-quiet-moment"}

	pressing := AllowedMoves(bandNone, oneSoft, PacePressing)
	if !slices.ContainsFunc(pressing, func(s string) bool { return MoveCondition(s) != "" }) {
		t.Errorf("a pressing scene could not press after a quiet beat: %v", pressing)
	}
	// The same history at an even pace cannot: PatienceLimit is three.
	even := AllowedMoves(bandNone, oneSoft, PaceEven)
	if slices.ContainsFunc(even, func(s string) bool { return MoveCondition(s) != "" }) {
		t.Errorf("an even scene pressed after one beat, so the pace bought nothing: %v", even)
	}
}

// And what calm buys: the fuse still exists, it is just long enough that a scene meant to
// breathe usually ends before it burns down.
func TestCalmHoldsTheFuseLongerThanEven(t *testing.T) {
	three := slices.Repeat([]string{"a-quiet-moment", "reveal-an-unwelcome-truth"}, 3)[:PatienceLimit]

	if slices.ContainsFunc(AllowedMoves(bandNone, three, PaceCalm),
		func(s string) bool { return MoveCondition(s) != "" }) {
		t.Error("a calm scene lit the fuse at PatienceLimit, same as an even one")
	}
	// Long enough is not forever. Enough quiet and even a calm scene may press.
	long := slices.Repeat([]string{"a-quiet-moment", "reveal-an-unwelcome-truth"}, 6)
	if !slices.ContainsFunc(AllowedMoves(bandNone, long, PaceCalm),
		func(s string) bool { return MoveCondition(s) != "" }) {
		t.Error("a calm scene can never press at all, however long the world waits")
	}
}

// Relentlessness is monotony at an even pace and the point at a pressing one.
func TestPressingPressesThreeTimesRunning(t *testing.T) {
	twoHard := []string{"inflict-a-cost", "inflict-a-cost"}

	if !slices.ContainsFunc(AllowedMoves(bandPartial, twoHard, PacePressing),
		func(s string) bool { return MoveCondition(s) != "" }) {
		t.Error("a pressing scene bought relief after two hard beats, same as an even one")
	}
	if slices.ContainsFunc(AllowedMoves(bandPartial, twoHard, PaceEven),
		func(s string) bool { return MoveCondition(s) != "" }) {
		t.Error("an even scene did not buy relief after two hard beats")
	}
	// Calm buys it after one.
	oneHard := []string{"inflict-a-cost"}
	if slices.ContainsFunc(AllowedMoves(bandPartial, oneHard, PaceCalm),
		func(s string) bool { return MoveCondition(s) != "" }) {
		t.Error("a calm scene did not buy relief after a single hard beat")
	}
}

// The rhythm is derived from the record, so it survives a restart and replays identically for
// free. No RNG, no (seed, turn), no running generator.
func TestTheRhythmNeverPressesTwiceRunning(t *testing.T) {
	if got := NextPace([]string{PacePressing, PaceEven, PaceEven}); got != PaceCalm {
		t.Errorf("a pressing scene was followed by %q, not a calm one", got)
	}
}

func TestScenesWithoutPressureBuyAPressingOne(t *testing.T) {
	quiet := slices.Repeat([]string{PaceEven}, PaceFuse)
	if got := NextPace(quiet); got != PacePressing {
		t.Errorf("%d scenes without pressure bought %q", PaceFuse, got)
	}
	// One short of the fuse is not the fuse.
	if got := NextPace(quiet[:PaceFuse-1]); got != PaceEven {
		t.Errorf("the fuse went off %d scenes early: %q", 1, got)
	}
	// A fresh campaign has closed nothing, and a scene that has not happened is not a quiet
	// one — the first scenes of a campaign must not open pressing.
	if got := NextPace(nil); got != PaceEven {
		t.Errorf("a campaign with no closed scenes opened %q", got)
	}
}

// The period the two rules produce together, walked once from a fresh campaign.
//
// Worth pinning because it is emergent rather than either rule on its own, and because the
// opening of it is not what you would guess: the first THREE scenes are even, not two, since a
// campaign with nothing closed behind it has no quiet scenes to its name yet. That is the right
// answer — a fresh campaign must not open its second scene pressing — and it fell out of the
// rules rather than being written into them.
//
// After that the period is four: pressing, calm, even, even. A quarter of scenes press, a
// quarter are calm, half are neither, which is the shape "some low moments" asks for.
func TestTheRhythmSettlesIntoAPeriod(t *testing.T) {
	var closed []string
	var got []string
	for range 8 {
		pace := NextPace(closed)
		got = append(got, pace)
		closed = append([]string{pace}, closed...)
		if len(closed) > PaceWindow {
			closed = closed[:PaceWindow]
		}
	}
	want := "even even even pressing calm even even pressing"
	if strings.Join(got, " ") != want {
		t.Errorf("the rhythm reads\n got %s\nwant %s", strings.Join(got, " "), want)
	}
}
