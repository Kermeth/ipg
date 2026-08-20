package rules

import "math/rand/v2"

// Band is the outcome tier of a roll.
type Band int

const (
	// Miss is 6 or under: the attempt fails and the Narrator makes a move.
	Miss Band = iota
	// Partial is 7 to 9: it works, but something is given up.
	Partial
	// Full is 10 or over: a clean success.
	Full
)

// String renders the band for prompts and the roll readout.
func (b Band) String() string {
	switch b {
	case Miss:
		return "MISS"
	case Partial:
		return "PARTIAL"
	case Full:
		return "FULL"
	default:
		return "UNKNOWN"
	}
}

// Thresholds. 2d6 gives a bell curve, so the net modifier moves the odds far more than a
// flat d20 would — which is why a single ±1 tag is worth having.
const (
	partialFrom = 7
	fullFrom    = 10
)

// Outcome is the result of one roll, carrying enough detail to render the arithmetic.
// The player must be able to see why a roll resolved as it did, or the tag system is
// invisible and stops being interesting.
type Outcome struct {
	Dice  [2]int `json:"dice"`
	Net   int    `json:"net"`
	Total int    `json:"total"`
	Band  Band   `json:"band"`
}

// NewRNG builds the generator for one roll from the campaign seed and turn index.
//
// Deriving per turn rather than carrying a running generator means no RNG state has to be
// persisted, and a campaign replays identically from (seed, turn) alone — which makes a bug
// report reproducible.
func NewRNG(seed uint64, turn int) *rand.Rand {
	return rand.New(rand.NewPCG(seed, uint64(turn)))
}

// Roll throws 2d6, adds net, and bands the result.
func Roll(rng *rand.Rand, net int) Outcome {
	d1 := rng.IntN(6) + 1
	d2 := rng.IntN(6) + 1
	total := d1 + d2 + net
	return Outcome{Dice: [2]int{d1, d2}, Net: net, Total: total, Band: BandFor(total)}
}

// BandFor maps a total to its outcome tier. Separate from Roll so the thresholds can be
// asserted directly rather than inferred from sampled dice.
func BandFor(total int) Band {
	switch {
	case total >= fullFrom:
		return Full
	case total >= partialFrom:
		return Partial
	default:
		return Miss
	}
}
