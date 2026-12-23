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
	in := meanwhileInput()
	in.Characters[1].Where = in.Characters[0].Where
	m, err := ParseMeanwhile(answer, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Events) != 2 || strings.Join(m.Events[0].Witnesses, ",") != "Odo,Mira" || strings.Join(m.Events[1].Witnesses, ",") != "Mira,Odo" {
		t.Errorf("events = %+v", m.Events)
	}
	for _, where := range []string{"", "Temple"} {
		in.Characters[1].Where = where
		m, err := ParseMeanwhile(answer, in)
		if err != nil || len(m.Events) != 0 {
			t.Errorf("shared an event across locations (Mira at %q): %+v %v", where, m.Events, err)
		}
	}
}

func TestMeanwhileSoloScope(t *testing.T) {
	in := MeanwhileInput{PlayerName: "Aria", PlayerWhere: "Secret base", Goal: "repair the lighthouse lamp",
		Characters: []Offstage{{Name: "Mira", Where: "Workshop", Recent: []string{"Mira unpacked the lamp."}}},
		Excluded:   []string{"Aria", "Odo"}, Rumour: true, Threads: []string{"find the password"},
		Places: []string{"Tower"}, RumourPlaces: []string{"Tower"}}
	for _, shaped := range []bool{false, true} {
		in.Shape = shaped
		msgs, g := BuildMeanwhile(in)
		all := msgs[0].Content + msgs[1].Content + g
		for _, private := range []string{"Secret base", "password", "Tower", "Odo", "rumour"} {
			if strings.Contains(all, private) {
				t.Errorf("private pass leaked %q", private)
			}
		}
		if strings.Count(all, in.Goal) != 1 || !strings.Contains(all, "Mira unpacked") ||
			!strings.Contains(g, "event?") || in.MaxTokens() >= MeanwhileMaxTokens {
			t.Errorf("missing scoped action: %s", all)
		}
		if strings.Contains(all, "exactly this shape") != shaped {
			t.Errorf("shape=%t", shaped)
		}
	}
	in.Characters = append(in.Characters, Offstage{Name: "Odo"})
	msgs, _ := BuildMeanwhile(in)
	if strings.Contains(msgs[1].Content, in.Goal) {
		t.Fatal("multiple owners got a private goal")
	}
	m, err := ParseMeanwhile(`{"events":[{"text":"Mira took a step."}],"moves":[{"name":"Mira","to":"Tower"}],"rumour":{"text":"x"}}`, in)
	if err != nil || len(m.Events)+len(m.Moves) > 0 || m.Rumour != nil {
		t.Fatalf("invalid scope produced effects: %+v %v", m, err)
	}
}

func TestParseMeanwhileSoloScope(t *testing.T) {
	in := MeanwhileInput{PlayerName: "Aria", Goal: "repair the lamp", Excluded: []string{"Odo"},
		Characters: []Offstage{{Name: "Mira", Recent: []string{"Mira unpacked the lamp."}}}}
	for _, item := range []string{
		`{"text":"Mira unpacked the lamp.","characters":["Mira"]}`,
		`{"text":"Mira called for Odo.","characters":["Mira"]}`,
		`{"text":"Mira told Aria to leave.","characters":["Mira"]}`,
		`{"text":"Mira packed the lamp.","characters":["Mira","a thief"]}`,
		`{"text":"Mira packed the lamp.","witnesses":["odo"]}`,
		`{"text":"Someone took the lamp.","witnesses":["Mira"]}`,
		`{"text":"Mirabel left the workshop.","characters":["Mira"]}`,
	} {
		m, err := ParseMeanwhile(`{"events":[`+item+`],"moves":[]}`, in)
		if err != nil || len(m.Events) != 0 {
			t.Errorf("accepted %s: %+v %v", item, m, err)
		}
	}
}
