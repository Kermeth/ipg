package prompt

import (
	"strings"
	"testing"
)

func sparksIn() SparksInput {
	return SparksInput{WorldName: "Saltmarsh", PlayerName: "Aria",
		Places:  []SparkPlace{{Name: "The Gilded Eel", Residents: 1}, {Name: "Old Lighthouse"}},
		Cast:    []OpeningChar{{Name: "Odo", Core: "the barkeep"}},
		Threads: []string{"Who poisoned the well?"}}
}

func TestParseSparksKeepsOnlyKnownNames(t *testing.T) {
	answer := `{"cards":[` +
		`{"emoji":"🕯️","name":"Wren","pitch":"Keeps the light.","place":"old lighthouse","with":"","bond":"none"},` +
		`{"emoji":"x","name":"Odo","pitch":"Odo's sister.","place":"Nowhere","with":"odo","bond":"his sister"},` +
		`{"emoji":"🗡","name":"Silas Crane","pitch":"","place":"","with":"","bond":""},` +
		`{"emoji":"","name":"Extra","pitch":"A fourth.","place":"","with":"you","bond":"debtor"}]}`
	got := ParseSparks(answer, sparksIn())
	if len(got) != 2 {
		t.Fatalf("cards = %+v", got)
	}
	a, b := got[0], got[1]
	if a.Direction != "belongs" || a.Place != "Old Lighthouse" || a.Bond != "" || a.Name != "Wren" {
		t.Errorf("first = %+v", a)
	}
	if b.Direction != "bond" || b.Name != "" || b.Place != "" || b.With != "Odo" || b.Bond != "his sister" || b.Emoji != "✨" {
		t.Errorf("second = %+v", b)
	}
}

func TestBuildSparksListsEmptyPlacesFirst(t *testing.T) {
	in := sparksIn()
	in.Hint = "someone dangerous"
	msgs, g := BuildSparks(in)
	u := msgs[1].Content
	if !strings.Contains(u, "Places: Old Lighthouse (nobody lives here), The Gilded Eel (1 live here)") ||
		!strings.Contains(u, "wish: someone dangerous") || !strings.Contains(u, "poisoned the well") {
		t.Errorf("user message:\n%s", u)
	}
	if !strings.Contains(g, `"\"Old Lighthouse\""`) || !strings.Contains(g, `"\"{{user}}\""`) || !strings.Contains(g, `"\"Odo\""`) {
		t.Errorf("grammar:\n%s", g)
	}
}
