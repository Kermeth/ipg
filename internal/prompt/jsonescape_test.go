package prompt

import (
	"encoding/json"
	"testing"
)

// A name that starts or ends with a quote keeps it: trimming every quote off the end once left
// a lone backslash, which escaped the closing quote of the answer shape and the grammar.
func TestJSONEscapeRoundTrips(t *testing.T) {
	for _, s := range []string{"", "Torvin", `Bob "Ace"`, `"Ace" Bob`, `"`, `""`, `back\`, "two\nlines", "Zoë & <Mia>"} {
		var got string
		if err := json.Unmarshal([]byte(`"`+jsonEscape(s)+`"`), &got); err != nil {
			t.Errorf("%q: %v", s, err)
		} else if got != s {
			t.Errorf("%q came back as %q", s, got)
		}
	}
}
