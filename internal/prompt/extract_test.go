package prompt

import (
	"strings"
	"testing"
)

func extractInput() ExtractInput {
	return ExtractInput{
		PlayerName:  "Aria",
		Location:    "The Forge",
		Present:     []string{"Aria", "Torvin"},
		KnownPeople: []string{"Aria", "Torvin", "Sera"},
		KnownPlaces: []string{"The Forge", "Market"},
		Window: []Line{
			{Name: "Aria", Role: LinePlayer, Content: "Who forged this?"},
			{Name: "Torvin", Role: LineCharacter, Content: "*whispers* The Grey Widow, out at Hollow Mill."},
		},
	}
}

func TestBuildExtract(t *testing.T) {
	msgs, grammar := BuildExtract(extractInput())
	if !strings.Contains(msgs[0].Content, "write Aria, never \"you\"") {
		t.Errorf("system = %s", msgs[0].Content)
	}
	if !strings.Contains(msgs[1].Content, "Known places: The Forge, Market") || !strings.Contains(msgs[1].Content, "NEW lines:\nAria: Who forged this?") {
		t.Errorf("user = %s", msgs[1].Content)
	}
	if !strings.Contains(grammar, `wname ::= "\"Aria\"" | "\"Torvin\""`) || !strings.Contains(grammar, `"\"revelation\""`) {
		t.Errorf("grammar = %s", grammar)
	}
}

// A live model narrowed "Mira warned Aria..." to [Odo], so Mira could never recall her own
// warning. Narrowing keeps whoever the event is about.
func TestParseExtractKeepsActors(t *testing.T) {
	in := extractInput()
	in.Present = []string{"Aria", "Torvin", "Mira", "Odo"}
	answer := `{"events": [
		{"text": "Mira warned Aria about the broken seal.", "kind": "dialogue", "importance": 7, "characters": [], "witnesses": ["Torvin"]},
		{"text": "The smith handed over the blade.", "kind": "action", "importance": 3, "characters": ["Odo"], "witnesses": ["Torvin"]},
		{"text": "An odorous cloud drifted by.", "kind": "other", "importance": 1, "characters": [], "witnesses": ["Torvin"]},
		{"text": "Mira's knife glinted.", "kind": "other", "importance": 1, "characters": [], "witnesses": []}]}`
	x, err := ParseExtract(answer, in)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"Torvin", "Mira"}, {"Torvin", "Odo"}, {"Torvin"}, nil}
	for i, w := range want {
		if strings.Join(x.Events[i].Witnesses, ",") != strings.Join(w, ",") {
			t.Errorf("event %d witnesses = %v, want %v", i, x.Events[i].Witnesses, w)
		}
	}
}

func TestParseExtract(t *testing.T) {
	answer := `{"events": [
		{"text": "  Torvin told Aria the blade was forged by the Grey Widow.  ", "kind": "Revelation", "importance": 14, "persist": true,
		 "characters": ["Torvin", "Grey Widow", "torvin"], "witnesses": ["torvin", "Nobody"], "keywords": ["blade", "Grey Widow"]},
		{"text": "", "kind": "action"},
		{"text": "Aria nodded.", "kind": "gesture", "importance": 0}],
		"new_people": [{"name": "The Grey Widow", "note": "forged the blade"}, {"name": "Sera", "note": "known"}, {"name": "the torvin", "note": ""}],
		"new_places": [{"name": "Hollow Mill", "note": "where the Widow lives"}, {"name": "forge", "note": "known"}]}`
	x, err := ParseExtract(answer, extractInput())
	if err != nil {
		t.Fatal(err)
	}
	if len(x.Events) != 2 {
		t.Fatalf("events = %+v", x.Events)
	}
	e := x.Events[0]
	if e.Text != "Torvin told Aria the blade was forged by the Grey Widow." || e.Kind != "revelation" || e.Importance != 10 ||
		len(e.Characters) != 2 || len(e.Witnesses) != 1 || e.Witnesses[0] != "Torvin" {
		t.Errorf("event = %+v", e)
	}
	if x.Events[1].Kind != "other" || x.Events[1].Importance != 1 {
		t.Errorf("defaults = %+v", x.Events[1])
	}
	if len(x.NewPeople) != 1 || x.NewPeople[0].Name != "The Grey Widow" {
		t.Errorf("people = %+v", x.NewPeople)
	}
	// "forge" matches "The Forge" once the article is ignored.
	if len(x.NewPlaces) != 1 || x.NewPlaces[0].Name != "Hollow Mill" {
		t.Errorf("places = %+v", x.NewPlaces)
	}
}
