package rules

import "testing"

// One rung, at most, and dead below 2.
//
// Band3's shape for disposition and its argument verbatim: a few good scenes becoming a
// permanent +3 on every roll would be an answer rather than a modifier. Three rungs of
// closeness are three things the prose can say and one thing the dice can.
func TestClosenessIsWorthAtMostOneRung(t *testing.T) {
	for closeness, want := range map[int]int{-1: 0, 0: 0, 1: 0, 2: 1, 3: 1, 9: 1} {
		if got := BondModifier(closeness); got != want {
			t.Errorf("BondModifier(%d) = %d, want %d", closeness, got, want)
		}
	}
}

// The rider is KIND-SCOPED, and Always must be false.
//
// Predicate.Matches returns true on its first line when Always is set and never looks at
// ActionKind — the trap loremaster.go calls the single most dangerous thing in that file. Here
// it would be silent and total: a flat +1 on every roll in the game, with a kind list beside it
// saying otherwise.
func TestTheBondRiderIsKindScopedAndNeverAlways(t *testing.T) {
	riders := BondRiders(3)
	if len(riders) != 1 {
		t.Fatalf("closeness 3 built %d riders, want 1", len(riders))
	}
	r := riders[0]
	if r.Rider == nil {
		t.Fatal("the closeness rider has no rider on it")
	}
	if r.Rider.When.Always {
		t.Error("Always is set, so the rider applies to every roll in the game")
	}

	inPlay := map[string]bool{}
	for _, kind := range ActionKinds() {
		want := kind == KindSeduce || kind == KindPersuade
		if got := r.Rider.When.Matches(kind, inPlay); got != want {
			t.Errorf("matches %q = %v, want %v", kind, got, want)
		}
	}
}

// Below the threshold there is no rider at all, so the common roll is byte-for-byte what it was
// before closeness existed — no modifier, no fired rule, nothing on the roll box.
func TestNoRiderBelowTheThreshold(t *testing.T) {
	for _, closeness := range []int{0, 1} {
		if riders := BondRiders(closeness); len(riders) != 0 {
			t.Errorf("closeness %d built %d riders, want none", closeness, len(riders))
		}
	}
}

// The rider says where it came from. Without its own source it renders on the roll box as
// "world rule", which claims an author wrote it — SourceRoom's argument, one system over.
func TestTheBondRiderReportsItsOwnSource(t *testing.T) {
	res := Resolve(Request{
		Kind: KindSeduce, Seed: 7, Turn: 1,
		Actor:  Participant{ID: "pc"},
		Target: &Participant{ID: "npc"},
		Rules:  BondRiders(2),
	})
	var found bool
	for _, m := range res.Modifiers {
		if m.Source == SourceCloseness {
			found = true
			if m.Value != 1 {
				t.Errorf("closeness modifier is %d, want 1", m.Value)
			}
		}
		if m.Source == SourceRider {
			t.Error("closeness reached the roll box as an authored world rule")
		}
	}
	if !found {
		t.Errorf("no closeness modifier in %+v", res.Modifiers)
	}
}

// A ratchet: only a clean advance moves it, and a miss costs nothing.
//
// A fumbled advance is embarrassing rather than a step backwards, and `flustered` is the slug
// that carries the embarrassment. Persuade is deliberately absent even though it reads the
// rider — talking somebody round is not the same as getting closer to them.
func TestClosenessShift(t *testing.T) {
	for _, tc := range []struct {
		kind string
		band Band
		want int
	}{
		{KindSeduce, Full, 1},
		{KindSeduce, Partial, 0},
		{KindSeduce, Miss, 0},
		{KindPersuade, Full, 0},
		{KindMend, Full, 0},
		{KindAttack, Full, 0},
		{KindOther, Full, 0},
	} {
		if got := ClosenessShift(tc.kind, tc.band); got != tc.want {
			t.Errorf("ClosenessShift(%q, %v) = %d, want %d", tc.kind, tc.band, got, tc.want)
		}
	}
}

// Resolve reports the shift, and the TARGET GUARD is the engine's rather than the caller's.
//
// This is the whole point of Result.ClosenessShift existing beside Result.DispositionShift: the
// rule that says when either may move is one condition in one place. A caller re-stating it
// would be a second copy that could drift, and the drift would be silent — a relationship
// quietly failing to move looks exactly like a roll that did not earn it.
func TestResolveReportsClosenessUnderTheSameGuardAsDisposition(t *testing.T) {
	clean := func(target *Participant) Result {
		return Resolve(Request{
			Kind: KindSeduce, Seed: 3, Turn: 1,
			Actor:  Participant{ID: "pc"},
			Target: target,
			// +6 puts every roll in Full, so the band is never what is being measured here.
			Standing: 6,
		})
	}

	res := clean(&Participant{ID: "npc"})
	if res.Outcome.Band != Full {
		t.Fatalf("fixture did not land Full: %v", res.Outcome.Band)
	}
	if res.ClosenessShift != 1 {
		t.Errorf("a clean advance on somebody reported %d, want 1", res.ClosenessShift)
	}

	// No target: an action on nobody in particular has no one to have grown closer to.
	if got := clean(nil).ClosenessShift; got != 0 {
		t.Errorf("an advance on nobody reported %d, want 0", got)
	}
	// And not on yourself, which is the arm a caller-side guard is most likely to forget.
	if got := clean(&Participant{ID: "pc"}).ClosenessShift; got != 0 {
		t.Errorf("an advance on yourself reported %d, want 0", got)
	}

	// The two axes move together or not at all, which is what one shared guard buys.
	for _, tc := range []struct {
		name   string
		target *Participant
	}{{"nobody", nil}, {"yourself", &Participant{ID: "pc"}}} {
		if r := clean(tc.target); r.DispositionShift != 0 || r.ClosenessShift != 0 {
			t.Errorf("on %s: disposition %d, closeness %d, want both 0",
				tc.name, r.DispositionShift, r.ClosenessShift)
		}
	}
}

// A seduction target's tags INVERT, exactly like an attack's, and that is the whole reason
// this needed no change to Resolve.
//
// `mend` is the only exception, because a patient is not an obstacle. Somebody being seduced
// IS what the roll is against, so `chaste` (+1, good for its owner) is a penalty to the person
// making the advance and `touch-starved` (-1) is a help. What makes somebody hard to reach and
// how they can be reached are one list with two signs — the adversary catalog's argument.
func TestSeduceInvertsTheTargetsTags(t *testing.T) {
	roll := func(slug string) int {
		res := Resolve(Request{
			Kind: KindSeduce, Seed: 3, Turn: 1,
			Actor:       Participant{ID: "pc"},
			Target:      &Participant{ID: "npc", Tags: []Tag{{Slug: slug, Polarity: traitCatalog[slug].Polarity}}},
			TargetSlugs: []string{slug},
		})
		net := 0
		for _, m := range res.Modifiers {
			net += m.Value
		}
		return net
	}
	if got := roll("chaste"); got != -1 {
		t.Errorf("chaste on the target is %+d, want -1: resisting must cost the advance", got)
	}
	if got := roll("touch-starved"); got != 1 {
		t.Errorf("touch-starved on the target is %+d, want +1: a way in must help", got)
	}
}
