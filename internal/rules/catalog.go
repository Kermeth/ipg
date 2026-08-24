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
}

type catalogEntry struct {
	Polarity   int    `json:"polarity"`
	Scope      Scope  `json:"scope"`
	Label      string `json:"label"`
	Suppresses bool   `json:"suppresses,omitempty"`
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
		out[slug] = CanonicalTag{
			Polarity:   e.Polarity,
			Scope:      e.Scope,
			Suppresses: e.Suppresses,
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

// CatalogSlugs lists every known slug, sorted.
//
// Passed to agents as the vocabulary they should reuse. It is the first line of defence
// against a model coining "hurt" when "wounded" already exists; overriding known slugs is
// the second.
func CatalogSlugs() []string {
	out := make([]string, 0, len(catalog))
	for slug := range catalog {
		out = append(out, slug)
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
