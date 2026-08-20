package rules

import "testing"

// The spec, written out independently of the implementation: 6- miss, 7-9 partial, 10+ full.
func TestBandFor(t *testing.T) {
	cases := []struct {
		total int
		want  Band
	}{
		{-3, Miss}, // a heavily penalised roll cannot fall off the bottom into another band
		{2, Miss}, {5, Miss}, {6, Miss},
		{7, Partial}, {8, Partial}, {9, Partial},
		{10, Full}, {12, Full},
		{18, Full}, // heavily buffed
	}
	for _, c := range cases {
		if got := BandFor(c.total); got != c.want {
			t.Errorf("BandFor(%d) = %v, want %v", c.total, got, c.want)
		}
	}
}

// Roll must band its own total consistently with BandFor, across the full modifier range.
func TestRollBandsMatchItsTotal(t *testing.T) {
	for net := -6; net <= 6; net++ {
		for turn := 0; turn < 200; turn++ {
			out := Roll(NewRNG(11, turn), net)
			if want := BandFor(out.Total); out.Band != want {
				t.Fatalf("net %d turn %d: total %d banded %v, want %v",
					net, turn, out.Total, out.Band, want)
			}
		}
	}
}

// The engine's core promise: (seed, turn) determines the roll, so a campaign replays
// identically and no RNG state has to be persisted.
func TestRollIsDeterministicForSeedAndTurn(t *testing.T) {
	a := Roll(NewRNG(42, 7), 0)
	b := Roll(NewRNG(42, 7), 0)
	if a != b {
		t.Fatalf("same seed and turn gave %+v then %+v", a, b)
	}

	different := Roll(NewRNG(42, 8), 0)
	if a == different {
		t.Fatal("turn 7 and turn 8 produced identical rolls; turns are not varying the stream")
	}

	otherSeed := Roll(NewRNG(43, 7), 0)
	if a == otherSeed {
		t.Fatal("different seeds produced identical rolls")
	}
}

func TestDiceAreInRange(t *testing.T) {
	for turn := 0; turn < 500; turn++ {
		out := Roll(NewRNG(99, turn), 0)
		for i, d := range out.Dice {
			if d < 1 || d > 6 {
				t.Fatalf("turn %d die %d = %d, outside 1..6", turn, i, d)
			}
		}
		if want := out.Dice[0] + out.Dice[1]; out.Total != want {
			t.Fatalf("turn %d: total %d != dice sum %d with net 0", turn, out.Total, want)
		}
	}
}

func TestNetShiftsTheTotal(t *testing.T) {
	base := Roll(NewRNG(7, 3), 0)
	plus := Roll(NewRNG(7, 3), 2)
	if plus.Total != base.Total+2 {
		t.Fatalf("net +2 gave %d, want %d", plus.Total, base.Total+2)
	}
	if plus.Dice != base.Dice {
		t.Fatal("net changed the dice; it must only change the total")
	}
}

// 2d6 is a bell curve, which is why one ±1 tag is worth having. If this ever flattens,
// the tag economy is broken.
func TestDistributionIsBellShaped(t *testing.T) {
	counts := map[int]int{}
	const n = 60000
	for turn := 0; turn < n; turn++ {
		counts[Roll(NewRNG(2024, turn), 0).Total]++
	}
	if counts[7] <= counts[2] {
		t.Errorf("7 (%d) should be far more common than 2 (%d)", counts[7], counts[2])
	}
	if counts[7] <= counts[12] {
		t.Errorf("7 (%d) should be far more common than 12 (%d)", counts[7], counts[12])
	}
	// 7 is 6/36 of the space; allow generous slack for sampling noise.
	if got := float64(counts[7]) / n; got < 0.13 || got > 0.20 {
		t.Errorf("P(7) = %.3f, expected near 0.167", got)
	}
	for total := 2; total <= 12; total++ {
		if counts[total] == 0 {
			t.Errorf("total %d never occurred in %d rolls", total, n)
		}
	}
}

// A single +1 must move the odds enough to feel worth chasing.
func TestOneTagMeaningfullyShiftsSuccessOdds(t *testing.T) {
	const n = 20000
	rate := func(net int) float64 {
		hits := 0
		for turn := 0; turn < n; turn++ {
			if Roll(NewRNG(555, turn), net).Band != Miss {
				hits++
			}
		}
		return float64(hits) / n
	}
	at0, at1 := rate(0), rate(1)
	if at1-at0 < 0.08 {
		t.Errorf("a single +1 moved success from %.3f to %.3f; too small to matter", at0, at1)
	}
}
