// Package theme owns the colours the transcript is painted with.
//
// Pure, like rules and canon: it validates and lists palettes and touches neither the
// database nor the network. Everything here exists because the three colours end up written
// into CSS custom properties on the document, so a value that is not a colour is not merely
// wrong — it is markup the app hands to the browser.
package theme

import (
	"fmt"
	"strings"
	"unicode"
)

// A Palette colours the three kinds of run the transcript is made of.
//
// Three and no more, because three is what the format distinguishes: prose wrapped in
// asterisks, speech wrapped in quotes, and whatever falls outside both. Weight and slant are
// deliberately NOT here — they belong to the stylesheet, so a palette stays a set of colours
// and cannot be used to make the transcript unreadable.
type Palette struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Action is *narration and action*.
	Action string `json:"action"`
	// Speech is "dialogue".
	Speech string `json:"speech"`
	// Plain is everything outside either marker — which includes every turn recorded before
	// the format existed, so it must always be a comfortable reading colour.
	Plain string `json:"plain"`
	// BuiltIn palettes ship with the app and cannot be edited or deleted, only copied.
	BuiltIn bool `json:"builtIn"`
}

// DefaultID is the palette a fresh install reads with.
const DefaultID = "ink"

// BuiltIn returns the palettes that ship with the app, in display order.
//
// Tuned against the app's near-black background. Each keeps action dimmer than plain and
// speech brighter, so the three stay distinguishable by value as well as by hue — which is
// what makes them survive a colour-blind reader and a bad monitor alike.
func BuiltIn() []Palette {
	return []Palette{
		{ID: DefaultID, Name: "Ink", Action: "#9aa0c0", Speech: "#efe3c2", Plain: "#e8e9f2", BuiltIn: true},
		{ID: "ember", Name: "Ember", Action: "#b7907a", Speech: "#ffc27a", Plain: "#ece3da", BuiltIn: true},
		{ID: "verdant", Name: "Verdant", Action: "#93b39a", Speech: "#c6e6a4", Plain: "#e6ece6", BuiltIn: true},
		{ID: "amethyst", Name: "Amethyst", Action: "#a493cc", Speech: "#dcb9ff", Plain: "#ebe6f7", BuiltIn: true},
		{ID: "mono", Name: "Monochrome", Action: "#888c9e", Speech: "#f6f7fb", Plain: "#cbcdd9", BuiltIn: true},
	}
}

// Default is the palette used when nothing is configured or the configured one is gone.
func Default() Palette { return BuiltIn()[0] }

// MaxNameRunes caps a palette name so the picker stays readable.
const MaxNameRunes = 40

// Validate normalises a palette and reports the first thing wrong with it.
//
// Colours are restricted to hex literals on purpose. The value is interpolated into a CSS
// custom property, and `#rrggbb` is the one syntax that cannot also be a declaration, a
// url(), or an import — the input control produces exactly that form, so nothing legitimate
// is lost by refusing everything else.
func Validate(p Palette) (Palette, error) {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return Palette{}, fmt.Errorf("palette name is empty")
	}
	if len([]rune(p.Name)) > MaxNameRunes {
		p.Name = string([]rune(p.Name)[:MaxNameRunes])
	}

	for _, f := range []struct {
		what string
		val  *string
	}{{"action", &p.Action}, {"speech", &p.Speech}, {"plain", &p.Plain}} {
		norm, ok := NormalizeColor(*f.val)
		if !ok {
			return Palette{}, fmt.Errorf("%s colour %q is not a hex colour", f.what, *f.val)
		}
		*f.val = norm
	}
	return p, nil
}

// NormalizeColor accepts #rgb or #rrggbb and returns the lowercase six-digit form.
//
// Shorthand is expanded rather than kept so stored palettes have one representation, which
// makes two palettes that look identical compare identical.
func NormalizeColor(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if !strings.HasPrefix(s, "#") {
		return "", false
	}
	digits := s[1:]
	for _, r := range digits {
		if !isHex(r) {
			return "", false
		}
	}
	switch len(digits) {
	case 3:
		var b strings.Builder
		for _, r := range digits {
			b.WriteRune(r)
			b.WriteRune(r)
		}
		return "#" + b.String(), true
	case 6:
		return "#" + digits, true
	default:
		return "", false
	}
}

func isHex(r rune) bool {
	return unicode.IsDigit(r) || (r >= 'a' && r <= 'f')
}

// Slug turns a palette name into an id: lowercase, words joined by hyphens, nothing else.
//
// Returns "" for a name with no usable characters at all, which the caller must treat as a
// reason to generate an id rather than to store an empty one.
func Slug(name string) string {
	var b strings.Builder
	lastHyphen := true // leading hyphens are suppressed
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastHyphen = false
		case !lastHyphen:
			b.WriteRune('-')
			lastHyphen = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// IsBuiltIn reports whether an id belongs to a palette that ships with the app.
func IsBuiltIn(id string) bool {
	for _, p := range BuiltIn() {
		if p.ID == id {
			return true
		}
	}
	return false
}
