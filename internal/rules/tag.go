// Package rules is the game engine: dice, tags, and canon riders.
//
// It is pure. No I/O, no database, no LLM, no clock, no global randomness. Everything here
// is a function of its arguments, which is what lets the whole rules layer be tested without
// a model running. Nothing else in the project may compute dice or tag arithmetic.
package rules

import (
	"strings"
	"unicode"
)

// Scope is how long a tag survives.
type Scope string

const (
	// ScopeExchange lasts until the end of the current exchange — off-balance, winded.
	ScopeExchange Scope = "exchange"
	// ScopeScene lasts until the scene ends — exposed, hidden.
	ScopeScene Scope = "scene"
	// ScopeUntilHealed persists until something removes it — wounded, cursed.
	ScopeUntilHealed Scope = "until-healed"
	// ScopeCampaign persists for the campaign — reputations, relationships.
	ScopeCampaign Scope = "campaign"
	// ScopePermanent never expires — character traits, training.
	ScopePermanent Scope = "permanent"
)

// ValidScopes lists every scope, for validation and UI.
func ValidScopes() []Scope {
	return []Scope{ScopeExchange, ScopeScene, ScopeUntilHealed, ScopeCampaign, ScopePermanent}
}

// Valid reports whether s is a known scope.
func (s Scope) Valid() bool {
	for _, v := range ValidScopes() {
		if s == v {
			return true
		}
	}
	return false
}

// Boundary is a point at which scoped tags expire.
type Boundary int

const (
	// BoundaryExchange ends one exchange within a scene.
	BoundaryExchange Boundary = iota
	// BoundaryScene ends a scene, which also ends the current exchange.
	BoundaryScene
)

// Tag is a ±1 modifier attached to an entity, and the unit of shared world state.
//
// Slug is language-neutral and is the ONLY field mechanics may compare on. Label is display
// text in the campaign's narrative language: an English and a Spanish campaign both produce
// slug "wounded", labelled "wounded" and "herido" respectively.
type Tag struct {
	Slug        string `json:"slug"`
	Label       string `json:"label"`
	Polarity    int    `json:"polarity"` // exactly +1 or -1
	Scope       Scope  `json:"scope"`
	OwnerID     string `json:"ownerId"`
	CreatedTurn int    `json:"createdTurn"`
}

// Valid reports whether the tag is well formed.
func (t Tag) Valid() bool {
	return t.Slug != "" && (t.Polarity == 1 || t.Polarity == -1) && t.Scope.Valid()
}

// ExpiresAt reports whether this tag is cleared by the given boundary.
//
// Expiry is engine-owned, never LLM-owned: a small local model cannot be relied on to tidy
// up transient state, and unbounded tags would grow every prompt until they crowded out
// memory. A scene boundary also ends the exchange inside it.
func (t Tag) ExpiresAt(b Boundary) bool {
	switch t.Scope {
	case ScopeExchange:
		return true // both boundaries end an exchange
	case ScopeScene:
		return b == BoundaryScene
	default:
		return false
	}
}

// Expire partitions tags into those surviving the boundary and those cleared by it.
// Order is preserved so a UI can show what was lost.
func Expire(tags []Tag, b Boundary) (kept, cleared []Tag) {
	for _, t := range tags {
		if t.ExpiresAt(b) {
			cleared = append(cleared, t)
		} else {
			kept = append(kept, t)
		}
	}
	return kept, cleared
}

// BySlug indexes tags by slug. Later entries win, which matches "the newest wins" when a
// caller has not yet de-duplicated.
func BySlug(tags []Tag) map[string]Tag {
	m := make(map[string]Tag, len(tags))
	for _, t := range tags {
		m[t.Slug] = t
	}
	return m
}

// diacritics folds the Latin letters a Spanish-language agent is most likely to emit.
// Slugs are meant to be ASCII and English; this catches accidental accents rather than
// attempting real transliteration.
var diacritics = map[rune]rune{
	'á': 'a', 'à': 'a', 'ä': 'a', 'â': 'a', 'ã': 'a',
	'é': 'e', 'è': 'e', 'ë': 'e', 'ê': 'e',
	'í': 'i', 'ì': 'i', 'ï': 'i', 'î': 'i',
	'ó': 'o', 'ò': 'o', 'ö': 'o', 'ô': 'o', 'õ': 'o',
	'ú': 'u', 'ù': 'u', 'ü': 'u', 'û': 'u',
	'ñ': 'n', 'ç': 'c',
}

// NormalizeSlug canonicalises a slug so that "Wounded", "wounded ", "WOUNDED" and
// "wounded!" cannot become four different tags.
//
// It lowercases, folds common accents, and reduces every run of other characters to a single
// hyphen. It deliberately does NOT translate: a Spanish word stays a Spanish word, because
// only the agent's vocabulary prompt and slug matching can address that.
func NormalizeSlug(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))

	lastHyphen := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if folded, ok := diacritics[r]; ok {
			r = folded
		}
		switch {
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
			lastHyphen = false
		default:
			if !lastHyphen && b.Len() > 0 {
				b.WriteByte('-')
				lastHyphen = true
			}
		}
	}
	return strings.TrimRight(b.String(), "-")
}
