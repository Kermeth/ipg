package rules

import "sort"

// A place condition is a tag whose owner is a room rather than a person: the tavern is
// crowded, the cellar is pitch dark, the bridge has treacherous footing.
//
// It is a third catalog, disjoint from the other two, and the separation is load-bearing for a
// different reason than the trait split's.
//
// Tag expiry is CAMPAIGN-WIDE and SCOPE-DRIVEN. ExpireBoundary retires every scene-scoped tag
// in the campaign when any scene ends, and ExpireExchange clears every exchange-scoped one
// when any check resolves. Both are correct for people — the cast is in the scene that just
// ended — and wrong for a room, which is not party to a conversation happening a mile away. A
// `crowded` tavern would empty because someone finished an argument in a cellar.
//
// Discipline at the call site cannot prevent it, because NormalizeOp overrides scope from the
// catalog. So the catalog is the fix: an AUTHORED place condition is ScopeCampaign, which
// ExpiresAt never clears, and a place stays as it is until something says otherwise. There is
// no sixth scope — five are baked into a CHECK constraint, ValidScopes, ExpiresAt and the sheet
// — and a "place" scope would mean teaching every one of them about a kind of owner they have
// no business knowing.
//
// A referee CAN now change the room, and the scope split is what makes that safe. See
// NormalizePlaceConditionInPlay: a condition a roll creates is ScopeScene, so the scene that
// created it is the scene that ends it, and a knocked-over brazier cannot leave a tavern
// burning for the rest of the campaign. The nine catalog entries are the whole of what a roll
// may do to a room — an invented slug is refused there, though an author may still coin one.
//
// CatalogSlugs() remains the referee's vocabulary for PEOPLE and still does not include these:
// the two lists reach the grammar separately, so `wounded` can never land on a building and
// `on-fire` can never land on a person.

// CanonicalPlaceCondition returns the known meaning of a place-condition slug, if any.
func CanonicalPlaceCondition(slug string) (CanonicalTag, bool) {
	c, ok := placeCatalog[NormalizeSlug(slug)]
	return c, ok
}

// PlaceConditionLabel returns the localized label, falling back to English and then the slug.
func PlaceConditionLabel(slug, lang string) string {
	slug = NormalizeSlug(slug)
	c, ok := placeCatalog[slug]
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

// PlaceConditionSlugs lists every known place condition, sorted.
//
// Offered to the authoring UI as a picker, for the reason the action-kind field became one:
// a free-text slug that matches nothing is an invisible no-op.
func PlaceConditionSlugs() []string {
	out := make([]string, 0, len(placeCatalog))
	for slug := range placeCatalog {
		out = append(out, slug)
	}
	sort.Strings(out)
	return out
}

// NormalizePlaceCondition corrects a proposed place condition, reporting whether it is usable.
//
// Two things it does that Normalize does not, mirroring NormalizeTrait one for one:
//
//   - Scope is ALWAYS forced to campaign. A place condition with any other lifetime is retired
//     by an event that had nothing to do with the place, and the caller must not be able to
//     ask for one by accident.
//   - A slug the CONDITION catalog knows is refused outright. "wounded" on a tavern is not a
//     thing, and accepting it would put an until-healed tag on a building that no healing
//     path will ever reach.
//
// A slug in neither catalog is accepted as invented, keeping the proposed polarity: coining
// "flooded" for one campaign's cellar is legitimate, it just has to be well formed.
func NormalizePlaceCondition(t Tag, lang string) (Tag, bool) {
	// Authored, so campaign-scoped and free to coin a slug: a person typing "flooded" into the
	// Places tab has decided something about their own world, deliberately, once.
	return normalizePlaceCondition(t, lang, ScopeCampaign, true)
}

// NormalizePlaceConditionInPlay corrects a place condition a REFEREE asked for mid-scene, when
// a lamp goes out or a brazier goes over.
//
// Two things differ from the authored path, and both are about authority rather than tidiness.
//
// SCOPE IS SCENE, not campaign. The whole argument for campaign scope above is that a room is
// not party to events elsewhere — but a condition a roll just created is party to exactly this
// scene, and it is the scene ending that should end it. The alternative is worse in a way that
// compounds: a model that sets a tavern `on-fire` campaign-scoped has set it on fire until
// somebody opens the Places tab, because ExpiresAt never clears campaign scope and no boundary
// in the game reaches it. One rung of authority is the most a single roll should buy.
//
// AN INVENTED SLUG IS REFUSED. The authored path accepts one because a person chose it; here
// the catalog's entries are the entire mechanical surface of a room. A coined slug with a
// coined polarity is a model deciding the difficulty of every roll made in that room for the
// rest of the scene, which is the authority a proposed item is denied when it arrives with no
// grant. The grammar cannot express this — its slug rule is one character class shared by
// every op, and splitting it by owner would mean two — so unlike the action kinds this is
// enforced in Go, with the prompt listing the vocabulary as a request.
func NormalizePlaceConditionInPlay(t Tag, lang string) (Tag, bool) {
	return normalizePlaceCondition(t, lang, ScopeScene, false)
}

func normalizePlaceCondition(t Tag, lang string, scope Scope, allowInvented bool) (Tag, bool) {
	t.Slug = NormalizeSlug(t.Slug)
	if t.Slug == "" {
		return Tag{}, false
	}
	if _, isCondition := catalog[t.Slug]; isCondition {
		return Tag{}, false
	}
	// And a trait is about a person too. "cowardly" is not something a room is.
	if _, isTrait := traitCatalog[t.Slug]; isTrait {
		return Tag{}, false
	}

	t.Scope = scope
	if c, ok := placeCatalog[t.Slug]; ok {
		t.Polarity = c.Polarity
		t.Label = PlaceConditionLabel(t.Slug, lang)
		return t, true
	}
	if !allowInvented {
		return Tag{}, false
	}
	if t.Polarity != 1 && t.Polarity != -1 {
		return Tag{}, false
	}
	if t.Label == "" {
		t.Label = t.Slug
	}
	return t, true
}

// NormalizePlaceOp corrects an operation a referee aimed at the ROOM, reporting whether it is
// usable. The place catalog overrules the model on what a condition means, exactly as the
// condition catalog does for one aimed at a person.
func NormalizePlaceOp(op TagOp, lang string) (TagOp, bool) {
	// A removal only has to name something. It cannot invent state, and refusing to let a roll
	// put a fire out because the slug is not in the catalog would leave the room burning.
	if op.Op == OpRemove {
		op.Slug = NormalizeSlug(op.Slug)
		if op.Slug == "" {
			return TagOp{}, false
		}
		return op, true
	}
	tag, ok := NormalizePlaceConditionInPlay(Tag{
		Slug: op.Slug, Label: op.Label, Polarity: op.Polarity,
	}, lang)
	if !ok {
		return TagOp{}, false
	}
	op.Slug, op.Label, op.Polarity, op.Scope = tag.Slug, tag.Label, tag.Polarity, tag.Scope
	return op, true
}

// PlaceRiderID is the world-rule id a place condition fires under.
//
// Prefixed rather than bare, so FiredRules tells the UI "place:pitch-dark" and the roll box
// can say where a modifier came from — and so a place condition can never collide with an
// authored rule's id, which is a `rul_…`.
func PlaceRiderID(slug string) string { return "place:" + NormalizeSlug(slug) }

// PlaceRiders turns a place's conditions into world rules that always fire.
//
// Riders rather than tags on a participant, and this is the least obvious decision in the
// milestone. Injecting a room's conditions into Actor.Tags makes them OPTIONAL — the referee
// has to notice them and name them in its answer, and a small model asked to list its own
// modifiers will drop half of them. Injecting them into both sides cancels them out exactly,
// because a target's tags invert: pitch-dark(-1) on the actor is -1 and the same on the
// target is +1, summing to nothing.
//
// As a rider with an always-true predicate, the modifier is applied by Go whether or not any
// agent mentions it, once, to the roll as a whole. Nothing in this package needed changing to
// support it, which is the argument that it is the right shape.
func PlaceRiders(conditions []Tag) []WorldRule {
	out := make([]WorldRule, 0, len(conditions))
	for _, c := range conditions {
		if c.Slug == "" || (c.Polarity != 1 && c.Polarity != -1) {
			continue
		}
		out = append(out, WorldRule{
			ID: PlaceRiderID(c.Slug), Active: true,
			Rider: &Rider{
				When:  Predicate{Always: true},
				Apply: []Tag{{Slug: c.Slug, Label: c.Label, Polarity: c.Polarity}},
			},
		})
	}
	return out
}
