package rules

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
)

//go:embed tags/*.json traits/*.json places/*.json items/*.json
var catalogFS embed.FS

// CanonicalTag is a known condition with its correct polarity, lifetime and localized names.
//
// This exists because a small model reliably gets the STRUCTURE of a consequence right and
// the SEMANTICS wrong: measured against KoboldCpp 1.119, it proposed "wounded" with
// polarity +1 and scope "exchange" — a wound as a benefit that vanishes next exchange.
// Rather than argue with the model in the prompt, Go overrides known slugs outright.
type CanonicalTag struct {
	Polarity int               `json:"polarity"`
	Scope    Scope             `json:"scope"`
	Labels   map[string]string `json:"-"` // language code -> label
	// Suppresses is read by the ITEM catalog alone: a state carrying it stops the thing it is
	// on from granting anything. It is inert in the other three — a person or a room has no
	// grant to suppress — and TestOnlyItemStatesSuppress pins that, so it cannot quietly
	// acquire a second meaning by somebody copying an entry between files.
	Suppresses bool `json:"suppresses,omitempty"`
	// Hinders and Helps are read by the PLACE catalog alone: the action kinds a room's
	// condition makes harder, and the ones it makes easier.
	//
	// They exist because a place condition used to be a flat ±1 on every roll made in the
	// room — PlaceRiders emitted Predicate{Always: true} — so a burning building made
	// conversation exactly as hard as running through it, and `defensible` helped you pick
	// a lock. A room that taxes everything equally is not a decision; a room that is bad
	// for fighting and good for slipping away is.
	//
	// Both empty keeps the old behaviour, so an entry with no opinion is exactly what it
	// always was. Inert in the other three catalogs — a person is not somewhere you do
	// things, and TestOnlyPlacesCarryActionKinds pins that, exactly as
	// TestOnlyItemStatesSuppress pins the field above: the risk is somebody copying an
	// entry between files and giving a flag a second meaning nothing implements.
	Hinders []string `json:"hinders,omitempty"`
	Helps   []string `json:"helps,omitempty"`
	// Adversary is read by the TRAIT catalog alone: a trait that belongs to a monster, a
	// warlord or a flood rather than to an ordinary person.
	//
	// It splits one catalog into two VOCABULARIES and changes no mechanics — polarity, scope
	// and NormalizeTrait are untouched, and a player may still put `venomous` on anybody by
	// hand. All it decides is which slugs a given PROMPT is offered: PersonTraitSlugs for the
	// reader, TraitSlugs (all of them) for the adversary agent.
	//
	// It exists because the two prompts were measured failing in opposite directions off one
	// shared list. The reader, handed the widened catalog, read "two fingers short on the left
	// hand" as `unwieldy` — a monster's slug meaning "cannot pivot once committed" — where
	// `lame` was right, 1 run in 3. The adversary, handed a list with no word for a force that
	// can only follow terrain, called a rising flood `bound-by-oath`, 2 runs in 4. One list
	// cannot be both narrow enough for a smith and wide enough for a flood.
	//
	// Inert in the other three catalogs, like Suppresses and the action kinds above, and
	// TestOnlyTraitsAreAdversarial pins that: the risk is somebody copying an entry between
	// files and giving the flag a second meaning nothing implements.
	Adversary bool `json:"adversary,omitempty"`
	// Intimate is read by the CONDITION and TRAIT catalogs: a slug that belongs to a scene
	// between people who want each other rather than to one where somebody is trying to get
	// through a door.
	//
	// It is the Adversary flag's shape exactly, one axis over, and it changes no mechanics for
	// the same reason — polarity, scope, Normalize and NormalizeTrait are untouched, so a
	// player may put `smitten` on anybody by hand in any campaign. All it decides is which
	// slugs a given PROMPT is offered, and the campaign's register is what decides that:
	// CatalogSlugsFor and PersonTraitSlugs return the intimate slice only at
	// RegisterIntimate.
	//
	// Two catalogs rather than one because both halves are needed and neither implies the
	// other: a condition is what a roll may WRITE onto somebody (flustered, smitten) and a
	// trait is what the reader may find already true of them (alluring, chaste). A place is
	// deliberately not one of them — a room being private is not adult content, it is
	// hinders/helps, which already exists — and an item state could only ever be prose.
	//
	// Inert in places/ and items/, like Suppresses and the action kinds above, and
	// TestOnlyTagsAndTraitsAreIntimate pins that: the risk is somebody copying an entry
	// between files and giving the flag a second meaning nothing implements.
	Intimate bool `json:"intimate,omitempty"`
}

type catalogEntry struct {
	Polarity   int      `json:"polarity"`
	Scope      Scope    `json:"scope"`
	Label      string   `json:"label"`
	Suppresses bool     `json:"suppresses,omitempty"`
	Hinders    []string `json:"hinders,omitempty"`
	Helps      []string `json:"helps,omitempty"`
	Adversary  bool     `json:"adversary,omitempty"`
	Intimate   bool     `json:"intimate,omitempty"`
}

var catalog = loadCatalog("tags")

// traitCatalog is a SEPARATE vocabulary, and the separation is load-bearing.
//
// Traits are permanent-scope tags, and permanence is exactly what must never be reachable
// from play. CatalogSlugs() feeds the skill check its vocabulary, and NormalizeOp lets the
// catalog overrule the scope of anything the model proposes — so a permanent entry in the
// condition catalog would let a MISSED ROLL write a tag that never expires. Putting traits in
// their own map keeps Canonical, Normalize, NormalizeOp and CatalogSlugs untouched, so no
// consequence can ever resolve to one.
var traitCatalog = loadCatalog("traits")

// placeCatalog is the third vocabulary, and separate for a different reason than traits are.
//
// Tag expiry is campaign-wide and scope-driven: ExpireBoundary retires every scene-scoped tag
// when ANY scene ends, and ExpireExchange clears every exchange-scoped one when ANY check
// resolves. Correct for the cast, who were in that scene; wrong for a room, which was not
// party to a conversation a mile away. Every entry here is ScopeCampaign, which ExpiresAt
// never clears — and because NormalizeOp overrides scope from the catalog, the catalog is the
// only place the guarantee can live. See place.go.
var placeCatalog = loadCatalog("places")

// itemCatalog is the fourth vocabulary: what has HAPPENED to a thing, as opposed to what the
// thing does for whoever is carrying it.
//
// Separate for the place catalog's reason and one of its own. Expiry first: ExpireBoundary
// retires every scene-scoped tag in the campaign when any scene ends, and a sword that
// un-broke because a conversation two miles away finished is the `crowded` tavern bug with a
// worse blast radius. So every entry here is ScopeCampaign, which ExpiresAt never clears.
//
// Note this is STRICTER than places, which give a referee-written condition ScopeScene so the
// scene that tipped the brazier is the scene that puts the fire out. That reasoning does not
// carry to a thing: a room recovers on its own — the fire burns out, the crowd disperses,
// somebody who lives there relights the lamp — and a snapped strap does not. Repair is an
// action, not a boundary.
//
// And the entries are all NEGATIVE, which is the line between this catalog and a grant. What
// an item DOES is its grants_slug; what has happened to it is here. A positive item state
// would be a second way to make a thing better, competing with the first and stacking with it.
var itemCatalog = loadCatalog("items")

// checkActionKinds refuses a malformed hinders/helps pair at load.
//
// loadMoves' seven panic sites are the precedent and the argument is theirs: the catalog is
// embedded in the binary, so a typo here is a build mistake rather than a runtime surprise, and
// the failure it prevents is invisible — a kind nothing recognises makes a rider that never
// fires, which reads exactly like a room that has no opinion.
//
// Three rules. Only the PLACE catalog may carry them at all, because only a room is somewhere
// an action happens. Every named kind must be a real one. And a kind may not appear in both
// lists, which would be an entry saying a room is simultaneously better and worse for the same
// thing — legal arithmetic that cancels to zero, and certainly not what anybody meant.
func checkActionKinds(dir, slug string, e catalogEntry) {
	if len(e.Hinders) == 0 && len(e.Helps) == 0 {
		return
	}
	if dir != "places" {
		panic(fmt.Sprintf("catalog: %s/%s names action kinds, which only a place may do", dir, slug))
	}
	seen := map[string]bool{}
	for _, list := range [][]string{e.Hinders, e.Helps} {
		for _, kind := range list {
			if NormalizeKind(kind) != kind || kind == KindOther {
				panic(fmt.Sprintf("catalog: %s names action kind %q, which is not one", slug, kind))
			}
			if seen[kind] {
				panic(fmt.Sprintf("catalog: %s both hinders and helps %q", slug, kind))
			}
			seen[kind] = true
		}
	}
}

// loadCatalog reads <dir>/en.json for the mechanics and every other <dir>/*.json for labels.
// English is the source of truth: other languages supply translations only, so a condition
// cannot mean different things in different languages.
func loadCatalog(dir string) map[string]CanonicalTag {
	base := map[string]catalogEntry{}
	mustUnmarshal(dir+"/en.json", &base)

	out := make(map[string]CanonicalTag, len(base))
	for slug, e := range base {
		if e.Polarity != 1 && e.Polarity != -1 {
			panic(fmt.Sprintf("catalog: %s has polarity %d", slug, e.Polarity))
		}
		if !e.Scope.Valid() {
			panic(fmt.Sprintf("catalog: %s has scope %q", slug, e.Scope))
		}
		// The action kinds are checked here rather than where they are read, for the reason
		// loadMoves checks its own catalog at init: the file is embedded in the binary, so a
		// bad entry is a build mistake — and a silently dropped kind would be a room that
		// reads as though it mattered and quietly does not.
		checkActionKinds(dir, slug, e)
		// The same guard checkActionKinds applies one field over, and for its reason: the
		// catalog is embedded in the binary, so a flag on the wrong file is a build mistake
		// rather than a runtime surprise — and a silently ignored one would be a slug that
		// looks filed and is not.
		if e.Adversary && dir != "traits" {
			panic(fmt.Sprintf("catalog: %s/%s is marked adversary, which only a trait may be", dir, slug))
		}
		if e.Intimate && dir != "tags" && dir != "traits" {
			panic(fmt.Sprintf("catalog: %s/%s is marked intimate, which only a condition or a trait may be", dir, slug))
		}
		out[slug] = CanonicalTag{
			Polarity:   e.Polarity,
			Scope:      e.Scope,
			Suppresses: e.Suppresses,
			Hinders:    e.Hinders,
			Helps:      e.Helps,
			Adversary:  e.Adversary,
			Intimate:   e.Intimate,
			Labels:     map[string]string{"en": e.Label},
		}
	}

	entries, err := catalogFS.ReadDir(dir)
	if err != nil {
		panic("catalog: " + err.Error())
	}
	for _, f := range entries {
		lang := f.Name()[:len(f.Name())-len(".json")]
		if lang == "en" {
			continue
		}
		translated := map[string]catalogEntry{}
		mustUnmarshal(dir+"/"+f.Name(), &translated)
		for slug, e := range translated {
			if c, ok := out[slug]; ok && e.Label != "" {
				c.Labels[lang] = e.Label
			}
		}
	}
	return out
}

func mustUnmarshal(path string, v any) {
	raw, err := catalogFS.ReadFile(path)
	if err != nil {
		panic("catalog: " + err.Error())
	}
	if err := json.Unmarshal(raw, v); err != nil {
		panic("catalog: " + path + ": " + err.Error())
	}
}

// Canonical returns the known meaning of a slug, if any.
func Canonical(slug string) (CanonicalTag, bool) {
	c, ok := catalog[NormalizeSlug(slug)]
	return c, ok
}

// CanonicalLabel returns the localized label for a known slug, falling back to English and
// then to the slug itself. A slug on screen beats a blank chip.
func CanonicalLabel(slug, lang string) string {
	slug = NormalizeSlug(slug)
	c, ok := catalog[slug]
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

// CatalogSlugs lists EVERY known condition slug, sorted, intimate ones included.
//
// It means what it has always meant, and that is deliberate: the invariant tests walk this
// list to assert that no condition is permanent, that none suppresses, and that the trait and
// place catalogs stay disjoint from it. Narrowing it would leave those guards silently blind
// to whatever the newest flag holds back — the "fixture too thin" failure this repo has now
// documented three times. A HUMAN picking by hand gets this list too, for the reason
// TraitVocabulary offers every trait.
//
// What a MODEL is offered is CatalogSlugsFor. Every caller has to choose, because there is no
// third answer and a default would be one of the two chosen by accident.
func CatalogSlugs() []string { return slugsWhere(catalog, nil) }

// CatalogSlugsFor is CatalogSlugs narrowed to what a campaign in this register should be
// OFFERED: every condition except the intimate ones, plus those too at RegisterIntimate.
//
// It narrows a PROMPT and nothing else — Normalize and NormalizeOp never read the flag, so a
// referee that emits `flustered` in a standard campaign still resolves it through the catalog
// with the catalog's polarity and scope. The split decides what a model is offered, never what
// the engine accepts, which is PersonTraitSlugs' contract one catalog over.
func CatalogSlugsFor(register string) []string {
	if IsIntimate(register) {
		return CatalogSlugs()
	}
	return slugsWhere(catalog, func(c CanonicalTag) bool { return !c.Intimate })
}

// slugsWhere lists the slugs of one catalog, sorted, keeping those the predicate accepts. A
// nil predicate keeps everything.
//
// One loop for what four listers were writing out by hand — traitSlugs was already this
// function for one catalog, and the intimate flag would have made it a third copy.
func slugsWhere(m map[string]CanonicalTag, keep func(CanonicalTag) bool) []string {
	out := make([]string, 0, len(m))
	for slug, c := range m {
		if keep == nil || keep(c) {
			out = append(out, slug)
		}
	}
	sort.Strings(out)
	return out
}

// Normalize corrects an agent-proposed tag against the catalog.
//
// For a known slug the catalog's polarity, scope and localized label win outright: the model
// does not get a vote on what being wounded means. An unknown slug is kept as proposed, since
// inventing a new condition is legitimate — it just has to be well formed.
func Normalize(t Tag, lang string) Tag {
	t.Slug = NormalizeSlug(t.Slug)
	if c, ok := catalog[t.Slug]; ok {
		t.Polarity = c.Polarity
		t.Scope = c.Scope
		t.Label = CanonicalLabel(t.Slug, lang)
		return t
	}
	if t.Label == "" {
		t.Label = t.Slug
	}
	return t
}

// NormalizeOp corrects an agent-proposed operation the same way.
//
// Agents no longer send a scope: the catalog knows it for every condition worth naming, and
// leaving it out of the grammar removes a field from every generated consequence. An invented
// slug falls back to DefaultScope.
func NormalizeOp(op TagOp, lang string) TagOp {
	op.Slug = NormalizeSlug(op.Slug)
	if c, ok := catalog[op.Slug]; ok {
		op.Polarity = c.Polarity
		op.Scope = c.Scope
		op.Label = CanonicalLabel(op.Slug, lang)
		return op
	}
	if op.Label == "" {
		op.Label = op.Slug
	}
	if !op.Scope.Valid() {
		op.Scope = DefaultScope
	}
	return op
}

// DefaultScope is the lifetime given to a condition the catalog does not know.
//
// Scene rather than exchange or until-healed: an invented condition that vanished instantly
// would never matter, and one that persisted forever would accumulate unremovable state from
// a slug nobody chose deliberately.
const DefaultScope = ScopeScene
