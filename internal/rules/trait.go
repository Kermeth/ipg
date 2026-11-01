package rules

// A trait is a permanent tag: what a character IS, rather than what has happened to them.
//
// This file is the whole of the trait vocabulary's public surface, and it is deliberately
// disjoint from the condition catalog's. Nothing here is reachable from a skill check.

// CanonicalTrait returns the known meaning of a trait slug, if any.
func CanonicalTrait(slug string) (CanonicalTag, bool) {
	c, ok := traitCatalog[NormalizeSlug(slug)]
	return c, ok
}

// TraitLabel returns the localized label for a known trait, falling back to English and then
// to the slug itself.
func TraitLabel(slug, lang string) string {
	slug = NormalizeSlug(slug)
	c, ok := traitCatalog[slug]
	if !ok {
		return slug
	}
	if l, ok := c.Labels[lang]; ok && l != "" {
		return l
	}
	if l, ok := c.Labels["en"]; ok && l != "" {
		return l
	}
	return slug
}

// TraitSlugs lists every known trait, sorted.
//
// Handed to the ADVERSARY agent as the vocabulary to reuse, exactly as CatalogSlugs is handed to
// the skill check — and kept out of CatalogSlugs so the referee is never offered one.
//
// Every trait, monsters' included, because a warlord is an adversary who is also `strong` and
// `notorious`: the wide list is the one that has to contain both halves. The reader gets
// PersonTraitSlugs instead. This is also the set the disjointness tests walk, since a slug that
// collides with a condition is a collision whoever is offered it.
func TraitSlugs() []string {
	return traitSlugs(func(CanonicalTag) bool { return true })
}

// PersonTraitSlugs lists the traits an ordinary person can have: every trait NOT marked
// adversary, sorted.
//
// The reader's vocabulary, and the narrower of the two on purpose. Widening the catalog for
// monsters measurably degraded it: over three runs on the same smith's card, "two fingers short
// on the left hand" produced `lame` once and **`unwieldy`** once — a slug meaning "cannot pivot
// once committed", reached for because it was suddenly in the list. The reader only ever
// proposes and the `why` travels beside the slug, so nothing wrong reached a sheet; it was still
// a worse reading than the one before the catalog grew.
//
// It narrows a PROMPT and nothing else. NormalizeTrait is untouched, so a player who wants
// `venomous` on their own character still types it and it still resolves through the catalog
// with the catalog's polarity. The split decides what a model is offered, never what is legal.
// The register narrows it a second time, on the other axis. The intimate traits are held back
// at RegisterStandard for the reason the adversary ones are held back always: a reader offered
// `touch-starved` for a campaign that is about a siege will find somewhere to put it, and a
// trait is PERMANENT, so a wrong one is the difficulty of the rest of the campaign.
func PersonTraitSlugs(register string) []string {
	intimate := IsIntimate(register)
	return traitSlugs(func(c CanonicalTag) bool {
		return !c.Adversary && (intimate || !c.Intimate)
	})
}

// IntimateTraitSlugs lists the traits marked intimate, sorted. Reported by the tests rather
// than handed to any prompt, exactly like AdversaryTraitSlugs.
func IntimateTraitSlugs() []string {
	return traitSlugs(func(c CanonicalTag) bool { return c.Intimate })
}

// AdversaryTraitSlugs lists the traits marked as a monster's, sorted. Reported by the tests
// rather than handed to any prompt — the adversary agent gets the whole catalog.
func AdversaryTraitSlugs() []string {
	return traitSlugs(func(c CanonicalTag) bool { return c.Adversary })
}

func traitSlugs(keep func(CanonicalTag) bool) []string { return slugsWhere(traitCatalog, keep) }

// NormalizeTrait corrects a proposed trait, reporting whether it is usable as one.
//
// Two things it does that Normalize does not:
//
//   - Scope is ALWAYS forced to permanent. A trait with any other lifetime is not a trait, and
//     the caller must not be able to specify one by accident.
//   - A slug the CONDITION catalog knows is refused outright. "wounded" describes what happened
//     to someone an hour ago, not who they are, and accepting it here would put a permanent
//     wound on a character that nothing could ever heal.
//
// A slug in neither catalog is accepted as invented, keeping the proposed polarity — coining a
// trait is legitimate, it just has to be well formed.
func NormalizeTrait(t Tag, lang string) (Tag, bool) {
	t.Slug = NormalizeSlug(t.Slug)
	if t.Slug == "" {
		return Tag{}, false
	}
	if _, isCondition := catalog[t.Slug]; isCondition {
		return Tag{}, false
	}

	t.Scope = ScopePermanent
	if c, ok := traitCatalog[t.Slug]; ok {
		t.Polarity = c.Polarity
		t.Label = TraitLabel(t.Slug, lang)
		return t, true
	}
	if t.Polarity != 1 && t.Polarity != -1 {
		return Tag{}, false
	}
	if t.Label == "" {
		t.Label = t.Slug
	}
	return t, true
}
