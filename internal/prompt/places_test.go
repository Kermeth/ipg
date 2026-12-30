package prompt

import (
	"strings"
	"testing"
)

func TestPlaces(t *testing.T) {
	cands := []PlaceCandidate{
		{Title: "Gludio and Gludin", Keys: []string{"Gludio", "Gludin"}, Content: "Gludio is a castle town in the southwest of Aden."},
		{Title: "Einhasad", Keys: []string{"Einhasad"}, Content: "Goddess of light."},
		{Title: "Ruins of Despair", Keys: []string{"Ruins of Despair"}, Content: "Near Gludio."},
	}
	msgs, grammar := BuildPlaces("Aden", cands)
	if !strings.Contains(msgs[1].Content, "0. Gludio and Gludin (keys: Gludio, Gludin)") || !strings.Contains(grammar, `idx ::= "0" | "1" | "2"`) {
		t.Errorf("build:\n%s\n%s", msgs[1].Content, grammar)
	}
	got, err := ParsePlaces(`{"entries":[
		{"i":0,"place":true,"name":"Gludio","near":[{"name":"Gludio","minutes":5},{"name":"Gludin","minutes":0}],"dir":"SW"},
		{"i":1,"place":false,"name":"","near":[],"dir":""},
		{"i":2,"place":true,"name":"","near":[{"name":"Gludio","minutes":99999}],"dir":"up"},
		{"i":7,"place":true,"name":"Nowhere"}]}`, cands)
	if err != nil {
		t.Fatal(err)
	}
	g := got[0]
	if !g.Place || g.Name != "Gludio" || g.Dir != "sw" || len(g.Near) != 1 || g.Near[0].Name != "Gludin" || g.Near[0].Minutes != 120 {
		t.Errorf("gludio = %+v", g)
	}
	if got[1].Place || len(got) != 3 {
		t.Errorf("answers = %+v", got)
	}
	if r := got[2]; r.Name != "Ruins of Despair" || r.Dir != "" || r.Near[0].Minutes != 3*24*60 {
		t.Errorf("ruins = %+v", r)
	}

	// Inside is another place the entry names, never itself nor one it says nothing of.
	inn := []PlaceCandidate{{Title: "The Rusty Anchor", Keys: []string{"Rusty Anchor"}, Content: "A tavern on Gludin's docks, in the town of Gludin."}}
	for in, want := range map[string]string{"Gludin": "Gludin", "The Rusty Anchor": "", "Kingdom of Aden": "", "": ""} {
		got, _ := ParsePlaces(`{"entries":[{"i":0,"place":true,"name":"The Rusty Anchor","inside":"`+in+`","near":[],"dir":""}]}`, inn)
		if got[0].Inside != want {
			t.Errorf("inside %q = %q", in, got[0].Inside)
		}
	}

	// A name the entry does not carry is a place it mentions, not the one it is about.
	trade := []PlaceCandidate{
		{Title: "Coin and Trade", Keys: []string{"Adena", "merchant"}, Content: "Giran is the great market town."},
		{Title: "The Wasteland", Keys: []string{"Wasteland"}, Content: "A dry waste."},
	}
	got, _ = ParsePlaces(`{"entries":[{"i":0,"place":true,"name":"Giran","near":[],"dir":""},
		{"i":1,"place":true,"name":"The Wasteland","near":[],"dir":""}]}`, trade)
	if got[0].Place || !got[1].Place {
		t.Errorf("named by the entry: %+v", got)
	}
}
