package prompt

import (
	"strings"
	"testing"
)

func socialInput() MeanwhileInput {
	return MeanwhileInput{
		WorldName: "Varra", PlayerName: "Aria", Now: "Day 3, 18:00 (evening)", Elapsed: "6 hours",
		Characters: []Offstage{
			{Name: "Mira", Description: "A locksmith.", Where: "Market"},
			{Name: "Odo", Description: "The barkeep.", Where: "Market"},
		},
		Social:   true,
		Shared:   []string{"Odo broke his promise to Mira."},
		Excluded: []string{"Aria", "Bea"},
	}
}

// A malformed social request falls back to an empty general pass: nobody
// is away, so nothing can be written for anyone.
func TestMeanwhileSocialScope(t *testing.T) {
	ok := socialInput()
	ok.Places, ok.Rumour, ok.RumourPlaces, ok.Threads, ok.PlayerWhere = []string{"Docks"}, true, []string{"Docks"}, []string{"x"}, "Docks"
	if s := ok.scoped(); !s.Social || len(s.Characters) != 2 || s.Rumour || s.Places != nil || s.RumourPlaces != nil || s.Threads != nil || s.PlayerWhere != "" {
		t.Fatalf("a valid pair lost its scope or kept travel and rumours: %+v", s)
	}
	for name, mutate := range map[string]func(*MeanwhileInput){
		"private goal": func(in *MeanwhileInput) { in.Goal = "Get the ledger back." },
		"one person":   func(in *MeanwhileInput) { in.Characters = in.Characters[:1] },
		"three people": func(in *MeanwhileInput) {
			in.Characters = append(in.Characters, Offstage{Name: "Bea", Where: "Market"})
		},
		"separate places":   func(in *MeanwhileInput) { in.Characters[1].Where = "Docks" },
		"unknown place":     func(in *MeanwhileInput) { in.Characters[0].Where, in.Characters[1].Where = "", "" },
		"same person twice": func(in *MeanwhileInput) { in.Characters[1].Name = "mira" },
		"no incident":       func(in *MeanwhileInput) { in.Shared = nil },
		"two incidents":     func(in *MeanwhileInput) { in.Shared = append(in.Shared, "Mira hid the key.") },
		"unshared memory":   func(in *MeanwhileInput) { in.Characters[0].Recent = []string{"Mira read Odo's letter."} },
	} {
		in := socialInput()
		in.Characters = append([]Offstage(nil), in.Characters...)
		mutate(&in)
		s := in.scoped()
		if s.Social || s.Goal != "" || s.Characters != nil || s.Shared != nil {
			t.Errorf("%s: kept %+v", name, s)
		}
		msgs, grammar := BuildMeanwhile(in)
		for _, leak := range []string{"Get the ledger back", "Mira read Odo's letter", "broke his promise", "Mira hid"} {
			if strings.Contains(msgs[0].Content+msgs[1].Content, leak) {
				t.Errorf("%s: the request still contains %q", name, leak)
			}
		}
		if !strings.Contains(grammar, `events ::= "[" ws "]"`) {
			t.Errorf("%s: the grammar allows events", name)
		}
		answer := `{"events":[{"text":"Mira hid her tools from Odo.","characters":["Mira","Odo"],"witnesses":["Mira","Odo"],"importance":3,"persist":false}],"moves":[{"name":"Odo","to":"Docks"}],"rumour":{"text":"Rumour: thieves."}}`
		if m, err := ParseMeanwhile(answer, in); err != nil || len(m.Events)+len(m.Moves) != 0 || m.Rumour != nil {
			t.Errorf("%s: accepted %+v %v", name, m, err)
		}
	}
}

func TestBuildMeanwhileSocial(t *testing.T) {
	in := socialInput()
	in.Shape = true
	msgs, grammar := BuildMeanwhile(in)
	all := msgs[0].Content + "\n" + msgs[1].Content
	for _, want := range []string{"between Mira and Odo", "- Mira (at Market)", "- Odo (at Market)", "- Odo broke his promise to Mira.",
		`"characters": ["Mira", "Odo"], "witnesses": ["Mira", "Odo"]`, `"moves": []}`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	for _, leak := range []string{"Bea", "Private goal", "Places they can go", "rumour"} {
		if strings.Contains(all, leak) {
			t.Errorf("request contains %q:\n%s", leak, all)
		}
	}
	for _, want := range []string{`root ::= "{" ws "\"cause\":" ws ( afirst | asecond )`, `afirst ::= "\"Odo\"" "," ws trust`, `asecond ::= "\"Mira\"" "," ws trust`, `"\"text\":" ws "\"Mira" strend`, `"\"text\":" ws "\"Odo" strend`, `"\"characters\":" ws cnames`,
		`cnames ::= "[" ws "\"Mira\"" ws "," ws "\"Odo\"" ws "]"`, `moves ::= "[" ws "]"`} {
		if !strings.Contains(grammar, want) {
			t.Errorf("grammar lacks %q:\n%s", want, grammar)
		}
	}
	if in.MaxTokens() != 240 {
		t.Errorf("max tokens = %d", in.MaxTokens())
	}
}

func TestParseMeanwhileSocial(t *testing.T) {
	event := func(text, chars, wit string) string {
		return `{"text":"` + text + `","characters":` + chars + `,"witnesses":` + wit + `,"importance":9,"persist":true}`
	}
	both := `["Mira","Odo"]`
	for name, tc := range map[string]struct {
		events string
		want   string
	}{
		"accepted":             {event("Mira locked her tools away from Odo.", both, both), "Mira locked her tools away from Odo."},
		"names one only":       {event("Mira locked her tools away.", both, both), ""},
		"one listed actor":     {event("Mira locked her tools away from Odo.", `["Mira"]`, both), ""},
		"one listed witness":   {event("Mira locked her tools away from Odo.", both, `["Mira"]`), ""},
		"the player":           {event("Mira told Aria that Odo lied.", both, both), ""},
		"an excluded NPC":      {event("Mira asked Bea to watch Odo.", both, both), ""},
		"an unlisted stranger": {event("Mira and Odo argued.", `["Mira","Odo","a guard"]`, both), ""},
		"the incident again":   {event("odo broke his promise to mira.", both, both), ""},
		"the culprit acts":     {event("Odo gave Mira the night off.", both, both), ""},
		"first usable wins": {event("Mira asked Bea to watch Odo.", both, both) + "," +
			event("Mira counted Odo's coins twice.", both, both) + "," + event("Mira forgave Odo.", both, both), "Mira counted Odo's coins twice."},
	} {
		answer := `{"cause":"Odo","trust":"hurt","events":[` + tc.events + `],"moves":[{"name":"Odo","to":"Docks"}],"rumour":{"text":"Rumour: Odo is a thief."}}`
		m, err := ParseMeanwhile(answer, socialInput())
		if err != nil || len(m.Moves) != 0 || m.Rumour != nil {
			t.Fatalf("%s: %+v %v", name, m, err)
		}
		got := ""
		if len(m.Events) > 0 {
			got = m.Events[0].Text
			e := m.Events[0]
			if len(m.Events) != 1 || strings.Join(e.Characters, ",") != "Mira,Odo" || strings.Join(e.Witnesses, ",") != "Mira,Odo" || e.Importance != 5 || e.Persist {
				t.Errorf("%s: event = %+v", name, m.Events)
			}
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

// Without a usable cause nobody can tell who was wronged, so nothing happens.
func TestParseMeanwhileSocialCause(t *testing.T) {
	for cause, want := range map[string]int{`"cause":"Odo",`: 1, `"cause":" odo ",`: 1, `"cause":"Mira",`: 0, `"cause":"Bea",`: 0, `"cause":null,`: 0, ``: 0} {
		answer := `{` + cause + `"events":[{"text":"After closing, Mira counted Odo's coins twice.","characters":["Mira","Odo"],"witnesses":["Mira","Odo"],"importance":3,"persist":false}],"moves":[]}`
		if m, err := ParseMeanwhile(answer, socialInput()); err != nil || len(m.Events) != want {
			t.Errorf("%s: %+v %v", cause, m, err)
		}
	}
}

// The ordinary request invites company only where permits could keep it.
func TestBuildMeanwhileCompany(t *testing.T) {
	const among, same, alone = "conversations among themselves", "conversations between people at the same place", "each event involves and names only one of them"
	for name, tc := range map[string]struct {
		where []string
		want  string
	}{
		"together":    {[]string{"Market", "Market"}, among},
		"some":        {[]string{"Market", "Market", "Docks"}, same},
		"pair and ?":  {[]string{"Market", "Market", ""}, same},
		"apart":       {[]string{"Market", "Docks"}, alone},
		"unknown":     {[]string{"", ""}, alone},
		"one unknown": {[]string{"Market", ""}, alone},
		"single":      {[]string{"Market"}, ""},
	} {
		in := MeanwhileInput{PlayerName: "Aria"}
		for i, w := range tc.where {
			in.Characters = append(in.Characters, Offstage{Name: []string{"Mira", "Odo", "Bea"}[i], Where: w})
		}
		msgs, _ := BuildMeanwhile(in)
		for _, line := range []string{among, same, alone} {
			if strings.Contains(msgs[0].Content, line) != (line == tc.want) {
				t.Errorf("%s: %q present=%t\n%s", name, line, line != tc.want, msgs[0].Content)
			}
		}
	}
}
