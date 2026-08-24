package rules

import "testing"

// Every item state is campaign-scoped, and this is the guarantee the fourth catalog exists to
// make. ExpireBoundary retires every scene-scoped tag in the CAMPAIGN when any scene ends, so
// a sword with a scene-scoped `broken` on it would mend itself the moment a conversation two
// miles away finished — and because NormalizeItemState reads the catalog for scope, the
// catalog is the only place the guarantee can live.
func TestEveryItemStateIsCampaignScoped(t *testing.T) {
	for _, slug := range ItemStateSlugs() {
		c, ok := CanonicalItemState(slug)
		if !ok {
			t.Fatalf("%s is listed and not canonical", slug)
		}
		if c.Scope != ScopeCampaign {
			t.Errorf("%s has scope %q; a state on a thing must outlive the scene", slug, c.Scope)
		}
	}
}

// What an item DOES is its grant; what has happened to it is a state. A positive state would
// be a second way to make a thing better, competing with the first and stacking with it.
func TestEveryItemStateIsNegative(t *testing.T) {
	for _, slug := range ItemStateSlugs() {
		c, _ := CanonicalItemState(slug)
		if c.Polarity != -1 {
			t.Errorf("%s has polarity %d; make it a grant instead", slug, c.Polarity)
		}
	}
}

// The four catalogs are disjoint, and each pair is a different bug.
//
// A condition on a thing would carry an until-healed lifetime no healing path reaches; a trait
// on a thing would be permanent; a place condition on a thing means a sword can be `crowded`.
// The reverse matters more: `broken` reachable from a skill check is a referee breaking gear it
// was never offered, and `rusted` on a person is not a sentence.
func TestTheFourCatalogsAreDisjoint(t *testing.T) {
	for _, slug := range ItemStateSlugs() {
		if _, ok := Canonical(slug); ok {
			t.Errorf("%s is both an item state and a condition", slug)
		}
		if _, ok := CanonicalTrait(slug); ok {
			t.Errorf("%s is both an item state and a trait", slug)
		}
		if _, ok := CanonicalPlaceCondition(slug); ok {
			t.Errorf("%s is both an item state and a place condition", slug)
		}
	}
}

// Suppresses is read by the item catalog alone. It shares catalogEntry with the other three
// because there is one loader, so the risk is somebody copying an entry between files and
// giving the flag a second meaning it has no code behind.
func TestOnlyItemStatesSuppress(t *testing.T) {
	for _, slug := range CatalogSlugs() {
		if c, _ := Canonical(slug); c.Suppresses {
			t.Errorf("condition %s sets suppresses, which nothing reads", slug)
		}
	}
	for _, slug := range TraitSlugs() {
		if c, _ := CanonicalTrait(slug); c.Suppresses {
			t.Errorf("trait %s sets suppresses, which nothing reads", slug)
		}
	}
	for _, slug := range PlaceConditionSlugs() {
		if c, _ := CanonicalPlaceCondition(slug); c.Suppresses {
			t.Errorf("place condition %s sets suppresses, which nothing reads", slug)
		}
	}
}

// Catalog-only with no invented-slug escape hatch, which is stricter than every other
// normalizer here — including the authored place path that lets somebody coin "flooded".
// A coined state would have a coined `suppresses`, and there is nowhere to put one.
func TestNormalizeItemStateRefusesAnythingItDoesNotKnow(t *testing.T) {
	for _, slug := range []string{"", "cromulent", "wounded", "cowardly", "on-fire"} {
		if got, ok := NormalizeItemState(Tag{Slug: slug, Polarity: -1}, "en"); ok {
			t.Errorf("NormalizeItemState(%q) = %+v, want refused", slug, got)
		}
	}
}

// The catalog overrules the caller on what a state means, exactly as it does everywhere else:
// polarity, label and scope all come from the JSON rather than from whoever built the Tag.
func TestNormalizeItemStateTakesItsMeaningFromTheCatalog(t *testing.T) {
	got, ok := NormalizeItemState(Tag{
		Slug: "Broken", Polarity: 1, Scope: ScopeExchange, Label: "hardly a scratch",
	}, "es")
	if !ok {
		t.Fatal("a known state was refused")
	}
	if got.Slug != "broken" {
		t.Errorf("slug = %q", got.Slug)
	}
	if got.Polarity != -1 {
		t.Errorf("polarity = %d; the caller's +1 survived", got.Polarity)
	}
	if got.Scope != ScopeCampaign {
		t.Errorf("scope = %q; the caller's exchange scope survived", got.Scope)
	}
	if got.Label != "roto" {
		t.Errorf("label = %q; the caller's label survived, or the language was ignored", got.Label)
	}
}

// An unknown slug suppresses nothing. Nothing can write one today, but the honest answer for a
// word with no agreed meaning is that it has no agreed consequence — silently cancelling a
// grant on the strength of a typo is the difficulty of every future roll set by nobody.
func TestAnUnknownStateSuppressesNothing(t *testing.T) {
	if ItemStateSuppresses("cromulent") {
		t.Error("an invented state cancelled a grant")
	}
	if AnySuppresses([]Tag{{Slug: "dirty"}, {Slug: "bloodstained"}}) {
		t.Error("wear that only shows cancelled a grant")
	}
	if !AnySuppresses([]Tag{{Slug: "dirty"}, {Slug: "broken"}}) {
		t.Error("a broken thing went on working")
	}
}
