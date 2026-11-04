package prompt

import (
	"strings"
	"testing"
)

func meanwhileInput() MeanwhileInput {
	return MeanwhileInput{
		WorldName: "Varra", PlayerName: "Aria", PlayerWhere: "Ashford", Now: "Day 2, 09:00 (morning)", Elapsed: "14 hours",
		Characters: []Offstage{
			{Name: "Odo", Description: "The barkeep. Nosy.", Where: "Gilded Eel", Recent: []string{"Odo sent Aria to Captain Brannoc."}},
			{Name: "Mira", Description: "An informant."},
		},
		Places: []string{"Gilded Eel", "Temple"},
	}
}

func TestBuildMeanwhile(t *testing.T) {
	msgs, grammar := BuildMeanwhile(meanwhileInput())
	u := msgs[1].Content
	for _, want := range []string{"Time since the last update: 14 hours", "Aria is at Ashford (not involved).",
		"- Odo (at Gilded Eel): The barkeep.", "    recently: Odo sent Aria to Captain Brannoc.", "Places they can go: Gilded Eel, Temple"} {
		if !strings.Contains(u, want) {
			t.Errorf("missing %q in:\n%s", want, u)
		}
	}
	if !strings.Contains(grammar, `cname ::= "\"Odo\"" | "\"Mira\""`) || !strings.Contains(grammar, `place ::= "\"Gilded Eel\"" | "\"Temple\""`) {
		t.Errorf("grammar = %s", grammar)
	}
}

func TestParseMeanwhile(t *testing.T) {
	answer := `{"events": [
		{"text": "Odo gossiped about Aria with a merchant.", "characters": ["Odo", "a merchant"], "witnesses": [], "importance": 3, "persist": false},
		{"text": "Mira met a priest at the temple.", "characters": ["Mira"], "witnesses": ["mira", "Aria"], "importance": 12, "persist": true},
		{"text": "A storm rolled in.", "characters": [], "witnesses": []}],
		"moves": [{"name": "Mira", "to": "temple"}, {"name": "Mira", "to": "Gilded Eel"}, {"name": "Aria", "to": "Temple"}, {"name": "Odo", "to": "Ashford"}]}`
	m, err := ParseMeanwhile(answer, meanwhileInput())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Events) != 2 || strings.Join(m.Events[0].Witnesses, ",") != "Odo" || strings.Join(m.Events[1].Witnesses, ",") != "Mira" || m.Events[1].Importance != 10 {
		t.Errorf("events = %+v", m.Events)
	}
	if len(m.Moves) != 1 || m.Moves[0] != (Move{Name: "Mira", To: "Temple"}) {
		t.Errorf("moves = %+v", m.Moves)
	}
}

// A live model wrote "Mira traded a ring..." witnessed by Odo alone: Mira must see what she did.
func TestParseMeanwhileKeepsActors(t *testing.T) {
	answer := `{"events": [
		{"text": "Mira traded a rusted ring for silver.", "characters": [], "witnesses": ["Odo"], "importance": 6, "persist": false},
		{"text": "The barkeep whispered nervously.", "characters": ["Odo"], "witnesses": ["Mira"], "importance": 4, "persist": false}],
		"moves": []}`
	m, err := ParseMeanwhile(answer, meanwhileInput())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Events) != 2 || strings.Join(m.Events[0].Witnesses, ",") != "Odo,Mira" || strings.Join(m.Events[1].Witnesses, ",") != "Mira,Odo" {
		t.Errorf("events = %+v", m.Events)
	}
}
