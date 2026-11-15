package prompt

import (
	"strings"
	"testing"
)

// The shape goes into the prompt only when asked, so KoboldCpp's prompt is unchanged.
func TestMeanwhileShapeOnlyWhenAsked(t *testing.T) {
	in := MeanwhileInput{
		PlayerName: "Aria",
		Characters: []Offstage{{Name: "Odo"}},
		Places:     []string{"Market"},
		Rumour:     true,
	}
	plain, grammar := BuildMeanwhile(in)
	if strings.Contains(plain[0].Content, "exactly this shape") {
		t.Error("the shape is in the prompt without Shape")
	}
	in.Shape = true
	shaped, grammar2 := BuildMeanwhile(in)
	sys := shaped[0].Content
	for _, want := range []string{`"moves": [{"name": "Odo", "to": "Market"}]`, `"rumour": {"text"`, `"importance": 5`} {
		if !strings.Contains(sys, want) {
			t.Errorf("shape lacks %q:\n%s", want, sys)
		}
	}
	if !strings.HasPrefix(sys, plain[0].Content) || shaped[1].Content != plain[1].Content || grammar != grammar2 {
		t.Error("Shape changed more than adding the shape at the end of the rules")
	}
}

// Moves come as a list of objects or as an object keyed by name; both are read, and the
// parser still keeps only listed people and places.
func TestParseMeanwhileMovesEitherWay(t *testing.T) {
	in := MeanwhileInput{Characters: []Offstage{{Name: "Odo"}, {Name: "Mira"}}, Places: []string{"Harbour", "Market"}}
	for _, answer := range []string{
		`{"events": [], "moves": [{"name": "Odo", "to": "Market"}, {"name": "Mira", "to": "Nowhere"}]}`,
		`{"events": [], "moves": {"Odo": "Market", "Mira": "Nowhere"}}`,
	} {
		m, err := ParseMeanwhile(answer, in)
		if err != nil || len(m.Moves) != 1 || m.Moves[0] != (Move{Name: "Odo", To: "Market"}) {
			t.Errorf("%s: moves = %+v, %v", answer, m.Moves, err)
		}
	}
}
