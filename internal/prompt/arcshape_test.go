package prompt

import (
	"strings"
	"testing"
)

func arcShapeInput() ArcInput {
	return ArcInput{
		PlayerName: "Aria",
		Events: []ArcEvent{
			{Text: "Aria saved Odo from the thugs.", Importance: 8, Characters: []string{"Aria", "Odo"}},
			{Text: "Mira sold Odo out for gold.", Importance: 9, Characters: []string{"Mira", "Odo"}},
		},
		People: []ArcPerson{
			{Name: "Odo", Saw: []int{0, 1}, Rolls: []ArcRoll{{Action: "hold the door", Band: "miss"}}},
			{Name: "Mira", Saw: []int{0, 1}},
			{Name: "Aria", Player: true, Saw: []int{0, 1}},
		},
		Opinions: true, Tags: true, Wants: true,
	}
}

// The shape and its larger budget come only when asked, so KoboldCpp's call is unchanged.
func TestArcShapeOnlyWhenAsked(t *testing.T) {
	in := arcShapeInput()
	plain, grammar := BuildArc(in)
	if strings.Contains(plain[0].Content, "exactly this shape") {
		t.Error("the shape is in the prompt without Shape")
	}
	small := ArcMaxTokens(in)
	in.Shape = true
	shaped, grammar2 := BuildArc(in)
	sys := shaped[0].Content
	if !strings.Contains(sys, `"toward_player": {"basis":`) || !strings.Contains(grammar, `"\"basis\":" ws basis`) {
		t.Error("the shaped answer and grammar must both ask for the basis of a decision")
	}
	for _, basis := range []string{"breach", "assurance", "amends", "proof", "other"} {
		if !strings.Contains(grammar, `\"`+basis+`\"`) || !strings.Contains(sys, basis+" =") {
			t.Errorf("missing basis %q in grammar or rules", basis)
		}
	}
	for _, want := range []string{`{"people": [{"name": "Odo"`, `"of": "Mira"`, `{"name": "Aria"`, `"cites": ["D1", "E1"]`, "Odo, Mira, Aria"} {
		if !strings.Contains(sys, want) {
			t.Errorf("shape lacks %q:\n%s", want, sys)
		}
	}
	if !strings.HasPrefix(sys, plain[0].Content) || shaped[1].Content != plain[1].Content || grammar != grammar2 {
		t.Error("Shape changed more than adding the shape at the end of the rules")
	}
	if ArcMaxTokens(in) <= small {
		t.Errorf("the shaped budget %d is not larger than %d", ArcMaxTokens(in), small)
	}
}

// Without the grammar: entries without names go by position, items may be plain strings with
// their cites inline, and a tag without a kind takes it from the roll it cites. The guards
// still hold: an uncited item goes.
func TestParseArcWithoutTheGrammar(t *testing.T) {
	in := arcShapeInput()
	answer := "```json\n" + `[
		{"impact": "Saved by Aria, sold out by Mira.", "toward_player": "Trusts Aria with his life (E1).",
		 "change": "No longer trusts his regulars.", "reflection": "Mira's greed beats her loyalty [E1, E2].",
		 "opinions": [{"of": "Mira", "text": "a traitor", "closeness": -5, "cites": ["E2"]}],
		 "tag": "shaken by betrayal (D1, E2)", "want": null},
		{"name": "Mira", "impact": "nothing much"}
	]` + "\n```"
	r := ParseArc(answer, in)
	if len(r.People) != 1 || r.People[0].Person != 0 {
		t.Fatalf("people = %+v", r.People)
	}
	o := r.People[0]
	if o.Toward == nil || o.Toward.Text != "Trusts Aria with his life." || len(o.Toward.Events) != 1 {
		t.Errorf("toward = %+v", o.Toward)
	}
	if o.Change != nil {
		t.Errorf("an uncited change was kept: %+v", o.Change)
	}
	if o.Reflection == nil || o.Reflection.Text != "Mira's greed beats her loyalty." || len(o.Reflection.Events) != 2 {
		t.Errorf("reflection = %+v", o.Reflection)
	}
	if len(o.Opinions) != 1 || o.Opinions[0].Of != 1 {
		t.Errorf("opinions = %+v", o.Opinions)
	}
	if o.Tag == nil || o.Tag.Kind != ArcKindScar || o.Tag.Text != "shaken by betrayal" {
		t.Errorf("tag = %+v", o.Tag)
	}
}
