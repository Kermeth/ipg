package rules

import "sort"

// An item state is a tag whose owner is a THING rather than a person or a room: the sword is
// broken, the coat is filthy, the mail is bloodstained.
//
// It is the fourth catalog, disjoint from the other three, and this file is the whole of its
// public surface. See itemCatalog in catalog.go for why the lifetime rule differs from the
// place catalog's, and for why every entry is negative.
//
// The mechanical arm is exactly one bit wide. A state that SUPPRESSES stops the item granting
// anything — which is not a new path to the dice but the one Item.grants already takes at
// qty == 0, so a broken thing with an empty slug gives that and a broken thing without one
// gives nothing. A state that does not suppress is prose and inventory display and NEVER
// arithmetic: Modifier.Source has four values and item states are deliberately not a fifth.
//
// Which is to say the catalog carries the judgement, exactly as it carries polarity elsewhere.
// The pairs are what make that legible rather than arbitrary — `dirty` and `filthy` are one
// axis at two intensities, and so are `frayed` and `broken`. A coat can be dirty and still be
// a coat; a filthy one is not well dressed by anybody's reckoning.

// CanonicalItemState returns the known meaning of an item-state slug, if any.
func CanonicalItemState(slug string) (CanonicalTag, bool) {
	c, ok := itemCatalog[NormalizeSlug(slug)]
	return c, ok
}

// ItemStateLabel returns the localized label, falling back to English and then to the slug.
func ItemStateLabel(slug, lang string) string {
	slug = NormalizeSlug(slug)
	c, ok := itemCatalog[slug]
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

// ItemStateSlugs lists every known item state, sorted.
//
// Offered to the inventory panel as a picker, for the reason the action-kind field became one:
// a free-text slug that matches nothing is an invisible no-op. Kept out of CatalogSlugs so the
// referee is never offered one — a person is not `rusted`.
func ItemStateSlugs() []string {
	out := make([]string, 0, len(itemCatalog))
	for slug := range itemCatalog {
		out = append(out, slug)
	}
	sort.Strings(out)
	return out
}

// ItemStateSuppresses reports whether an item carrying this state stops granting.
//
// An unknown slug suppresses nothing. Nothing can write one today — NormalizeItemState refuses
// anything outside the catalog — but the honest answer for a slug with no agreed meaning is
// that it has no agreed consequence either, and silently cancelling a grant on the strength of
// a word nobody defined is the difficulty of every future roll set by a typo.
func ItemStateSuppresses(slug string) bool {
	c, ok := itemCatalog[NormalizeSlug(slug)]
	return ok && c.Suppresses
}

// AnySuppresses reports whether any of these states stops the item granting.
//
// Here rather than looped at the call site because there are two call sites — GrantedTags asks
// per owner and AllEffectiveTags composes the whole cast — and they are two implementations of
// one rule. The last time those drifted, a rail and a prompt disagreed about what somebody was
// wearing.
func AnySuppresses(states []Tag) bool {
	for _, s := range states {
		if ItemStateSuppresses(s.Slug) {
			return true
		}
	}
	return false
}

// NormalizeItemState corrects a proposed item state, reporting whether it is usable as one.
//
// Catalog-only, with no invented-slug escape hatch anywhere — which is stricter than every
// other normalizer here, including the authored place path that lets somebody coin "flooded"
// for their own cellar. Two reasons, and the second is the one that decides it.
//
// A coined state would have a coined `suppresses`, and there is nowhere to put one: the flag
// lives in the catalog, so an invented slug would arrive meaning nothing and sit in the
// inventory looking exactly like a state that does something. Half the vocabulary silently
// inert is worse than a smaller vocabulary.
//
// And unlike a condition a missed roll writes, this never expires. A place condition a referee
// coins lasts until the scene ends; a state on a thing lasts until somebody takes it off, so
// the whole cost of getting it wrong is paid for the rest of the campaign.
//
// Scope is ALWAYS forced to campaign, for the reason NormalizeTrait forces permanent: the
// caller must not be able to ask for a lifetime by accident, and every boundary in the game
// belongs to a scene or an exchange that a sword in a bag was no part of.
func NormalizeItemState(t Tag, lang string) (Tag, bool) {
	t.Slug = NormalizeSlug(t.Slug)
	if t.Slug == "" {
		return Tag{}, false
	}
	c, ok := itemCatalog[t.Slug]
	if !ok {
		return Tag{}, false
	}
	t.Scope = ScopeCampaign
	t.Polarity = c.Polarity
	t.Label = ItemStateLabel(t.Slug, lang)
	return t, true
}

// NormalizeItemOp corrects an operation a referee aimed at a THING, reporting whether it is
// usable. The item catalog overrules the model on what a state means, exactly as the condition
// catalog does for one aimed at a person and the place catalog for one aimed at a room.
func NormalizeItemOp(op TagOp, lang string) (TagOp, bool) {
	// A removal only has to name something. It cannot invent state, and refusing to let a roll
	// clean a coat because the slug is not in the catalog would leave it filthy forever — the
	// same argument NormalizePlaceOp makes about putting a fire out.
	if op.Op == OpRemove {
		op.Slug = NormalizeSlug(op.Slug)
		if op.Slug == "" {
			return TagOp{}, false
		}
		return op, true
	}
	tag, ok := NormalizeItemState(Tag{Slug: op.Slug, Label: op.Label, Polarity: op.Polarity}, lang)
	if !ok {
		return TagOp{}, false
	}
	op.Slug, op.Label, op.Polarity, op.Scope = tag.Slug, tag.Label, tag.Polarity, tag.Scope
	return op, true
}
