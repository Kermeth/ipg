// Package prompt assembles what is sent to the model: a preset's blocks, the speaker's card,
// the cast, the history (and later memory and lore) as a list of chat messages under a token
// budget. It also picks who speaks next and cleans up replies. Pure: token counting is
// injected, and nothing here touches the network or the database.
package prompt

import (
	"regexp"
	"strings"
)

// Vars are macro values, keyed by lower-case name ("char", "user", ...).
type Vars map[string]string

var (
	macroPattern   = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)
	commentPattern = regexp.MustCompile(`\{\{\s*//[\s\S]*?\}\}`)
	trimPattern    = regexp.MustCompile(`\s*\{\{\s*trim\s*\}\}\s*`)
)

// Expand resolves macros case-insensitively: {{// comments}} vanish, {{trim}} eats the
// whitespace around it, {{newline}} is a line break, and named values come from v. An unknown
// macro is left as written, so a preset written for a richer macro set degrades visibly rather
// than silently.
func Expand(text string, v Vars) string {
	if !strings.Contains(text, "{{") {
		return text
	}
	text = commentPattern.ReplaceAllString(text, "")
	text = macroPattern.ReplaceAllStringFunc(text, func(m string) string {
		name := strings.ToLower(macroPattern.FindStringSubmatch(m)[1])
		switch name {
		case "trim":
			return m // handled below, once every value is in place
		case "newline":
			return "\n"
		}
		if val, ok := v[name]; ok {
			return val
		}
		return m
	})
	return trimPattern.ReplaceAllString(text, "")
}
