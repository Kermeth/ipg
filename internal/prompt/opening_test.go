package prompt

import (
	"strings"
	"testing"
)

func TestParseSetupKeepsOnlyKnownNames(t *testing.T) {
	in := SetupInput{Places: []string{"Elven Village", "Giran"}, People: []OpeningChar{{Name: "Niko"}, {Name: "Aria"}, {Name: "Bo"}}}
	got := ParseSetup(`{"place": "elven village", "with": ["niko", "Ghost", "Aria", "Bo"]}`, in)
	if got.Place != "Elven Village" || len(got.With) != 2 || got.With[0] != "Niko" || got.With[1] != "Aria" {
		t.Errorf("setup = %+v", got)
	}
	if got := ParseSetup(`{"place": "Atlantis", "with": []}`, in); got.Place != "" {
		t.Errorf("unknown place kept: %+v", got)
	}
	_, grammar := BuildSetup(in)
	if !strings.Contains(grammar, `"\"Giran\""`) || !strings.Contains(grammar, `"\"Niko\""`) {
		t.Errorf("grammar = %s", grammar)
	}
}

// The wish speaks as the player, so the narrator is told who "my character" is: otherwise it
// invents somebody for the part.
func TestOpeningNudgeNamesWhoTheWishMeans(t *testing.T) {
	p := OpeningNudge(OpeningInput{PlayerName: "Wren", Hint: "My character walks in."})
	if !strings.Contains(p, `where "I" and "my character" are Wren: My character walks in. `) {
		t.Errorf("nudge = %s", p)
	}
}
