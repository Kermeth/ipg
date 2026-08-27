package rules

import "testing"

// The catalog exists to overrule the model. Measured against a real 26B model, it proposed
// "wounded" as polarity +1, scope exchange — a wound as a benefit that expires immediately.
func TestNormalizeOverridesKnownSlugs(t *testing.T) {
	got := NormalizeOp(TagOp{
		Op: OpAdd, Owner: OwnerTarget, Slug: "wounded",
		Polarity: 1, Scope: ScopeExchange, Label: "Wounded",
	}, "es")

	if got.Polarity != -1 {
		t.Errorf("polarity %d — a wound must be a penalty whatever the model says", got.Polarity)
	}
	if got.Scope != ScopeUntilHealed {
		t.Errorf("scope %q — a wound must outlive the exchange", got.Scope)
	}
	if got.Label != "herido" {
		t.Errorf("label %q — the campaign's language must win over the model's English", got.Label)
	}
}

// Inventing a condition is legitimate; it just has to be well formed.
func TestNormalizeKeepsUnknownSlugs(t *testing.T) {
	got := NormalizeOp(TagOp{
		Op: OpAdd, Owner: OwnerActor, Slug: "Moon Touched",
		Polarity: 1, Scope: ScopeScene,
	}, "en")

	if got.Slug != "moon-touched" {
		t.Errorf("slug %q not normalised", got.Slug)
	}
	if got.Polarity != 1 || got.Scope != ScopeScene {
		t.Errorf("an unknown slug should keep what the model proposed: %+v", got)
	}
	if got.Label != "moon-touched" {
		t.Errorf("label %q should fall back to the slug", got.Label)
	}
}

func TestNormalizeTag(t *testing.T) {
	got := Normalize(Tag{Slug: "OFF BALANCE", Polarity: 1, Scope: ScopeCampaign}, "en")
	if got.Slug != "off-balance" || got.Polarity != -1 || got.Scope != ScopeExchange {
		t.Errorf("%+v", got)
	}
	if got.Label != "off balance" {
		t.Errorf("label %q", got.Label)
	}
}

func TestCanonicalLabelFallbacks(t *testing.T) {
	if got := CanonicalLabel("wounded", "en"); got != "wounded" {
		t.Errorf("en: %q", got)
	}
	if got := CanonicalLabel("wounded", "es"); got != "herido" {
		t.Errorf("es: %q", got)
	}
	// A language with no translation falls back to English rather than to nothing.
	if got := CanonicalLabel("wounded", "fr"); got != "wounded" {
		t.Errorf("fr: %q", got)
	}
	// An unknown slug renders as itself.
	if got := CanonicalLabel("moon-touched", "es"); got != "moon-touched" {
		t.Errorf("unknown: %q", got)
	}
}

// English defines the mechanics; other languages only translate. Otherwise a condition could
// mean different things depending on the campaign's language.
func TestEveryCatalogEntryIsWellFormedAndTranslated(t *testing.T) {
	slugs := CatalogSlugs()
	if len(slugs) < 20 {
		t.Fatalf("only %d catalog entries; the agent vocabulary is too thin to be useful", len(slugs))
	}

	for _, slug := range slugs {
		c, ok := Canonical(slug)
		if !ok {
			t.Fatalf("CatalogSlugs listed %q but Canonical does not know it", slug)
		}
		if c.Polarity != 1 && c.Polarity != -1 {
			t.Errorf("%s: polarity %d", slug, c.Polarity)
		}
		if !c.Scope.Valid() {
			t.Errorf("%s: scope %q", slug, c.Scope)
		}
		if slug != NormalizeSlug(slug) {
			t.Errorf("%s is not in normalised form", slug)
		}
		if c.Labels["en"] == "" {
			t.Errorf("%s has no English label", slug)
		}
		if c.Labels["es"] == "" {
			t.Errorf("%s has no Spanish label; the catalog must stay fully translated", slug)
		}
	}
}

// Sanity on the mechanics themselves: a wound must outlive its scene, and a momentary
// stumble must not.
func TestCatalogScopesAreSensible(t *testing.T) {
	for _, slug := range []string{"wounded", "bleeding", "poisoned", "cursed"} {
		c, _ := Canonical(slug)
		if c.Scope != ScopeUntilHealed {
			t.Errorf("%s has scope %q; lasting harm must persist", slug, c.Scope)
		}
		if c.Polarity != -1 {
			t.Errorf("%s should be a penalty", slug)
		}
	}
	for _, slug := range []string{"off-balance", "winded", "surprised"} {
		c, _ := Canonical(slug)
		if c.Scope != ScopeExchange {
			t.Errorf("%s has scope %q; a momentary state should clear fast", slug, c.Scope)
		}
	}
}

func TestCatalogSlugsIsSorted(t *testing.T) {
	slugs := CatalogSlugs()
	for i := 1; i < len(slugs); i++ {
		if slugs[i-1] > slugs[i] {
			t.Fatalf("not sorted at %d: %s > %s", i, slugs[i-1], slugs[i])
		}
	}
}

// Agents no longer send a scope, so an invented condition must still land somewhere sane.
func TestUnknownSlugGetsDefaultScope(t *testing.T) {
	got := NormalizeOp(TagOp{
		Op: OpAdd, Owner: OwnerActor, Slug: "moon-touched", Polarity: 1,
	}, "en")

	if got.Scope != DefaultScope {
		t.Errorf("scope %q, want the default %q", got.Scope, DefaultScope)
	}
	if !got.Valid() {
		t.Errorf("an op with no scope from the model must still be usable: %+v", got)
	}

	// A known slug still takes the catalog's lifetime, not the default.
	wounded := NormalizeOp(TagOp{Op: OpAdd, Owner: OwnerTarget, Slug: "wounded"}, "en")
	if wounded.Scope != ScopeUntilHealed {
		t.Errorf("known slug scope %q", wounded.Scope)
	}
	// An explicit scope on an unknown slug is respected.
	explicit := NormalizeOp(TagOp{
		Op: OpAdd, Owner: OwnerActor, Slug: "moon-touched", Polarity: 1, Scope: ScopeCampaign,
	}, "en")
	if explicit.Scope != ScopeCampaign {
		t.Errorf("explicit scope overridden: %q", explicit.Scope)
	}
}

// Only a PLACE may name action kinds, and TestOnlyItemStatesSuppress is the discipline: pin
// that a per-entry flag is set where it is meant to be and nowhere else.
//
// The four catalogs share one decode struct, so conditions, traits and item states all parse
// `hinders` and `helps` happily and nothing would ever read them. The risk is somebody copying
// an entry between files and giving a field a second meaning nothing implements — a `wounded`
// that claims to hinder running would look like it worked and do nothing at all.
//
// The loader panics on this too. Both exist because the panic is what stops it reaching a
// build, and this is what says why in a place somebody reads.
func TestOnlyPlacesNameActionKinds(t *testing.T) {
	for _, slug := range CatalogSlugs() {
		if c, _ := Canonical(slug); len(c.Hinders) > 0 || len(c.Helps) > 0 {
			t.Errorf("condition %s names action kinds, which nothing reads", slug)
		}
	}
	for _, slug := range TraitSlugs() {
		if c, _ := CanonicalTrait(slug); len(c.Hinders) > 0 || len(c.Helps) > 0 {
			t.Errorf("trait %s names action kinds, which nothing reads", slug)
		}
	}
	for _, slug := range ItemStateSlugs() {
		if c, _ := CanonicalItemState(slug); len(c.Hinders) > 0 || len(c.Helps) > 0 {
			t.Errorf("item state %s names action kinds, which nothing reads", slug)
		}
	}
}

// Every kind a place names has to be a real one, and no kind may appear in both lists.
//
// The loader panics on both, so this is the readable statement of the same rule — and it also
// covers the thing the panic cannot: that the vocabulary is worth having at all. A catalog
// where nothing names a kind would pass every panic and leave every room a flat tax.
func TestPlaceActionKindsAreRealAndNeverBothWays(t *testing.T) {
	opinionated := 0
	for _, slug := range PlaceConditionSlugs() {
		c, ok := CanonicalPlaceCondition(slug)
		if !ok {
			t.Fatalf("%s is listed and unknown", slug)
		}
		if len(c.Hinders) == 0 && len(c.Helps) == 0 {
			continue
		}
		opinionated++
		seen := map[string]bool{}
		for _, kind := range append(append([]string{}, c.Hinders...), c.Helps...) {
			if NormalizeKind(kind) != kind || kind == KindOther {
				t.Errorf("%s names %q, which is not an action kind", slug, kind)
			}
			if seen[kind] {
				t.Errorf("%s both hinders and helps %q, which cancels to nothing", slug, kind)
			}
			seen[kind] = true
		}
	}
	if opinionated == 0 {
		t.Error("no place condition names any action kind, so every room is still a flat tax")
	}
}

// No slug may appear in two catalogs, in any direction.
//
// TestTheFourCatalogsAreDisjoint next door checks the item catalog against the other three,
// which was the whole risk when it was written; this is the same rule stated over every pair,
// and it is what catches a PLACE colliding with a condition. That mattered while doubling the
// place vocabulary: the collision surface is tighter than it looks, because `exposed`,
// `high-ground` and `in-cover` are already conditions — which rules out the obvious opposites
// for several of the pairs a place catalog wants.
//
// The failure is silent rather than loud. NormalizePlaceCondition refuses any slug the
// condition or trait catalogs know, so a colliding place slug is rejected at the door with
// nothing on screen saying why: the picker offers it and adding it does nothing.
func TestNoSlugAppearsInTwoCatalogs(t *testing.T) {
	seen := map[string]string{}
	for name, slugs := range map[string][]string{
		"condition":  CatalogSlugs(),
		"trait":      TraitSlugs(),
		"place":      PlaceConditionSlugs(),
		"item state": ItemStateSlugs(),
	} {
		for _, slug := range slugs {
			if other, clash := seen[slug]; clash {
				t.Errorf("%q is both a %s and a %s", slug, other, name)
			}
			seen[slug] = name
		}
	}
}
