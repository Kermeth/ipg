package rules

import "testing"

// The reason the third catalog exists. Tag expiry is campaign-wide and scope-driven:
// ExpireBoundary retires every scene-scoped tag when ANY scene ends, and ExpireExchange clears
// every exchange-scoped one when ANY check resolves. Right for the cast, who were in that
// scene; wrong for a room, which was not party to a conversation two miles away.
//
// Discipline at the call site cannot deliver this, because NormalizeOp overrides scope from
// the catalog. So the catalog has to, and every entry in it is campaign-scoped.
func TestEveryPlaceConditionOutlivesTheSceneAndTheExchange(t *testing.T) {
	for _, slug := range PlaceConditionSlugs() {
		c, ok := CanonicalPlaceCondition(slug)
		if !ok {
			t.Fatalf("%q is listed and not canonical", slug)
		}
		if c.Scope != ScopeCampaign {
			t.Errorf("%q has scope %q, want %q", slug, c.Scope, ScopeCampaign)
		}
		// The property that actually matters, stated as the property rather than as the
		// scope: nothing may retire this on somebody else's timetable.
		held := Tag{Slug: slug, Polarity: c.Polarity, Scope: c.Scope}
		for _, boundary := range []Boundary{BoundaryScene, BoundaryExchange} {
			if held.ExpiresAt(boundary) {
				t.Errorf("%q is retired at boundary %v", slug, boundary)
			}
		}
	}
}

// Whatever scope the caller asks for, the answer is campaign. A player picking "this scene"
// out of a dropdown is asking for a tavern that empties when someone finishes an argument in
// a cellar.
func TestAPlaceConditionIsAlwaysCampaignScoped(t *testing.T) {
	for _, scope := range ValidScopes() {
		got, ok := NormalizePlaceCondition(Tag{Slug: "flooded", Polarity: -1, Scope: scope}, "en")
		if !ok {
			t.Fatalf("scope %q was refused outright", scope)
		}
		if got.Scope != ScopeCampaign {
			t.Errorf("scope %q survived as %q", scope, got.Scope)
		}
	}
}

// The catalogs are disjoint, and this is the half that stops a building being wounded.
func TestAPlaceCannotHoldAConditionOrATraitMeantForAPerson(t *testing.T) {
	if _, ok := NormalizePlaceCondition(Tag{Slug: "wounded", Polarity: -1}, "en"); ok {
		t.Error("a tavern was allowed to be wounded — and until-healed, which nothing would heal")
	}
	if _, ok := NormalizePlaceCondition(Tag{Slug: "cowardly", Polarity: -1}, "en"); ok {
		t.Error("a room was allowed to be cowardly")
	}
	// And the traffic does not run the other way either: a room's condition must never be
	// something a missed roll can write onto a person.
	for _, slug := range PlaceConditionSlugs() {
		for _, known := range CatalogSlugs() {
			if slug == known {
				t.Errorf("%q is in both the place catalog and the referee's vocabulary", slug)
			}
		}
	}
}

// Coining one is legitimate — a flooded cellar is a real thing to want — it just has to be
// well formed, exactly as an invented trait does.
func TestAnInventedPlaceConditionIsKept(t *testing.T) {
	got, ok := NormalizePlaceCondition(Tag{Slug: "Knee Deep In Water", Polarity: -1}, "en")
	if !ok {
		t.Fatal("a well-formed invention was refused")
	}
	if got.Slug != "knee-deep-in-water" || got.Polarity != -1 || got.Scope != ScopeCampaign {
		t.Errorf("%+v", got)
	}
	if got.Label != "knee-deep-in-water" {
		t.Errorf("label %q should fall back to the slug", got.Label)
	}
	// A polarity that is neither +1 nor -1 is not a modifier, and the catalog cannot supply
	// one for a slug it has never seen.
	if _, ok := NormalizePlaceCondition(Tag{Slug: "flooded", Polarity: 0}, "en"); ok {
		t.Error("a polarity-zero invention was accepted")
	}
}

// The catalog overrules whoever proposed it, as it does everywhere else.
func TestTheCatalogSuppliesPolarityAndTheCampaignsLanguage(t *testing.T) {
	got, ok := NormalizePlaceCondition(Tag{Slug: "pitch-dark", Polarity: 1}, "es")
	if !ok {
		t.Fatal("a known place condition was refused")
	}
	if got.Polarity != -1 {
		t.Errorf("polarity %d — darkness is not a benefit whatever was proposed", got.Polarity)
	}
	if got.Label != "oscuridad total" {
		t.Errorf("label %q — the campaign's language must win", got.Label)
	}
}

// The least obvious decision in the milestone. A room's conditions reach the dice as riders,
// because as tags on a participant they are either optional or cancel.
func TestAPlaceConditionAppliesWithoutTheRefereeMentioningIt(t *testing.T) {
	dark, ok := NormalizePlaceCondition(Tag{Slug: "pitch-dark"}, "en")
	if !ok {
		t.Fatal("pitch-dark was refused")
	}
	riders := PlaceRiders([]Tag{dark})
	// Two now: the kinds the dark hinders, and the one it helps. See PlaceRiders.
	if len(riders) != 2 || riders[0].ID != "place:pitch-dark" ||
		riders[1].ID != "place:pitch-dark:helps" {
		t.Fatalf("riders = %+v", riders)
	}

	// The referee named no tags at all, which is the case this exists for. Perceiving in the
	// dark is what the dark is worst for.
	res := Resolve(Request{
		Kind: KindPerceive, Seed: 1, Turn: 1,
		Actor: Participant{ID: "chr_1"},
		Rules: riders,
	})
	if res.Outcome.Net != -1 {
		t.Errorf("net %d, want -1: the dark did not reach the roll", res.Outcome.Net)
	}
	if len(res.FiredRules) != 1 || res.FiredRules[0] != "place:pitch-dark" {
		t.Errorf("FiredRules = %+v — the UI cannot say where the modifier came from", res.FiredRules)
	}
	// And it is one modifier, once. Put on both participants it would cancel, because a
	// target's tags invert; put on the actor alone it would depend on the model naming it.
	if len(res.Modifiers) != 1 || res.Modifiers[0].Source != SourceRoom {
		t.Errorf("modifiers = %+v", res.Modifiers)
	}
}

// The point of the whole thing: the same room, two different attempts, two different answers.
//
// A place condition used to be a flat ±1 on every roll made in the room, so a burning building
// made conversation exactly as hard as running through it. A room that taxes everything equally
// cannot change what the player decides to try.
func TestARoomIsGoodForOneThingAndBadForAnother(t *testing.T) {
	crowd, ok := NormalizePlaceCondition(Tag{Slug: "crowded"}, "en")
	if !ok {
		t.Fatal("crowded was refused")
	}
	riders := PlaceRiders([]Tag{crowd})

	net := func(kind string) int {
		return Resolve(Request{
			Kind: kind, Seed: 1, Turn: 1,
			Actor: Participant{ID: "chr_1"},
			Rules: riders,
		}).Outcome.Net
	}

	if got := net(KindAttack); got != -1 {
		t.Errorf("swinging in a crowd: net %d, want -1", got)
	}
	if got := net(KindSneak); got != 1 {
		t.Errorf("vanishing into a crowd: net %d, want +1", got)
	}
	// And a kind it has no opinion about is untouched, which is what stops a room being a tax.
	if got := net(KindPersuade); got != 0 {
		t.Errorf("talking in a crowd: net %d, want 0", got)
	}
}

// The fire is the reported case, stated as a test: it stops the running and leaves the talking
// alone. Shouting at somebody across a burning room is not harder than shouting at them.
func TestAFireHindersRunningAndNotTalking(t *testing.T) {
	fire, ok := NormalizePlaceCondition(Tag{Slug: "on-fire"}, "en")
	if !ok {
		t.Fatal("on-fire was refused")
	}
	riders := PlaceRiders([]Tag{fire})

	running := Resolve(Request{
		Kind: KindMove, Seed: 1, Turn: 1,
		Actor: Participant{ID: "chr_1"}, Rules: riders,
	})
	if running.Outcome.Net != -1 {
		t.Errorf("running through a fire: net %d, want -1", running.Outcome.Net)
	}
	talking := Resolve(Request{
		Kind: KindPersuade, Seed: 1, Turn: 1,
		Actor: Participant{ID: "chr_1"}, Rules: riders,
	})
	if talking.Outcome.Net != 0 {
		t.Errorf("talking in a fire: net %d, want 0 — the fire is taxing the conversation",
			talking.Outcome.Net)
	}
}

// ALWAYS SHORT-CIRCUITS EVERYTHING. Predicate.Matches returns true on its first line when it is
// set and never reads ActionKind at all — the trap loremaster.go calls the single most dangerous
// thing in that file. Here it would be silent and total: every room would go straight back to
// being a flat tax, with a kind list beside it in the catalog saying otherwise.
func TestAKindScopedPlaceRiderIsNeverAlways(t *testing.T) {
	for _, slug := range PlaceConditionSlugs() {
		known, ok := CanonicalPlaceCondition(slug)
		if !ok || (len(known.Hinders) == 0 && len(known.Helps) == 0) {
			continue
		}
		tag, _ := NormalizePlaceCondition(Tag{Slug: slug}, "en")
		for _, r := range PlaceRiders([]Tag{tag}) {
			if r.Rider.When.Always {
				t.Errorf("%s is kind-scoped and still carries Always, so it fires on everything",
					r.ID)
			}
			if len(r.Rider.When.ActionKind) == 0 {
				t.Errorf("%s names no kinds and is not always-true, so it fires on nothing", r.ID)
			}
		}
	}
}

// A condition an author coined for their own world has no catalog entry and therefore no
// opinion about action kinds. It keeps the flat form, which is what it has always had.
func TestAnInventedPlaceConditionStaysFlat(t *testing.T) {
	coined, ok := NormalizePlaceCondition(Tag{Slug: "haunted", Polarity: -1}, "en")
	if !ok {
		t.Fatal("an author's own slug was refused")
	}
	riders := PlaceRiders([]Tag{coined})
	if len(riders) != 1 || !riders[0].Rider.When.Always {
		t.Fatalf("riders = %+v — a coined condition should still apply to everything", riders)
	}
}

// A malformed condition is skipped rather than turned into a rider with no effect, so
// FiredRules stays a list of things that actually did something.
func TestAMalformedPlaceConditionMakesNoRider(t *testing.T) {
	riders := PlaceRiders([]Tag{
		{Slug: "", Polarity: -1},
		{Slug: "flooded", Polarity: 0},
		{Slug: "well-lit", Polarity: 1},
	})
	for _, r := range riders {
		if r.ID == "place:" || r.ID == "place:flooded" {
			t.Errorf("a malformed condition became a rider: %+v", r)
		}
	}
	// Only the well-formed one survives, as its two halves.
	if len(riders) != 2 {
		t.Errorf("riders = %+v", riders)
	}
}
