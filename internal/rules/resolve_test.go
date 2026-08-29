package rules

import (
	"slices"
	"strings"
	"testing"
)

// A fight scene used across the resolve tests.
func fight() Request {
	return Request{
		Kind: "attack",
		Seed: 1234,
		Turn: 1,
		Actor: Participant{
			ID: "pc",
			Tags: []Tag{
				{Slug: "sword-training", Label: "sword training", Polarity: 1, Scope: ScopePermanent, OwnerID: "pc"},
				{Slug: "flanking", Label: "flanking", Polarity: 1, Scope: ScopeExchange, OwnerID: "pc"},
				{Slug: "exhausted", Label: "exhausted", Polarity: -1, Scope: ScopeScene, OwnerID: "pc"},
			},
		},
		Target: &Participant{
			ID: "bandit-1",
			Tags: []Tag{
				{Slug: "wounded", Label: "wounded", Polarity: -1, Scope: ScopeUntilHealed, OwnerID: "bandit-1"},
				{Slug: "armoured", Label: "armoured", Polarity: 1, Scope: ScopePermanent, OwnerID: "bandit-1"},
			},
		},
	}
}

func TestActorTagsCountAtFaceValue(t *testing.T) {
	req := fight()
	req.ActorSlugs = []string{"sword-training", "flanking", "exhausted"}

	res := Resolve(req)
	if res.Outcome.Net != 1 { // +1 +1 -1
		t.Fatalf("net %d, want 1 (%s)", res.Outcome.Net, Readout(res))
	}
	if len(res.Modifiers) != 3 {
		t.Fatalf("got %d modifiers", len(res.Modifiers))
	}
}

// The central semantic: a target's tags are read from the actor's point of view, so a
// wounded enemy is EASIER to hit and an armoured one is harder.
func TestTargetTagsInvert(t *testing.T) {
	req := fight()
	req.TargetSlugs = []string{"wounded"}
	if res := Resolve(req); res.Outcome.Net != 1 {
		t.Fatalf("wounded(-1) on the target should give the attacker +1, got net %d", res.Outcome.Net)
	}

	req = fight()
	req.TargetSlugs = []string{"armoured"}
	if res := Resolve(req); res.Outcome.Net != -1 {
		t.Fatalf("armoured(+1) on the target should give the attacker -1, got net %d", res.Outcome.Net)
	}
}

func TestBothSidesCombine(t *testing.T) {
	req := fight()
	req.ActorSlugs = []string{"sword-training", "flanking", "exhausted"} // +1
	req.TargetSlugs = []string{"wounded", "armoured"}                    // +1 -1 = 0

	res := Resolve(req)
	if res.Outcome.Net != 1 {
		t.Fatalf("net %d, want 1\n%s", res.Outcome.Net, Readout(res))
	}
}

// Wounding an enemy must make the next attack against it measurably more likely to land,
// or the tag loop that the whole design rests on does not actually close.
func TestWoundingAnEnemyImprovesTheNextAttack(t *testing.T) {
	const n = 20000
	success := func(targetSlugs []string) float64 {
		hits := 0
		for turn := 0; turn < n; turn++ {
			req := fight()
			req.Turn = turn
			req.ActorSlugs = []string{"sword-training"}
			req.TargetSlugs = targetSlugs
			if Resolve(req).Outcome.Band != Miss {
				hits++
			}
		}
		return float64(hits) / n
	}

	before, after := success(nil), success([]string{"wounded"})
	if after <= before {
		t.Fatalf("wounding did not help: %.3f -> %.3f", before, after)
	}
	if after-before < 0.08 {
		t.Errorf("wounding moved success only %.3f -> %.3f; the tag is not pulling its weight",
			before, after)
	}
}

// A hallucinated tag must be ignored and reported, never silently treated as present.
func TestUnknownSlugsAreIgnoredAndReported(t *testing.T) {
	req := fight()
	req.ActorSlugs = []string{"sword-training", "dragon-slaying", "flanking"}

	res := Resolve(req)
	if res.Outcome.Net != 2 {
		t.Fatalf("net %d, want 2 — the invented tag must not count", res.Outcome.Net)
	}
	if len(res.IgnoredSlugs) != 1 || res.IgnoredSlugs[0] != "dragon-slaying" {
		t.Fatalf("ignored = %v, want [dragon-slaying]", res.IgnoredSlugs)
	}
}

func TestAgentSlugsAreNormalisedBeforeMatching(t *testing.T) {
	req := fight()
	req.ActorSlugs = []string{"Sword Training", "  FLANKING  "}

	res := Resolve(req)
	if res.Outcome.Net != 2 {
		t.Fatalf("net %d, want 2; normalisation should have matched both", res.Outcome.Net)
	}
	if len(res.IgnoredSlugs) != 0 {
		t.Fatalf("nothing should have been ignored, got %v", res.IgnoredSlugs)
	}
}

func TestConsequencesSelectedByBand(t *testing.T) {
	req := fight()
	req.Consequences = Consequences{
		OnMiss: []TagOp{{Op: OpAdd, Owner: OwnerActor, Slug: "exposed", Label: "expuesto",
			Polarity: -1, Scope: ScopeScene}},
		OnPartial: []TagOp{{Op: OpAdd, Owner: OwnerTarget, Slug: "wounded", Label: "herido",
			Polarity: -1, Scope: ScopeUntilHealed}},
		OnFull: []TagOp{{Op: OpAdd, Owner: OwnerTarget, Slug: "disarmed", Label: "desarmado",
			Polarity: -1, Scope: ScopeScene}},
	}

	// Find a turn per band so every branch is exercised with real dice.
	seen := map[Band]bool{}
	for turn := 0; turn < 200 && len(seen) < 3; turn++ {
		r := req
		r.Turn = turn
		res := Resolve(r)
		if seen[res.Outcome.Band] {
			continue
		}
		seen[res.Outcome.Band] = true

		if len(res.Effects) != 1 {
			t.Fatalf("band %v produced %d effects", res.Outcome.Band, len(res.Effects))
		}
		e := res.Effects[0]
		want := map[Band]struct{ slug, owner string }{
			Miss:    {"exposed", "pc"},
			Partial: {"wounded", "bandit-1"},
			Full:    {"disarmed", "bandit-1"},
		}[res.Outcome.Band]

		if e.Slug != want.slug || e.OwnerID != want.owner {
			t.Errorf("band %v: got %s on %s, want %s on %s",
				res.Outcome.Band, e.Slug, e.OwnerID, want.slug, want.owner)
		}
		if e.Source != SourceAgent {
			t.Errorf("expected source %q, got %q", SourceAgent, e.Source)
		}
		// The localized label must survive onto the created tag.
		if e.Tag.Label == "" || e.Tag.Label == e.Tag.Slug {
			t.Errorf("label lost: %+v", e.Tag)
		}
	}
	if len(seen) != 3 {
		t.Fatalf("only reached bands %v", seen)
	}
}

func TestMalformedOpsAreRejectedNotApplied(t *testing.T) {
	req := fight()
	req.Consequences = Consequences{
		OnMiss:    []TagOp{{Op: "explode", Owner: OwnerActor, Slug: "x"}},
		OnPartial: []TagOp{{Op: OpAdd, Owner: OwnerActor, Slug: "y", Polarity: 5, Scope: ScopeScene}},
		OnFull:    []TagOp{{Op: OpAdd, Owner: OwnerActor, Slug: "z", Polarity: 1}}, // no scope
	}
	for turn := 0; turn < 60; turn++ {
		r := req
		r.Turn = turn
		res := Resolve(r)
		if len(res.Effects) != 0 {
			t.Fatalf("turn %d: malformed op was applied: %+v", turn, res.Effects)
		}
		if len(res.RejectedOps) != 1 {
			t.Fatalf("turn %d: expected 1 rejection, got %d", turn, len(res.RejectedOps))
		}
	}
}

// An op naming the target when there is no target has nothing to attach to.
func TestTargetOwnerWithoutTargetIsRejected(t *testing.T) {
	req := fight()
	req.Target = nil
	req.Consequences = Consequences{
		OnMiss:    []TagOp{{Op: OpAdd, Owner: OwnerTarget, Slug: "wounded", Polarity: -1, Scope: ScopeScene}},
		OnPartial: []TagOp{{Op: OpAdd, Owner: OwnerTarget, Slug: "wounded", Polarity: -1, Scope: ScopeScene}},
		OnFull:    []TagOp{{Op: OpAdd, Owner: OwnerTarget, Slug: "wounded", Polarity: -1, Scope: ScopeScene}},
	}
	res := Resolve(req)
	if len(res.Effects) != 0 {
		t.Fatalf("applied an effect to a non-existent target: %+v", res.Effects)
	}
	if len(res.RejectedOps) != 1 {
		t.Fatal("expected the op to be rejected")
	}
}

func TestResolveIsDeterministic(t *testing.T) {
	req := fight()
	req.ActorSlugs = []string{"sword-training", "exhausted"}
	req.TargetSlugs = []string{"wounded"}

	a, b := Resolve(req), Resolve(req)
	if a.Outcome != b.Outcome {
		t.Fatalf("same request gave %+v then %+v", a.Outcome, b.Outcome)
	}
}

func TestStandingContributes(t *testing.T) {
	req := fight()
	req.Standing = -2 // the actor has wronged the target's faction

	res := Resolve(req)
	if res.Outcome.Net != -2 {
		t.Fatalf("net %d, want -2", res.Outcome.Net)
	}
	if res.Modifiers[0].Source != SourceStanding {
		t.Fatalf("source %q", res.Modifiers[0].Source)
	}
}

func TestReadoutShowsTheArithmetic(t *testing.T) {
	req := fight()
	req.ActorSlugs = []string{"sword-training", "flanking", "exhausted"}

	got := Readout(Resolve(req))
	for _, want := range []string{"2d6=", "+sword-training", "+flanking", "-exhausted", "->"} {
		if !strings.Contains(got, want) {
			t.Errorf("readout %q is missing %q", got, want)
		}
	}
}

// Disposition reaches the dice, banded. The design always said standing feeds the roll
// "exactly as NPC disposition does"; both fields existed from the start and neither was ever
// set, so a stranger and someone who hates you were the same roll.
func TestDispositionContributesBanded(t *testing.T) {
	cases := []struct {
		disposition, want int
	}{
		{-3, -1}, {-2, -1}, {-1, 0}, {0, 0}, {1, 0}, {2, 1}, {3, 1},
	}
	for _, c := range cases {
		req := fight()
		req.Disposition = c.disposition

		res := Resolve(req)
		if res.Outcome.Net != c.want {
			t.Errorf("disposition %d gave net %d, want %d", c.disposition, res.Outcome.Net, c.want)
		}
		if c.want == 0 {
			if len(res.Modifiers) != 0 {
				t.Errorf("disposition %d rendered a modifier worth nothing: %+v", c.disposition, res.Modifiers)
			}
			continue
		}
		if res.Modifiers[0].Source != SourceDisposition {
			t.Errorf("disposition %d has source %q", c.disposition, res.Modifiers[0].Source)
		}
	}
}

// Banded rather than verbatim BECAUSE it moves in play: the chronicler proposes a delta at
// every scene end, so a few warm scenes would otherwise become a permanent +3 on every roll
// against that character — on 2d6, not a modifier but an answer. Standing is authored, so it
// keeps its size.
func TestDispositionCannotOutgrowATag(t *testing.T) {
	req := fight()
	req.Disposition = 3
	req.Standing = 3

	res := Resolve(req)
	for _, m := range res.Modifiers {
		if m.Source == SourceDisposition && m.Value != 1 {
			t.Errorf("disposition contributed %d", m.Value)
		}
		if m.Source == SourceStanding && m.Value != 3 {
			t.Errorf("authored standing was banded down to %d", m.Value)
		}
	}
}

// A mend is done FOR the target, so their conditions do not invert.
//
// The inversion rule reads a target's tags from the actor's point of view and assumes the two
// are opposed: a wounded bandit is easier to hit. A wounded patient is not easier to heal — the
// wound is the difficulty, not the opening. Measured on the first live NPC heal before this
// existed: `2d6=6 +wounded +badly-wounded = 8`, a healer given +2 for how badly hurt the person
// in front of her was. And because a mend is only ever attempted on somebody with something
// wrong with them, that was not an edge case; it was every heal.
func TestAMendDoesNotInvertTheTargetsTags(t *testing.T) {
	patient := Participant{ID: "chr_pc", Tags: []Tag{
		{Slug: "wounded", Label: "wounded", Polarity: -1},
	}}
	healer := Participant{ID: "chr_sera", Tags: []Tag{
		{Slug: "healer", Label: "healer", Polarity: 1},
	}}

	mend := Resolve(Request{
		Kind: KindMend, Seed: 1, Turn: 1,
		Actor: healer, Target: &patient,
		ActorSlugs: []string{"healer"}, TargetSlugs: []string{"wounded"},
	})
	// +1 healer, -1 wounded: the wound counts against the attempt to close it.
	if mend.Outcome.Net != 0 {
		t.Errorf("mend net = %+d, want 0 — the patient's wound should hinder, not help", mend.Outcome.Net)
	}

	// Everything else is unchanged, and this is the half worth guarding: the inversion rule is
	// the least obvious thing in the engine and it must not have quietly become conditional on
	// more than one kind.
	attack := Resolve(Request{
		Kind: KindAttack, Seed: 1, Turn: 1,
		Actor: healer, Target: &patient,
		ActorSlugs: []string{"healer"}, TargetSlugs: []string{"wounded"},
	})
	if attack.Outcome.Net != 2 {
		t.Errorf("attack net = %+d, want +2 — a wounded target is still easier to hit", attack.Outcome.Net)
	}
}

// An authored world rule can gate on the room, which for thirteen milestones it could not.
//
// A place's conditions reach the dice as synthesized riders, so their slugs never entered
// `inPlay` and `any_tag: ["pitch-dark"]` matched nothing — silently, while RuleEditor.svelte
// went on inviting authors to write exactly that.
func TestAWorldRuleCanGateOnTheRoom(t *testing.T) {
	dark := PlaceRiders([]Tag{{Slug: "pitch-dark", Label: "pitch dark", Polarity: -1}})

	authored := WorldRule{
		ID: "wr1", Active: true,
		Rider: &Rider{
			When:  Predicate{AnyTag: []string{"pitch-dark"}},
			Apply: []Tag{{Slug: "lost", Label: "lost", Polarity: -1}},
		},
	}

	req := Request{
		Kind: KindOther, Seed: 7, Turn: 1,
		Actor: Participant{ID: "c1"},
		Rules: append(append([]WorldRule{}, dark...), authored),
	}
	res := Resolve(req)
	if !slices.Contains(res.FiredRules, "wr1") {
		t.Fatalf("the rule did not fire in a dark room: %v", res.FiredRules)
	}

	// And it does NOT fire in a room that is not dark, which is the half that says the slug is
	// being read rather than the rule being unconditionally on.
	lit := PlaceRiders([]Tag{{Slug: "well-lit", Label: "well lit", Polarity: 1}})
	req.Rules = append(append([]WorldRule{}, lit...), authored)
	if res := Resolve(req); slices.Contains(res.FiredRules, "wr1") {
		t.Errorf("the rule fired in a lit room: %v", res.FiredRules)
	}
}

// The room counts whether or not its OWN rider fires, and this is the case that separates
// "a fact about the room" from "a modifier that happened to apply".
//
// `crowded` hinders some action kinds and helps others, so on a kind it has no opinion about
// neither half of it fires — and the room is still crowded. A rule gating on it must see that.
func TestTheRoomIsInPlayEvenWhenItsOwnRiderDoesNot(t *testing.T) {
	var opinionated string
	for _, slug := range PlaceConditionSlugs() {
		c, _ := CanonicalPlaceCondition(slug)
		if len(c.Hinders) > 0 || len(c.Helps) > 0 {
			opinionated = slug
			break
		}
	}
	if opinionated == "" {
		t.Skip("no place condition names action kinds, so there is nothing to test")
	}
	c, _ := CanonicalPlaceCondition(opinionated)

	// An action kind the condition has no opinion about, so neither of its riders can fire.
	var quiet string
	for _, kind := range ActionKinds() {
		if !slices.Contains(c.Hinders, kind) && !slices.Contains(c.Helps, kind) {
			quiet = kind
			break
		}
	}
	if quiet == "" {
		t.Skipf("%s names every action kind", opinionated)
	}

	riders := PlaceRiders([]Tag{{Slug: opinionated, Label: opinionated, Polarity: c.Polarity}})
	authored := WorldRule{
		ID: "wr1", Active: true,
		Rider: &Rider{
			When:  Predicate{AnyTag: []string{opinionated}},
			Apply: []Tag{{Slug: "noticed", Label: "noticed", Polarity: -1}},
		},
	}
	res := Resolve(Request{
		Kind: quiet, Seed: 7, Turn: 1,
		Actor: Participant{ID: "c1"},
		Rules: append(append([]WorldRule{}, riders...), authored),
	})
	for _, id := range res.FiredRules {
		if strings.HasPrefix(id, "place:") {
			t.Fatalf("%s fired on kind %q, so this test proves nothing", id, quiet)
		}
	}
	if !slices.Contains(res.FiredRules, "wr1") {
		t.Errorf("a rule gating on %q did not fire in a room that is %s: %v",
			opinionated, opinionated, res.FiredRules)
	}
}
