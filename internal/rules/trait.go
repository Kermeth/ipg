package rules

import "sort"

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
// Handed to the reader agent as the vocabulary to reuse, exactly as CatalogSlugs is handed to
// the skill check — and kept out of CatalogSlugs so the referee is never offered one.
func TraitSlugs() []string {
	out := make([]string, 0, len(traitCatalog))
	for slug := range traitCatalog {
		out = append(out, slug)
	}
	sort.Strings(out)
	return out
}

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
