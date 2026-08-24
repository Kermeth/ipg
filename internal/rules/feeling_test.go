package rules

import "testing"

func TestDispositionShiftSpeaksForThreeKinds(t *testing.T) {
	cases := []struct {
		kind string
		band Band
		want int
	}{
		// Persuade is the kind whose subject IS how somebody feels.
		{KindPersuade, Full, 1},
		{KindPersuade, Partial, 0},
		{KindPersuade, Miss, -1},

		// A favour, and only when it worked. Charging for a failed attempt would make
		// offering to help a risk nobody takes twice.
		{KindMend, Full, 1},
		{KindMend, Partial, 0},
		{KindMend, Miss, 0},

		// Swinging at somebody is what they remember, landed or not.
		{KindAttack, Full, -1},
		{KindAttack, Partial, -1},
		{KindAttack, Miss, -1},

		// Everything else is silent. A lockpick has no feelings about it.
		{KindSneak, Full, 0},
		{KindCast, Miss, 0},
		{KindCraft, Full, 0},
		{KindPerceive, Miss, 0},
		{KindEndure, Full, 0},
		{KindMove, Miss, 0},
		{KindOther, Full, 0},
	}
	for _, c := range cases {
		if got := DispositionShift(c.kind, c.band); got != c.want {
			t.Errorf("DispositionShift(%q, %v) = %d, want %d", c.kind, c.band, got, c.want)
		}
	}
}

// The kind arrives from a model, an authored rule and a test, and none of them should be able
// to silence a feeling with a capital letter — NormalizeKind is why.
func TestDispositionShiftForgivesTheSpelling(t *testing.T) {
	if got := DispositionShift("  Persuade ", Full); got != 1 {
		t.Errorf("DispositionShift on untidy kind = %d, want 1", got)
	}
	// An unrecognised kind normalises to KindOther, which moves nothing.
	if got := DispositionShift("cajole", Full); got != 0 {
		t.Errorf("DispositionShift on unknown kind = %d, want 0", got)
	}
}

// A shift needs somebody on the other side of the action. Resolve is where that is decided,
// because it is the only place that knows whether there was a target.
func TestResolveShiftsOnlyWithATarget(t *testing.T) {
	base := Request{
		Kind: KindPersuade, Seed: 7, Turn: 3,
		Actor:        Participant{ID: "pc"},
		Consequences: Consequences{},
	}

	// No target: forcing a door persuades nobody.
	if got := Resolve(base).DispositionShift; got != 0 {
		t.Errorf("targetless persuade shifted by %d, want 0", got)
	}

	// Somebody there: the shift follows the band the dice came up with.
	withTarget := base
	withTarget.Target = &Participant{ID: "npc"}
	res := Resolve(withTarget)
	if want := DispositionShift(KindPersuade, res.Outcome.Band); res.DispositionShift != want {
		t.Errorf("DispositionShift = %d, want %d for band %v",
			res.DispositionShift, want, res.Outcome.Band)
	}

	// Acting on yourself moves nothing: there is no second party to have an opinion.
	onSelf := base
	onSelf.Target = &Participant{ID: "pc"}
	if got := Resolve(onSelf).DispositionShift; got != 0 {
		t.Errorf("self-targeted persuade shifted by %d, want 0", got)
	}
}
