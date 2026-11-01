package rules

import (
	"sort"
	"testing"
)

// The same invariants catalog_test.go asserts for conditions. A trait with no Spanish label
// would render as a raw slug in a Spanish campaign.
func TestEveryTraitIsWellFormedAndTranslated(t *testing.T) {
	slugs := TraitSlugs()
	if len(slugs) < 20 {
		t.Fatalf("only %d traits; the vocabulary is the first defence against slug drift", len(slugs))
	}
	for _, slug := range slugs {
		c, ok := CanonicalTrait(slug)
		if !ok {
			t.Errorf("%s does not round-trip through CanonicalTrait", slug)
			continue
		}
		if c.Polarity != 1 && c.Polarity != -1 {
			t.Errorf("%s has polarity %d", slug, c.Polarity)
		}
		// Every trait is permanent by definition; anything else is a condition.
		if c.Scope != ScopePermanent {
			t.Errorf("%s has scope %q, want permanent", slug, c.Scope)
		}
		if slug != NormalizeSlug(slug) {
			t.Errorf("%s is not already normalised", slug)
		}
		if es := TraitLabel(slug, "es"); es == "" || es == slug {
			t.Errorf("%s has no Spanish label", slug)
		}
		if en := TraitLabel(slug, "en"); en == "" {
			t.Errorf("%s has no English label", slug)
		}
	}
	if !sort.StringsAreSorted(slugs) {
		t.Error("TraitSlugs is not sorted")
	}
}

// The whole point of the split. A permanent entry reachable from the skill check's vocabulary
// would let NormalizeOp write a tag that never expires as the consequence of a missed roll.
func TestTraitsAreNotOfferedToTheReferee(t *testing.T) {
	conditions := map[string]bool{}
	for _, slug := range CatalogSlugs() {
		conditions[slug] = true
	}
	for _, slug := range TraitSlugs() {
		if conditions[slug] {
			t.Errorf("%q is both a trait and a condition", slug)
		}
	}
	for _, slug := range CatalogSlugs() {
		c, _ := Canonical(slug)
		if c.Scope == ScopePermanent {
			t.Errorf("condition %q is permanent — a missed roll could write it forever", slug)
		}
	}
}

func TestNormalizeTraitForcesPermanentScope(t *testing.T) {
	// A known trait: the catalog wins on polarity and supplies the localized label.
	got, ok := NormalizeTrait(Tag{Slug: "Cowardly", Polarity: 1, Scope: ScopeExchange}, "es")
	if !ok {
		t.Fatal("a known trait was refused")
	}
	if got.Slug != "cowardly" {
		t.Errorf("slug = %q", got.Slug)
	}
	if got.Polarity != -1 {
		t.Errorf("polarity %d — cowardice is a penalty, whatever the model proposed", got.Polarity)
	}
	if got.Scope != ScopePermanent {
		t.Errorf("scope %q — a trait is permanent", got.Scope)
	}
	if got.Label != "cobarde" {
		t.Errorf("label = %q, want the Spanish one", got.Label)
	}

	// An invented trait keeps the proposed polarity but is still forced permanent.
	got, ok = NormalizeTrait(Tag{Slug: "forge-born", Polarity: 1, Scope: ScopeScene}, "en")
	if !ok {
		t.Fatal("an invented trait was refused; coining one is legitimate")
	}
	if got.Scope != ScopePermanent || got.Polarity != 1 {
		t.Errorf("invented trait = %+v", got)
	}
	if got.Label != "forge-born" {
		t.Errorf("label = %q, want the slug as a fallback", got.Label)
	}
}

func TestNormalizeTraitRejectsConditionsAndJunk(t *testing.T) {
	// A wound is what happened to someone an hour ago, not who they are. Accepting it here
	// would put a permanent wound on a character that nothing could ever heal.
	for _, slug := range []string{"wounded", "exhausted", "flanking", "hunted"} {
		if _, ok := NormalizeTrait(Tag{Slug: slug, Polarity: -1}, "en"); ok {
			t.Errorf("condition %q was accepted as a trait", slug)
		}
	}
	// A slug that normalises to nothing, and an invented trait with no usable polarity.
	if _, ok := NormalizeTrait(Tag{Slug: "...", Polarity: 1}, "en"); ok {
		t.Error("an empty slug was accepted")
	}
	if _, ok := NormalizeTrait(Tag{Slug: "brooding", Polarity: 0}, "en"); ok {
		t.Error("polarity 0 was accepted; a tag is exactly +1 or -1")
	}
	// But a known trait does not need a polarity at all, since the catalog supplies it.
	if _, ok := NormalizeTrait(Tag{Slug: "strong"}, "en"); !ok {
		t.Error("a known trait was refused for want of a polarity the catalog already knows")
	}
}

// The two vocabularies partition the catalog, and neither may be empty.
//
// PersonTraitSlugs is what the READER is offered and TraitSlugs is what the adversary agent is
// offered; an empty person set would mean a reader with nothing to propose, and an empty
// adversary set would mean the flag is not being parsed at all — which, since the flag only ever
// removes slugs from one prompt, is a failure with no visible symptom.
func TestTheTwoTraitVocabulariesPartitionTheCatalog(t *testing.T) {
	// PersonTraitSlugs takes a register now, and RegisterIntimate is what makes the two halves
	// still partition the catalog: at RegisterStandard the intimate traits are in neither list,
	// which is the point of that flag and not a hole in this one. The other side is covered by
	// TestTheRegisterNarrowsWhatIsOfferedAndNotWhatIsLegal, in intimate_test.go.
	all, person, adversary := TraitSlugs(), PersonTraitSlugs(RegisterIntimate), AdversaryTraitSlugs()
	if len(person) == 0 {
		t.Fatal("the reader would be offered no traits at all")
	}
	if len(adversary) == 0 {
		t.Fatal("no trait is marked adversary, so the flag is not being read")
	}
	if len(person)+len(adversary) != len(all) {
		t.Errorf("%d person + %d adversary != %d traits", len(person), len(adversary), len(all))
	}
	inPerson := map[string]bool{}
	for _, slug := range person {
		inPerson[slug] = true
	}
	for _, slug := range adversary {
		if inPerson[slug] {
			t.Errorf("%q is in both vocabularies", slug)
		}
		if c, ok := CanonicalTrait(slug); !ok || !c.Adversary {
			t.Errorf("%q is listed as an adversary trait and is not flagged as one", slug)
		}
	}
	// The narrow set has to stay a usable vocabulary in its own right. Twenty is the size it
	// was before monsters were added, and dropping below it means somebody flagged a human
	// trait by mistake.
	if len(person) < 20 {
		t.Errorf("only %d person traits; the reader's vocabulary has been eaten", len(person))
	}
	if !sort.StringsAreSorted(person) || !sort.StringsAreSorted(adversary) {
		t.Error("a trait vocabulary is not sorted")
	}
}

// Only a TRAIT may be marked adversary, which is TestOnlyItemStatesSuppress' discipline and its
// reason: the four catalogs share one decode struct, so a condition or a place would parse the
// flag happily and nothing would ever read it. The loader panics on this too; this is the
// readable statement of the same rule.
func TestOnlyTraitsAreAdversarial(t *testing.T) {
	for _, slug := range CatalogSlugs() {
		if c, _ := Canonical(slug); c.Adversary {
			t.Errorf("condition %s is marked adversary, which nothing reads", slug)
		}
	}
	for _, slug := range PlaceConditionSlugs() {
		if c, _ := CanonicalPlaceCondition(slug); c.Adversary {
			t.Errorf("place condition %s is marked adversary, which nothing reads", slug)
		}
	}
	for _, slug := range ItemStateSlugs() {
		if c, _ := CanonicalItemState(slug); c.Adversary {
			t.Errorf("item state %s is marked adversary, which nothing reads", slug)
		}
	}
}

// An adversary trait is still a TRAIT: the flag narrows a prompt and changes no mechanics.
//
// The load-bearing half of the split. If flagging a slug also made it unusable, a body written
// by the automatic path would carry tags the sheet could not re-add and NormalizeTrait would
// refuse on the way back in.
func TestAdversaryTraitsAreStillOrdinaryTraits(t *testing.T) {
	for _, slug := range AdversaryTraitSlugs() {
		tag, ok := NormalizeTrait(Tag{Slug: slug}, "en")
		if !ok {
			t.Errorf("%q is flagged adversary and is refused as a trait", slug)
			continue
		}
		if tag.Scope != ScopePermanent {
			t.Errorf("%q has scope %q", slug, tag.Scope)
		}
		if tag.Polarity != 1 && tag.Polarity != -1 {
			t.Errorf("%q has polarity %d", slug, tag.Polarity)
		}
	}
}
