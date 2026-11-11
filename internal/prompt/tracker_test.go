package prompt

import (
	"strings"
	"testing"
)

func trackerInput() TrackerInput {
	return TrackerInput{
		PlayerName: "Aria",
		Now:        "Day 1, 08:00 (morning)",
		Present: []TrackedChar{
			{Name: "Aria", IsPlayer: true, Inventory: []string{"iron key", "12 silver"}},
			{Name: "Torvin", Mood: "gruff", Relation: "wary stranger", Closeness: -1},
		},
		Absent: []string{"Sera"},
		New:    []Line{{Name: "Aria", Role: LinePlayer, Content: "I hand him the key."}},
		Kinds:  TrackerKinds{Time: true, Wardrobe: true, Relations: true, Presence: true},
	}
}

func TestBuildTrackerShowsStateAndPinsNames(t *testing.T) {
	msgs, grammar := BuildTracker(trackerInput())
	user := msgs[1].Content
	for _, want := range []string{
		"Aria (the user's character) — wearing: unknown; carrying: iron key, 12 silver",
		"Torvin — mood: gruff; toward Aria: wary stranger (closeness -1/10)",
		"Cast not in the scene: Sera",
		"NEW lines:\nAria: I hand him the key.",
	} {
		if !strings.Contains(user, want) {
			t.Errorf("missing %q in:\n%s", want, user)
		}
	}
	for _, want := range []string{`pname ::= "\"Aria\"" | "\"Torvin\""`, `arrivedname ::= "\"Sera\""`, `leftname ::= "\"Torvin\""`} {
		if !strings.Contains(grammar, want) {
			t.Errorf("grammar missing %q:\n%s", want, grammar)
		}
	}
}

func TestParseTrackerValidatesAndClamps(t *testing.T) {
	in := trackerInput()
	in.New = append(in.New, Line{Name: "Torvin", Role: LineCharacter, Content: "Torvin pockets it and goes out the back."})
	answer := "Sure! ```json\n" + `{"minutes": 99999, "characters": [
		{"name": "aria", "outfit": null, "gained": [], "lost": ["the key"], "mood": "null", "relation": "friend", "closeness": 2},
		{"name": "Torvin", "outfit": "leather apron", "gained": ["iron key", "Iron Key"], "lost": [], "mood": "pleased", "relation": "grudging ally", "closeness": 5},
		{"name": "Ghost", "mood": "spooky"},
		{"name": "Torvin", "mood": "twice"}],
		"arrived": ["Sera", "Nobody"], "left": ["Aria", "Torvin"]}` + "\n```"
	d, err := ParseTracker(answer, in)
	if err != nil {
		t.Fatal(err)
	}
	if d.Minutes != MaxTrackerMinutes {
		t.Errorf("minutes = %d", d.Minutes)
	}
	if len(d.Characters) != 2 {
		t.Fatalf("characters = %+v", d.Characters)
	}
	aria, torvin := d.Characters[0], d.Characters[1]
	if aria.Name != "Aria" || aria.Mood != nil || aria.Relation != nil || aria.Closeness != 0 || len(aria.Lost) != 1 {
		t.Errorf("player delta = %+v (the player has no relation to themselves)", aria)
	}
	if *torvin.Outfit != "leather apron" || len(torvin.Gained) != 1 || torvin.Closeness != 2 || *torvin.Relation != "grudging ally" {
		t.Errorf("torvin delta = %+v", torvin)
	}
	if len(d.Arrived) != 1 || d.Arrived[0] != "Sera" || len(d.Left) != 1 || d.Left[0] != "Torvin" {
		t.Errorf("arrived %v left %v", d.Arrived, d.Left)
	}

	// Disabled kinds are dropped whatever the model says.
	in.Kinds = TrackerKinds{Wardrobe: true}
	d, _ = ParseTracker(answer, in)
	if d.Minutes != 0 || len(d.Arrived) != 0 || d.Characters[1].Mood != nil {
		t.Errorf("disabled kinds leaked: %+v", d)
	}

	// A truncated answer keeps what it had.
	d, err = ParseTracker(`{"minutes": 5, "characters": [{"name": "Torvin", "mood": "tired"}, {"name": "Ar`, trackerInput())
	if err != nil || d.Minutes != 5 || len(d.Characters) != 1 {
		t.Errorf("truncated: %+v %v", d, err)
	}
	if _, err := ParseTracker("no json here", in); err == nil {
		t.Error("prose accepted")
	}
}

func TestApplyItems(t *testing.T) {
	got := ApplyItems([]string{"iron key", "12 silver", "map"}, []string{"Dagger", "map"}, []string{"the key", "MAP"})
	if strings.Join(got, ",") != "12 silver,Dagger,map" {
		t.Errorf("items = %v", got)
	}
}

func TestTrackerBlock(t *testing.T) {
	got := TrackerBlock([]TrackedChar{
		{Name: "Aria", IsPlayer: true, Outfit: "travel leathers"},
		{Name: "Sera"},
		{Name: "Torvin", Mood: "gruff", Closeness: 3, Inventory: []string{"hammer"}},
	}, "Aria")
	want := "Aria — wearing: travel leathers\nTorvin — mood: gruff; toward Aria: no set view (closeness +3/10); carrying: hammer"
	if got != want {
		t.Errorf("block =\n%s\nwant\n%s", got, want)
	}
}

func TestDepartureShownFollowsTheLastNamed(t *testing.T) {
	cast := []string{"Aria", "Mira", "Odo Brannick"}
	for text, want := range map[string]bool{
		"Mira bows. Then she hurries away down the street.":          true,
		"Mira bows. Odo grunts. She hurries away down the street.":   false, // "she" is Odo's sentence's
		"Mira bows.\nShe hurries away down the street.":              false, // a new paragraph names nobody
		"Mira turns away and studies the fire.":                      false,
		"\"Go back to the bar and talk to Odo.\" Mira sips her tea.": false,
		"Odo passes Mira a cup and she makes her way to the door.":   true, // she: the last named is Mira
		"Mira glances at Odo Brannick. He heads out into the rain.":  false,
	} {
		lines := []Line{{Name: "Narrator", Role: LineNarrator, Content: text}}
		if got := departureShown(lines, "Mira", cast); got != want {
			t.Errorf("departureShown(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestParseTrackerPlacedAbsentArrives(t *testing.T) {
	in := trackerInput()
	in.Kinds.Positions = true
	in.New = []Line{{Name: "Narrator", Role: LineNarrator, Content: "Behind the curtain, Sera is crouched against the wall."}}
	d, err := ParseTracker(`{"arrived":[],"left":[],"characters":[{"name":"Sera","position":"crouched behind the curtain","mood":"scared"}]}`, in)
	if err != nil || len(d.Arrived) != 1 || d.Arrived[0] != "Sera" || len(d.Characters) != 1 {
		t.Fatalf("placed and named: %+v %v", d, err)
	}
	// Placed but never named in the new lines: the model is guessing, so nobody arrives.
	in.New = []Line{{Name: "Torvin", Role: LineCharacter, Content: "Torvin wipes the counter."}}
	if d, _ := ParseTracker(`{"arrived":[],"left":[],"characters":[{"name":"Sera","position":"at the bar"}]}`, in); len(d.Arrived) != 0 || len(d.Characters) != 0 {
		t.Fatalf("placed, not named: %+v", d)
	}
	// A mood alone says nothing about where they are.
	in.New = []Line{{Name: "Torvin", Role: LineCharacter, Content: "Sera will be furious."}}
	if d, _ := ParseTracker(`{"arrived":[],"left":[],"characters":[{"name":"Sera","mood":"furious"}]}`, in); len(d.Arrived) != 0 {
		t.Fatalf("mood only: %+v", d)
	}
}
