package prompt

import (
	"strings"
	"testing"
)

// Off KoboldCpp no grammar fixes the types. One wrong type used to throw the whole window
// away; now it costs that value, or that event, alone.
func TestParseExtractToleratesLooseTypes(t *testing.T) {
	in := ExtractInput{PlayerName: "Aria", Present: []string{"Aria", "Odo"}, KnownPeople: []string{"Aria", "Odo"}}
	answer := "```json\n" + `{"events": [
		{"text": "Odo hid the logbook under his cellar floor.", "kind": "Revelation", "importance": "8", "persist": "yes",
		 "characters": "Odo, Aria", "witnesses": [], "keywords": ["logbook", 3, "cellar"]},
		"a stray string where an event belongs",
		{"text": "Aria paid Odo a silver coin.", "kind": "action", "importance": 2.6, "persist": false,
		 "characters": ["Aria", "Odo"], "witnesses": null, "keywords": "coin"}
	], "new_people": ["Selka", {"name": "Brother Ivo", "note": "a temple clerk"}], "new_places": [{"name": "Port Hollow", "note": 7}]}` + "\n```"
	x, err := ParseExtract(answer, in)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if len(x.Events) != 2 {
		t.Fatalf("events = %+v", x.Events)
	}
	e := x.Events[0]
	if e.Kind != "revelation" || e.Importance != 8 || !e.Persist || strings.Join(e.Characters, "|") != "Odo|Aria" ||
		strings.Join(e.Keywords, "|") != "logbook|cellar" {
		t.Errorf("first event = %+v", e)
	}
	if e := x.Events[1]; e.Importance != 3 || e.Persist || strings.Join(e.Keywords, "|") != "coin" {
		t.Errorf("second event = %+v", e)
	}
	if len(x.NewPeople) != 2 || x.NewPeople[0].Name != "Selka" || x.NewPeople[1].Note != "a temple clerk" {
		t.Errorf("new people = %+v", x.NewPeople)
	}
	if len(x.NewPlaces) != 1 || x.NewPlaces[0].Note != "7" {
		t.Errorf("new places = %+v", x.NewPlaces)
	}
}

// The shape goes into the prompt only when asked, so KoboldCpp's prompt is unchanged.
func TestExtractShapeOnlyWhenAsked(t *testing.T) {
	in := ExtractInput{
		PlayerName: "Aria", Present: []string{"Aria", "Odo", "Mira"},
		Where:  []WhereWas{{Name: "Aria", Spots: []string{"bar"}}, {Name: "Mira", Spots: []string{"hearth"}}},
		Window: []Line{{Name: "Aria", Role: LinePlayer, Content: "Hello."}},
	}
	plain, grammar := BuildExtract(in)
	if strings.Contains(plain[0].Content, "exactly this shape") {
		t.Error("the shape is in the prompt without Shape")
	}
	in.Shape = true
	shaped, grammar2 := BuildExtract(in)
	sys := shaped[0].Content
	for _, want := range []string{`{"events": [{"text"`, `"importance": 5`, `"quiet": false, "at": "bar"`, `"new_people": [{"kind": "person", "name"`} {
		if !strings.Contains(sys, want) {
			t.Errorf("shape lacks %q:\n%s", want, sys)
		}
	}
	if !strings.HasPrefix(sys, plain[0].Content) || shaped[1].Content != plain[1].Content || grammar != grammar2 {
		t.Error("Shape changed more than adding the shape at the end of the rules")
	}
	in.Where = nil
	if together, _ := BuildExtract(in); strings.Contains(together[0].Content, `"quiet"`) {
		t.Error("the shape asks for quiet with nobody apart")
	}
}
