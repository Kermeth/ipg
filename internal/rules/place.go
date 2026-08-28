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
// burning for the rest of the campaign. The nineteen catalog entries are the whole of what a roll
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
// Prefixed rather than bare, so FiredRules tells the UI "place:pitch-dark" and a place
// condition can never collide with an authored rule's id, which is a `rul_…`.
// placeRiderPrefix is what marks a rider as the ROOM's rather than an author's. Resolve
// keys the modifier source off it, so a player reading their own roll can tell the two apart.
const placeRiderPrefix = "place:"

func PlaceRiderID(slug string) string { return placeRiderPrefix + NormalizeSlug(slug) }

// PlaceHelpRiderID is the id of the half of a condition that HELPS.
//
// A condition that hinders some kinds and helps others becomes two rules, and FiredRules is a
// list of ids, so the two need distinct ones or a roll that fired both would report the same id
// twice with no way to tell which half did what.
func PlaceHelpRiderID(slug string) string { return PlaceRiderID(slug) + ":helps" }

// PlaceRiders turns a place's conditions into world rules.
//
// Riders rather than tags on a participant, and this is the least obvious decision here.
// Injecting a room's conditions into Actor.Tags makes them OPTIONAL — the referee has to notice
// them and name them in its answer, and a small model asked to list its own modifiers will drop
// half of them. Injecting them into both sides cancels them out exactly, because a target's
// tags invert: pitch-dark(-1) on the actor is -1 and the same on the target is +1, summing to
// nothing. As a rider the modifier is applied by Go whether or not any agent mentions it.
//
// WHAT KIND OF ACTION IT IS now decides whether it fires, and for a long time it did not. Every
// rider built here carried Predicate{Always: true}, so a room was a flat ±1 on every roll made
// in it: a burning building made conversation exactly as hard as running through it, and
// `defensible` helped you pick a lock. A room that taxes everything equally cannot change what
// the player decides to try, which is the whole of what a room is for.
//
// So a condition naming action kinds becomes up to TWO rules — the kinds it hinders at its own
// polarity, and the kinds it helps at the opposite one. A condition naming neither keeps the
// always-true form, so an entry with no opinion behaves exactly as it always did.
//
// ALWAYS MUST BE FALSE ON A KIND-SCOPED RIDER, and that is not a style note. Predicate.Matches
// returns true on its first line when Always is set and never looks at ActionKind at all — the
// trap loremaster.go calls the single most dangerous thing in that file, measured as the
// model's commonest mistake by a distance. Here it would be worse than a model's mistake,
// because nothing would ever look at it again: every room would silently go back to being a
// flat tax with a kind list beside it saying otherwise.
func PlaceRiders(conditions []Tag) []WorldRule {
	out := make([]WorldRule, 0, len(conditions))
	for _, c := range conditions {
		if c.Slug == "" || (c.Polarity != 1 && c.Polarity != -1) {
			continue
		}
		// The catalog carries the judgement, exactly as it carries polarity. A condition the
		// catalog does not know is one an author coined for their own world — allowed, and with
		// no opinion about action kinds, so it keeps the flat form.
		known, _ := CanonicalPlaceCondition(c.Slug)
		if len(known.Hinders) == 0 && len(known.Helps) == 0 {
			out = append(out, WorldRule{
				ID: PlaceRiderID(c.Slug), Active: true,
				Rider: &Rider{
					When:  Predicate{Always: true},
					Apply: []Tag{{Slug: c.Slug, Label: c.Label, Polarity: c.Polarity}},
				},
			})
			continue
		}
		if len(known.Hinders) > 0 {
			out = append(out, WorldRule{
				ID: PlaceRiderID(c.Slug), Active: true,
				Rider: &Rider{
					When:  Predicate{ActionKind: known.Hinders},
					Apply: []Tag{{Slug: c.Slug, Label: c.Label, Polarity: c.Polarity}},
				},
			})
		}
		if len(known.Helps) > 0 {
			// The opposite sign, not a second stored polarity. What a room is good for is the
			// other face of what it is bad for — a crowd you cannot swing through is a crowd you
			// can vanish into — and a separate number would let the two drift apart with nothing
			// saying they were ever one thing.
			out = append(out, WorldRule{
				ID: PlaceHelpRiderID(c.Slug), Active: true,
				Rider: &Rider{
					When:  Predicate{ActionKind: known.Helps},
					Apply: []Tag{{Slug: c.Slug, Label: c.Label, Polarity: -c.Polarity}},
				},
			})
		}
	}
	return out
}
