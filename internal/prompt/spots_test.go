package prompt

import (
	"strings"
	"testing"
)

func spotsInput() TrackerInput {
	return TrackerInput{
		PlayerName: "Aria",
		Place:      "The Gilded Eel",
		Spots:      []string{"bar", "corner table"},
		Present: []TrackedChar{
			{Name: "Aria", IsPlayer: true, Spot: "bar", Position: "on a stool"},
			{Name: "Odo"},
		},
		New:   []Line{{Name: "Aria", Role: LinePlayer, Content: "I go down to the cellar with Odo."}},
		Kinds: TrackerKinds{Positions: true},
	}
}

func TestTrackerKeepsSpotsOfThePlace(t *testing.T) {
	in := spotsInput()
	msgs, grammar := BuildTracker(in)
	for _, want := range []string{"- spot: which part of The Gilded Eel they are in, one of: bar, corner table."} {
		if !strings.Contains(msgs[0].Content, want) {
			t.Errorf("rules miss %q:\n%s", want, msgs[0].Content)
		}
	}
	for _, want := range []string{"Aria (the user's character) — spot: bar; at: on a stool;", "Odo — spot: unknown; at: unknown;"} {
		if !strings.Contains(msgs[1].Content, want) {
			t.Errorf("state misses %q:\n%s", want, msgs[1].Content)
		}
	}
	if !strings.Contains(grammar, `"\"spot\":" ws strnull "," ws "\"position\":"`) {
		t.Errorf("grammar = %s", grammar)
	}

	// Known spots take the place's spelling; a new one is added, two a pass at most.
	d, err := ParseTracker(`{"characters": [
		{"name": "Aria", "spot": "The Bar.", "position": null},
		{"name": "Odo", "spot": "Cellar", "position": "at the foot of the stairs"}]}`, in)
	if err != nil {
		t.Fatal(err)
	}
	if *d.Characters[0].Spot != "bar" || *d.Characters[1].Spot != "cellar" || len(d.NewSpots) != 1 || d.NewSpots[0] != "cellar" {
		t.Errorf("delta = %+v %+v new %v", d.Characters[0], d.Characters[1], d.NewSpots)
	}
	d, _ = ParseTracker(`{"characters": [
		{"name": "Aria", "spot": "cellar"}, {"name": "Odo", "spot": "back room"}]}`, in)
	if len(d.NewSpots) != 2 {
		t.Errorf("new = %v", d.NewSpots)
	}
	d, _ = ParseTracker(`{"characters": [{"name": "Odo", "spot": "somewhere in the far back of the big room"}]}`, in)
	if len(d.Characters) != 0 || len(d.NewSpots) != 0 {
		t.Errorf("a sentence became a spot: %+v %v", d.Characters, d.NewSpots)
	}

	// No place on the map: no spots at all.
	in.Place = ""
	if msgs, _ := BuildTracker(in); !strings.Contains(msgs[0].Content, "- spot: null.") || strings.Contains(msgs[1].Content, "spot:") {
		t.Errorf("spots without a place:\n%s\n%s", msgs[0].Content, msgs[1].Content)
	}
	if d, _ := ParseTracker(`{"characters": [{"name": "Odo", "spot": "bar"}]}`, in); len(d.Characters) != 0 {
		t.Errorf("spot kept without a place: %+v", d.Characters)
	}
}

func TestStoryPromptShowsSpots(t *testing.T) {
	in := baseInput()
	in.Location = "The Gilded Eel"
	in.Spots = []string{"bar", "hearth"}
	in.Positions = []Position{{Name: "Aria", Spot: "bar", At: "on a stool"}, {Name: "Torvin", Spot: "hearth"}}
	all := joined(Build(in).Messages)
	for _, want := range []string{"Parts of this place: bar, hearth.", "- Aria: bar · on a stool", "- Torvin: hearth"} {
		if !strings.Contains(all, want) {
			t.Errorf("prompt misses %q:\n%s", want, all)
		}
	}
}

func TestExtractionHearsWhoWasApart(t *testing.T) {
	in := ExtractInput{PlayerName: "Aria", Present: []string{"Aria", "Odo", "Mira"},
		Window: []Line{{Name: "Aria", Role: LinePlayer, Content: "*I murmur to Odo.* Is she trustworthy?"}}}
	in.Where = []WhereWas{{Name: "Aria", Spots: []string{"bar"}}, {Name: "Odo", Spots: []string{"bar"}}}
	msgs, _ := BuildExtract(in)
	if strings.Contains(msgs[0].Content, "Earshot") || strings.Contains(msgs[1].Content, "Where they were") {
		t.Errorf("earshot with everyone together:\n%s", msgs[0].Content)
	}
	in.Where = append(in.Where, WhereWas{Name: "Mira", Spots: []string{"corner table"}})
	msgs, _ = BuildExtract(in)
	if !strings.Contains(msgs[0].Content, "- Earshot:") || !strings.Contains(msgs[1].Content, "Where they were in the place: Aria: bar; Odo: bar; Mira: corner table") {
		t.Errorf("no earshot:\n%s\n%s", msgs[0].Content, msgs[1].Content)
	}
	if strings.Contains(msgs[0].Content, "\n\n") {
		t.Errorf("blank rule line:\n%s", msgs[0].Content)
	}

	// Talk about Mira out of her earshot stays hers not to know; at the same table she hears it.
	answer := `{"events": [{"text": "Aria asked Odo whether Mira could be trusted.", "kind": "dialogue", "importance": 5,
		"persist": false, "characters": ["Odo"], "witnesses": ["Aria", "Odo"], "keywords": []}]}`
	x, _ := ParseExtract(answer, in)
	if containsFold(x.Events[0].Witnesses, "Mira") {
		t.Errorf("mira overheard from across the room: %v", x.Events[0].Witnesses)
	}
	// A quiet event is heard only where it happened, whoever the model listed.
	if _, g := BuildExtract(in); !strings.Contains(g, `"\"quiet\":" ws bool "," ws "\"at\":" ws at`) || !strings.Contains(g, `at ::= "\"bar\"" | "\"corner table\""`) {
		t.Errorf("grammar = %s", g)
	}
	quiet := `{"events": [{"text": "Aria murmured a question to Odo.", "kind": "dialogue", "importance": 5, "persist": false,
		"characters": ["Odo"], "quiet": true, "at": "the bar", "witnesses": [], "keywords": []},
		{"text": "Mira raised her mug to the room.", "kind": "action", "importance": 2, "persist": false,
		"characters": ["Mira"], "quiet": false, "at": "corner table", "witnesses": [], "keywords": []}]}`
	x, _ = ParseExtract(quiet, in)
	if strings.Join(x.Events[0].Witnesses, ",") != "Aria,Odo" || len(x.Events[1].Witnesses) != 0 {
		t.Errorf("witnesses = %v / %v", x.Events[0].Witnesses, x.Events[1].Witnesses)
	}

	in.Where[2].Spots = []string{"bar"}
	x, _ = ParseExtract(answer, in)
	if !containsFold(x.Events[0].Witnesses, "Mira") {
		t.Errorf("mira, beside them, missed it: %v", x.Events[0].Witnesses)
	}
	// Everyone together: the grammar asks nothing about earshot.
	if _, g := BuildExtract(in); strings.Contains(g, "quiet") || strings.Contains(g, "\n\n") {
		t.Errorf("earshot asked with everyone together: %s", g)
	}
}

func TestWaysOnHaveDirectionsAndAbsentCastIsNamed(t *testing.T) {
	in := baseInput()
	in.Location = "Gilded Eel"
	in.Now = "Day 1, 08:00"
	in.Exits = []Exit{{Name: "Market", Took: "10 minutes", Dir: "north"}, {Name: "Docks", Took: "5 minutes"}}
	in.NotHere = []string{"Sera", "Brann"}
	all := joined(Build(in).Messages)
	for _, want := range []string{"Ways on from here: Market (north, 10 minutes), Docks (5 minutes).", "Not here: Sera, Brann" + NotHereNote} {
		if !strings.Contains(all, want) {
			t.Errorf("prompt misses %q:\n%s", want, all)
		}
	}
}
