package prompt

import (
	"strings"
	"testing"
)

func TestBondsReachThePrompt(t *testing.T) {
	in := baseInput()
	in.Speaker.Bonds = []Bond{
		{With: "{{user}}", Bond: "{{char}} taught {{user}} the trade"},
		{With: "Mira", Bond: "his estranged daughter"},
	}
	in.Present[0] = in.Speaker
	in.Present[1].Bonds = []Bond{{With: "Torvin", Bond: "owes him money"}, {With: "Odo", Bond: "her cousin"}}
	in.MemoryRecall = "- Torvin once saved {{user}} from a fire."
	all := joined(Build(in).Messages)
	for _, want := range []string{
		// The speaker knows every bond, present or not, with the macros resolved.
		"Who they are to others, from before the story:\n- Aria: Torvin taught Aria the trade\n- Mira: his estranged daughter",
		// The cast shows bonds between people who are here, and nobody absent.
		"- Sera: A guild clerk. (to Torvin: owes him money)",
		"Torvin once saved Aria from a fire.",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("prompt misses %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "her cousin") || strings.Contains(all, "{{user}}") {
		t.Errorf("absent bond or raw macro in the prompt:\n%s", all)
	}
}

func TestSameName(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"Alise", "alise", true}, {"Alise", "Alise Vane", true}, {"Alise Vane", "Alise", true},
		{"Alise Vane", "Alise Moor", false}, {"Ali", "Alise", false}, {"", "Alise", false},
	} {
		if got := SameName(c.a, c.b); got != c.want {
			t.Errorf("SameName(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestCardNameDropsTheSubtitle(t *testing.T) {
	for in, want := range map[string]string{
		"Alise - Betrayed In The Dungeon": "Alise",
		"Mira | The Witch":                "Mira",
		"Jean-Luc":                        "Jean-Luc",
		"Lunaria":                         "Lunaria",
		" - Nameless":                     "- Nameless",
	} {
		if got := CardName(in); got != want {
			t.Errorf("CardName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseTidyKeepsBonds(t *testing.T) {
	td, err := ParseTidy(`{"description": "Who: Lunaria.", "bonds": [
		{"with": "{{user}}", "bond": "their personal maid", "closeness": 9},
		{"with": "you", "bond": "a second one for the player", "closeness": 1},
		{"with": "Aurelia", "bond": "childhood friend, now her princess", "closeness": 4},
		{"with": "", "bond": "nobody", "closeness": 0}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(td.Bonds) != 2 || td.Bonds[0] != (TidyBond{"{{user}}", "their personal maid", 5}) || td.Bonds[1].With != "Aurelia" {
		t.Errorf("bonds = %+v", td.Bonds)
	}
	if _, grammar := BuildTidy(TidyInput{Name: "Lunaria"}); !strings.Contains(grammar, `"\"bonds\":"`) {
		t.Errorf("grammar lacks bonds: %s", grammar)
	}
}

func TestTrackerRefusesThePlaceAsASpot(t *testing.T) {
	in := spotsInput()
	in.Spots = []string{"gilded eel", "bar"}
	in.Spots = PlaceSpots(in.Place, in.Spots)
	if len(in.Spots) != 1 || in.Spots[0] != "bar" {
		t.Fatalf("spots = %v", in.Spots)
	}
	d, err := ParseTracker(`{"characters": [{"name": "Odo", "spot": "The Gilded Eel", "position": "by the door"}]}`, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Characters) != 1 || d.Characters[0].Spot != nil || len(d.NewSpots) != 0 {
		t.Errorf("the place became a spot: %+v %v", d.Characters, d.NewSpots)
	}
}

func TestTrackerRelationIsTowardThePlayer(t *testing.T) {
	in := TrackerInput{
		PlayerName: "Aria",
		Present:    []TrackedChar{{Name: "Aria", IsPlayer: true}, {Name: "Alise"}, {Name: "Lunaria"}},
		New:        []Line{{Name: "Alise", Role: LineCharacter, Content: "Shut it, doll."}},
		Kinds:      TrackerKinds{Relations: true},
	}
	d, err := ParseTracker(`{"characters": [
		{"name": "Alise", "mood": "bitter", "relation": "hostile toward Lunaria"},
		{"name": "Lunaria", "relation": "wary of Aria, unlike Alise"}]}`, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Characters) != 2 || d.Characters[0].Relation != nil || *d.Characters[0].Mood != "bitter" ||
		d.Characters[1].Relation == nil {
		t.Errorf("delta = %+v %+v", d.Characters[0], d.Characters[1])
	}
}
