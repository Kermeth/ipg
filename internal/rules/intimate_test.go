package rules

import (
	"slices"
	"testing"
)

// The flag belongs to two catalogs and to no others.
//
// The same guard TestOnlyTraitsAreAdversarial, TestOnlyItemStatesSuppress and
// TestOnlyPlacesNameActionKinds make, and it exists for their reason: catalogEntry is shared by
// all four loaders, so every catalog decodes this field happily and only two read it. The risk
// is somebody copying an entry between files and giving the flag a second meaning nothing
// implements — the load guard panics, and this says so where a reader will find it.
//
// A place is deliberately not one of the two. A room being private is not adult content; it is
// hinders/helps, which already exists, and `secluded` carries no flag.
func TestOnlyTagsAndTraitsAreIntimate(t *testing.T) {
	for name, cat := range map[string]map[string]CanonicalTag{
		"places": placeCatalog,
		"items":  itemCatalog,
	} {
		for slug, c := range cat {
			if c.Intimate {
				t.Errorf("%s/%s is marked intimate, which only a condition or a trait may be", name, slug)
			}
		}
	}
	if len(IntimateTraitSlugs()) == 0 {
		t.Error("no trait is marked intimate, so the flag is not being parsed at all")
	}
	var conditions int
	for _, c := range catalog {
		if c.Intimate {
			conditions++
		}
	}
	if conditions == 0 {
		t.Error("no condition is marked intimate, so the flag is not being parsed at all")
	}
}

// The register narrows a PROMPT and nothing else, which is the whole contract of this flag and
// of the adversary one it copies.
//
// A standard campaign is offered none of these slugs; an intimate one is offered all of them;
// and in BOTH cases the engine still accepts every one of them, because Normalize and
// NormalizeTrait never read the flag. A player who wants `smitten` on somebody types it.
func TestTheRegisterNarrowsWhatIsOfferedAndNotWhatIsLegal(t *testing.T) {
	standard := CatalogSlugsFor(RegisterStandard)
	intimate := CatalogSlugsFor(RegisterIntimate)
	if len(intimate) <= len(standard) {
		t.Fatalf("intimate offers %d conditions and standard %d; the flag is doing nothing",
			len(intimate), len(standard))
	}
	if slices.Contains(standard, "smitten") {
		t.Error("a standard campaign's referee is offered `smitten`")
	}
	if !slices.Contains(intimate, "smitten") {
		t.Error("an intimate campaign's referee is not offered `smitten`")
	}

	// CatalogSlugs is the WIDE one and must stay that way: the invariant tests in trait_test.go,
	// item_test.go and place_test.go walk it to assert no condition is permanent, none
	// suppresses, and the trait and place catalogs stay disjoint from it. Aliasing it to the
	// standard slice would leave every one of those guards blind to whatever this flag holds
	// back, which is the "fixture too thin" failure this repo keeps making.
	if !slices.Equal(CatalogSlugs(), intimate) {
		t.Error("CatalogSlugs no longer lists every condition, so the load guards are partly blind")
	}
	if slices.Equal(CatalogSlugs(), standard) {
		t.Error("CatalogSlugs has narrowed to the standard vocabulary")
	}

	person := PersonTraitSlugs(RegisterStandard)
	if slices.Contains(person, "alluring") {
		t.Error("the reader is offered `alluring` in a standard campaign")
	}
	if !slices.Contains(PersonTraitSlugs(RegisterIntimate), "alluring") {
		t.Error("the reader is not offered `alluring` in an intimate campaign")
	}

	// The engine's own doors are open either way. This is the assertion that says the flag is
	// a vocabulary and not a rule.
	for _, slug := range []string{"smitten", "flustered"} {
		if _, known := Canonical(slug); !known {
			t.Errorf("%q is not resolvable through the condition catalog", slug)
		}
	}
	if _, ok := NormalizeTrait(Tag{Slug: "alluring"}, "en"); !ok {
		t.Error("`alluring` was refused by NormalizeTrait, so the flag has become a rule")
	}
}

// The intimate traits carry both signs, and that is the mechanic rather than a nicety.
//
// A target's tags invert, so what makes somebody hard to reach and how they can be reached are
// ONE list with two signs — the adversary catalog's finding, and the reason an all-positive
// list would leave every intimate scene with no way in.
func TestTheIntimateTraitsCarryBothSigns(t *testing.T) {
	var positive, negative int
	for _, slug := range IntimateTraitSlugs() {
		switch traitCatalog[slug].Polarity {
		case 1:
			positive++
		case -1:
			negative++
		}
	}
	if positive == 0 || negative == 0 {
		t.Errorf("%d positive and %d negative intimate traits; a scene needs both a wall and a way in",
			positive, negative)
	}
}

// The register vocabulary falls back the SAFE way.
//
// Anything unrecognised narrows rather than widens: a typo that silently turned the intimate
// vocabulary on for every campaign in the database is the failure this direction prevents.
func TestAnUnknownRegisterNarrows(t *testing.T) {
	for _, raw := range []string{"", "  ", "explicit", "nsfw", "INTIMATE "} {
		got := NormalizeRegister(raw)
		want := RegisterStandard
		if raw == "INTIMATE " {
			want = RegisterIntimate // case and space are forgiven, like NormalizeKind's
		}
		if got != want {
			t.Errorf("NormalizeRegister(%q) = %q, want %q", raw, got, want)
		}
	}
}
