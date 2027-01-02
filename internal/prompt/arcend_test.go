package prompt

import (
	"strings"
	"testing"
)

func endInput() ArcInput {
	return ArcInput{PlayerName: "Aria", Wants: true,
		Events: []ArcEvent{
			{Text: "Mira found her brother alive at the mill.", Importance: 9},
			{Text: "Odo burned the last map to the vault.", Importance: 8},
		},
		People: []ArcPerson{
			{Name: "Mira", Saw: []int{0}, Want: "to find her brother"},
			{Name: "Aria", Player: true, Saw: []int{0, 1}},
		}}
}

func TestArcWantEnd(t *testing.T) {
	const good = `{"how":"Achieved","text":"Has her brother back and no longer runs.","cites":["E1"]}`
	cases := []struct {
		name, fields string
		edit         func(*ArcInput)
		how, text    string
		want         string
	}{
		{name: "achieved", fields: `"want_end":` + good, how: WantAchieved, text: "Has her brother back and no longer runs."},
		{name: "lost", fields: `"want_end":{"how":"lost","text":"Has stopped hoping.","cites":["E1"]}`, how: WantLost, text: "Has stopped hoping."},
		{name: "no text still ends", fields: `"want_end":{"how":"achieved","text":"","cites":["E1"]}`, how: WantAchieved},
		{name: "next goal", fields: `"want_end":` + good + `,"want":{"text":"to open a bakery","cites":["E1"]}`,
			how: WantAchieved, text: "Has her brother back and no longer runs.", want: "to open a bakery"},
		{name: "the old goal again", fields: `"want_end":` + good + `,"want":{"text":"to find her brother","cites":["E1"]}`,
			how: WantAchieved, text: "Has her brother back and no longer runs."},
		{name: "unwitnessed", fields: `"want_end":{"how":"achieved","text":"Is free.","cites":["E2"]}`},
		{name: "uncited", fields: `"want_end":{"how":"achieved","text":"Is free.","cites":[]}`},
		{name: "open", fields: `"want_end":{"now":"Still looking.","how":"open","text":"Is closer.","cites":["E1"]}`},
		{name: "unknown how", fields: `"want_end":{"how":"progress","text":"Is closer.","cites":["E1"]}`},
		{name: "plain string", fields: `"want_end":"achieved (E1)"`},
		{name: "no goal", fields: `"want_end":` + good, edit: func(in *ArcInput) { in.People[0].Want = "" }},
		{name: "fixed", fields: `"want_end":` + good + `,"want":{"text":"to open a bakery","cites":["E1"]}`,
			edit: func(in *ArcInput) { in.People[0].WantFixed = true }},
		{name: "wants off", fields: `"want_end":` + good, edit: func(in *ArcInput) { in.Wants = false }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := endInput()
			if c.edit != nil {
				c.edit(&in)
			}
			res := ParseArc(`{"people":[{"name":"Mira",`+c.fields+`}]}`, in)
			var o ArcOutcome
			if len(res.People) > 0 {
				o = res.People[0]
			}
			how, text, want := "", "", ""
			if o.WantEnd != nil {
				how, text = o.WantEnd.How, o.WantEnd.Text
			}
			if o.Want != nil {
				want = o.Want.Text
			}
			if how != c.how || text != c.text || want != c.want {
				t.Errorf("got %q %q %q", how, text, want)
			}
		})
	}
	// The same thing said twice is kept once, as the ending.
	res := ParseArc(`{"people":[{"name":"Mira","change":{"text":"Has her brother back and no longer runs.","cites":["E1"]},"want_end":`+good+`}]}`, endInput())
	if len(res.People) != 1 || res.People[0].Change != nil || res.People[0].WantEnd == nil {
		t.Errorf("repeated change: %+v", res.People)
	}
	// The player's goal is never the model's to end.
	in := endInput()
	in.People[1].Want = "to rest"
	if res := ParseArc(`{"people":[{"name":"Aria","want_end":`+good+`}]}`, in); len(res.People) != 0 {
		t.Errorf("player: %+v", res.People)
	}
}

func TestArcWantEndOnlyAskedWithAGoal(t *testing.T) {
	in := endInput()
	in.Shape = true
	msgs, g := BuildArc(in)
	all := msgs[0].Content
	if !strings.Contains(all, "- want_end:") || !strings.Contains(all, `"want_end": {"now"`) ||
		!strings.Contains(g, `\"want_end\":`) || !strings.Contains(g, "ending ::=") {
		t.Errorf("want_end not asked for:\n%s\n%s", all, g)
	}
	room := ArcMaxTokens(in)
	in.People[0].WantFixed = true
	msgs, g = BuildArc(in)
	if strings.Contains(msgs[0].Content+g, "want_end") || strings.Contains(g, "ending ::=") || ArcMaxTokens(in) >= room {
		t.Error("want_end asked for with no goal that may end")
	}
	if !strings.Contains(msgs[1].Content, "to find her brother (fixed") {
		t.Errorf("a fixed goal is not marked:\n%s", msgs[1].Content)
	}
}
