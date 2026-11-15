package prompt

import (
	"fmt"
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
	for _, want := range []string{
		`char ::= char0 | char1 | char2`,
		`"\"name\":" ws "\"Aria\"" "," ws`,
		`lost0name ::= "\"iron key\"" | "\"12 silver\""`, // Aria may lose only what she carries
		`lost1 ::= "[" ws "]"`,                           // Torvin carries nothing
		`arrivedname ::= "\"Sera\""`, `leftname ::= "\"Torvin\""`,
	} {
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

func TestItemIndex(t *testing.T) {
	inv := []string{"workshop keycard", "peach gummies", "iron key", "bottle of blue glaze", "box of matches"}
	for name, want := range map[string]int{
		"Peach Gummies":   1,
		"the gummy":       1,
		"her keys":        2,
		"bottle of glaze": 3,
		"the matches":     4,
		"key":             2, // a whole word: "keycard" is another thing
		"blouse":          -1,
		"pottery wheel":   -1,
		"":                -1,
	} {
		if got := itemIndex(inv, name); got != want {
			t.Errorf("itemIndex(%q) = %d, want %d", name, got, want)
		}
	}
}

func TestNotAnItem(t *testing.T) {
	for s, want := range map[string]bool{
		"semen": true, "saliva": true, "glaze on hands": true, "blood on her face": true,
		"blue glaze": false, "digital thermometer": false, "letter in her hand": true,
		"ring on a chain": false, "key in the lock": false,
	} {
		if got := notAnItem(s); got != want {
			t.Errorf("notAnItem(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestParseTrackerLostNamesWhatTheyCarry(t *testing.T) {
	in := trackerInput()
	answer := `{"minutes": 0, "characters": [
		{"name": "Aria", "outfit": "shirtless", "gained": ["sweat", "Torvin's ring"], "lost": ["shirt", "the silver"]}]}`
	d, err := ParseTracker(answer, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Characters) != 1 {
		t.Fatalf("characters = %+v", d.Characters)
	}
	a := d.Characters[0]
	if strings.Join(a.Lost, ",") != "the silver" || strings.Join(a.Gained, ",") != "Torvin's ring" {
		t.Errorf("gained %v lost %v", a.Gained, a.Lost)
	}
}

func TestTrackerSeesTheWholeInventory(t *testing.T) {
	in := trackerInput()
	var inv []string
	for i := range 20 {
		inv = append(inv, fmt.Sprintf("item %d", i))
	}
	in.Present[0].Inventory = inv
	msgs, _ := BuildTracker(in)
	if !strings.Contains(msgs[1].Content, "carrying: item 0, item 1,") {
		t.Errorf("the oldest items are hidden:\n%s", msgs[1].Content)
	}
	if b := TrackerBlock(in.Present, "Aria"); !strings.Contains(b, "and 8 more") {
		t.Errorf("story block = %s", b)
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
		"Mira se despide con un gesto y se aleja por el callejón.":   true,
		"Mira deja la copa. Luego salen juntos a la calle.":          true, // salen: Mira, the last named
		"Mira se aleja de la barra y se sienta junto al fuego.":      true, // whole words only: a known misfire, as "walks away"
		"Mira mira hacia la ventana.":                                false,
		"—Ya me voy —dice Mira, y sale de la taberna.":               true,
		"Odo mira a Aria y sale por la puerta.":                      false, // "mira", the verb, is not Mira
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
