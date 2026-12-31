package prompt

import (
	"strings"
	"testing"
)

func sceneInput() SceneCardsInput {
	return SceneCardsInput{
		WorldName: "Aden", PlayerName: "Kael", Hint: "a week later", Now: "Day 1, 20:00 (evening)", Clock: 20 * 60, Here: "Giran",
		Places: []ScenePlace{{Name: "Dion", Minutes: 120}, {Name: "Giran", Minutes: 0}, {Name: "Gludio", Minutes: -1}},
		Cast: []OpeningChar{
			{Name: "Rin", Core: "a sharp-tongued mage", Where: "here"},
			{Name: "Alise", Core: "a scarred knight", Where: "here"},
			{Name: "Mira", Where: "Dion"},
		},
		Threads: []string{"a blacksmith's furnace burns with blue fire"},
		Recent:  []string{"Rin: \"Move it.\"", "Narrator: The forge door glows."},
	}
}

func TestSceneCardsPromptCarriesTheStory(t *testing.T) {
	msgs, grammar := BuildSceneCards(sceneInput())
	all := msgs[0].Content + msgs[1].Content
	for _, want := range []string{"follow", "character", "complication", "a week later", "Giran (here)",
		"Dion (120 minutes away)", "Rin (a sharp-tongued mage), here now", "Mira, at Dion", "blue fire", "The forge door glows"} {
		if !strings.Contains(all, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	for _, want := range []string{`"\"Giran\""`, `"\"Rin\""`, `card "," ws card "," ws card`} {
		if !strings.Contains(grammar, want) {
			t.Errorf("grammar lacks %s:\n%s", want, grammar)
		}
	}
	// Here comes first among the places.
	if strings.Index(grammar, `"\"Giran\""`) > strings.Index(grammar, `"\"Dion\""`) {
		t.Error("here is not the first place")
	}
}

func TestParseSceneCardsKeepsOnlyWhatTheWorldHas(t *testing.T) {
	in := sceneInput()
	answer := `{"cards": [
	 {"emoji": "🌅", "title": "**The Morning After**", "pitch": "Dawn over the harbour.", "place": "giran", "hours": 9, "with": ["Rin", "rin", "Nobody"]},
	 {"emoji": "Rin", "title": "Old Scars", "pitch": "Alise sharpens her sword by the fire.", "place": "Atlantis", "hours": 9999, "with": ["Alise", "Rin", "Mira", "Kael"]},
	 {"emoji": "🔥", "title": "Blue Fire", "pitch": "", "place": "Dion", "hours": 2, "with": []},
	 {"emoji": "x", "title": "Fourth", "pitch": "One too many.", "place": "Dion", "hours": 1, "with": []}
	]}`
	got := ParseSceneCards(answer, in)
	if len(got) != 2 {
		t.Fatalf("cards = %+v", got)
	}
	a, b := got[0], got[1]
	if a.Direction != "follow" || a.Emoji != "🌅" || a.Title != "The Morning After" || a.Place != "Giran" || a.Hours != 9 || strings.Join(a.With, ",") != "Rin" {
		t.Errorf("first = %+v", a)
	}
	if b.Direction != "character" || b.Emoji != "✨" || b.Place != "Giran" || b.Hours != MaxSceneHours || strings.Join(b.With, ",") != "Alise,Rin,Mira" {
		t.Errorf("second = %+v", b)
	}
}

func TestParseSceneCardsSurvivesBrokenAnswers(t *testing.T) {
	in := sceneInput()
	if got := ParseSceneCards("no idea", in); len(got) != 0 {
		t.Errorf("nonsense = %+v", got)
	}
	// Cut off mid-way: the cards that closed are kept.
	got := ParseSceneCards(`{"cards": [{"emoji": "🌧", "title": "Rain", "pitch": "It rains on Giran.", "place": "Giran", "hours": 3, "with": []}, {"emoji": "`, in)
	if len(got) != 1 || got[0].Pitch != "It rains on Giran." {
		t.Errorf("truncated = %+v", got)
	}
}

func TestSceneNudge(t *testing.T) {
	n := SceneNudge(SceneOpeningInput{PlayerName: "Kael", Pitch: "Dawn over the harbour.", Elapsed: "9 hours", Place: "Giran",
		Present: []OpeningChar{{Name: "Rin", Core: "a mage"}}})
	for _, want := range []string{"A new scene begins, 9 hours after the last one, at Giran", "Dawn over the harbour.", "Rin (a mage)", "Do not write Kael's"} {
		if !strings.Contains(n, want) {
			t.Errorf("nudge lacks %q: %s", want, n)
		}
	}
	if !strings.Contains(SceneNudge(SceneOpeningInput{PlayerName: "Kael"}), "None of the cast is here") {
		t.Error("an empty scene is not said to be empty")
	}
}

func TestSceneCardsMayBringSomewhereAndSomebodyNew(t *testing.T) {
	in := sceneInput()
	in.Mentioned = []OpeningChar{{Name: "Old Gerd", Core: "the ferryman who owes Kael"}}
	msgs, grammar := BuildSceneCards(in)
	if all := msgs[0].Content + msgs[1].Content; !strings.Contains(all, "Old Gerd: the ferryman who owes Kael") || !strings.Contains(all, "newPlace") {
		t.Errorf("prompt lacks the people with no card or the new place:\n%s", all)
	}
	for _, want := range []string{`newplace ::= "null"`, `newcomers ::= "[" ws newcomer? ws "]"`} {
		if !strings.Contains(grammar, want) {
			t.Errorf("grammar lacks %s:\n%s", want, grammar)
		}
	}
	cards := ParseSceneCards(`{"cards": [
	 {"pitch": "A cave.", "place": "Giran", "newPlace": {"name": "Wolf Cave", "about": "Damp.", "near": "Dion", "minutes": 0}, "hours": 2, "with": [], "newcomers": [{"name": "Rin", "idea": "x"}, {"name": "Tova", "idea": "a hunter"}, {"name": "Bram", "idea": "too many"}]},
	 {"pitch": "Back home.", "place": "Giran", "newPlace": {"name": "dion", "about": "", "near": "", "minutes": 5}, "hours": 0, "with": [], "newcomers": [{"name": "Kael", "idea": "the player"}]},
	 {"pitch": "Nothing new.", "place": "Giran", "newPlace": {"name": "  ", "about": "", "near": "Nowhere", "minutes": 900}, "hours": 0, "with": [], "newcomers": []}]}`, in)
	if len(cards) != 3 {
		t.Fatalf("cards = %+v", cards)
	}
	c := cards[0]
	if c.NewPlace == nil || c.NewPlace.Name != "Wolf Cave" || c.NewPlace.Near != "Dion" || c.NewPlace.Minutes != DefaultNewPlaceMinutes {
		t.Errorf("new place = %+v", c.NewPlace)
	}
	// A newcomer who is one of the cast joins as that person; past the cap, nobody more.
	if strings.Join(c.With, ",") != "Rin" || len(c.Newcomers) != 1 || c.Newcomers[0].Name != "Tova" {
		t.Errorf("with %v, newcomers %+v", c.With, c.Newcomers)
	}
	// A "new" place the map has is that place; the player is never a newcomer.
	if c := cards[1]; c.NewPlace != nil || c.Place != "Dion" || len(c.Newcomers) != 0 {
		t.Errorf("known place card = %+v", c)
	}
	if c := cards[2]; c.NewPlace != nil || c.Place != "Giran" {
		t.Errorf("nameless place card = %+v", c)
	}
}

func TestSceneCardsMayBringARoom(t *testing.T) {
	in := sceneInput()
	in.Places = append(in.Places, ScenePlace{Name: "Cellar", Minutes: 121, Inside: "Dion"})
	msgs, _ := BuildSceneCards(in)
	if !strings.Contains(msgs[1].Content, "Cellar (121 minutes away, inside Dion)") {
		t.Errorf("places:\n%s", msgs[1].Content)
	}
	cards := ParseSceneCards(`{"cards": [
	 {"pitch": "Down.", "newPlace": {"name": "Cellar", "about": "", "inside": "giran", "near": "Giran", "minutes": 0}, "hours": 0},
	 {"pitch": "There.", "newPlace": {"name": "cellar", "about": "", "inside": "Dion", "near": "Dion", "minutes": 2}, "hours": 0},
	 {"pitch": "Off.", "newPlace": {"name": "Attic", "about": "", "inside": "Atlantis", "near": "Dion", "minutes": 2}, "hours": 0}]}`, in)
	if len(cards) != 3 {
		t.Fatalf("cards = %+v", cards)
	}
	// Another house's cellar is another cellar; the same house's is the one there is.
	if np := cards[0].NewPlace; np == nil || np.Inside != "Giran" || np.Minutes != DefaultInsideMinutes {
		t.Errorf("second cellar = %+v", np)
	}
	if cards[1].NewPlace != nil || cards[1].Place != "Cellar" {
		t.Errorf("known cellar = %+v", cards[1])
	}
	if np := cards[2].NewPlace; np == nil || np.Inside != "" || np.Near != "Dion" {
		t.Errorf("inside nowhere = %+v", np)
	}
}

func TestAWishNamesTheWholeAndThePart(t *testing.T) {
	in := SceneCardsInput{PlayerName: "Kael", Here: "Gilded Eel", Places: []ScenePlace{
		{Name: "Gilded Eel"}, {Name: "Kitchen", Minutes: 1, Inside: "Gilded Eel"}, {Name: "The Manor", Minutes: 30}}}
	for _, x := range []struct{ where, inside, name, in, place string }{
		{"Gilded Eel's cellar", "", "Cellar", "Gilded Eel", ""},
		{"cramped attic room upstairs at the Gilded Eel", "Gilded Eel", "Cramped Attic Room Upstairs", "Gilded Eel", ""},
		{"the kitchen of the Manor", "", "Kitchen", "The Manor", ""},
		{"kitchen", "The Manor", "Kitchen", "The Manor", ""},
		{"the kitchen", "Gilded Eel", "", "", "Kitchen"},
		{"the kitchen", "", "", "", "Kitchen"},
		{"the old mill north of the Manor", "", "Old Mill North of the Manor", "", ""},
		{"the Manor", "Gilded Eel", "", "", "The Manor"},
	} {
		card, ok := ParseSceneWish(`{"where": "`+x.where+`", "inside": "`+x.inside+`", "near": "Gilded Eel", "minutes": 5, "with": []}`, in)
		if !ok {
			t.Fatal("unread")
		}
		if x.name == "" {
			if card.NewPlace != nil || card.Place != x.place {
				t.Errorf("%q in %q: %+v at %q", x.where, x.inside, card.NewPlace, card.Place)
			}
			continue
		}
		if np := card.NewPlace; np == nil || !strings.EqualFold(np.Name, x.name) || np.Inside != x.in {
			t.Errorf("%q in %q: %+v at %q", x.where, x.inside, np, card.Place)
		}
	}
}

func TestAWishInSpanish(t *testing.T) {
	in := SceneCardsInput{PlayerName: "Kael", Here: "Cocina (Apartamento)",
		Recent: []string{"La lluvia cae sobre los tejados y ella mira por la ventana, pero no dice nada de lo que pasó en el puerto con los otros."},
		Places: []ScenePlace{
			{Name: "Cocina (Apartamento)", Inside: "Apartamento"}, {Name: "Cocina (El Ancla Oxidada)", Inside: "El Ancla Oxidada"},
			{Name: "El Ancla Oxidada", Inside: "Durnhal"}, {Name: "Apartamento", Inside: "Durnhal"}, {Name: "Durnhal"}, {Name: "Dion"}}}
	here := "Cocina (Apartamento)"
	for _, x := range []struct{ where, inside, place, name, in string }{
		{"aquí", "Durnhal", here, "", ""},
		{"Aquí mismo.", "", here, "", ""},
		{"el mismo lugar", "", here, "", ""},
		{"donde estamos", "", here, "", ""},
		{"en la cocina", "", here, "", ""},
		{"La cocina", "Durnhal", here, "", ""},
		{"la cocina", "Dion", "", "Cocina", "Dion"},
		{"en el Ancla", "", "El Ancla Oxidada", "", ""},
		{"de vuelta en el Ancla Oxidada", "", "El Ancla Oxidada", "", ""},
		{"a Dion", "", "Dion", "", ""},
		{"la bodega del Ancla Oxidada", "", "", "Bodega", "El Ancla Oxidada"},
		{"el mercado de Dion", "", "", "Mercado", "Dion"},
		{"una habitación en el Ancla Oxidada", "", "", "Habitación", "El Ancla Oxidada"},
		{"al norte de Dion", "", "", "Norte de Dion", ""},
		{"el camino que sale de Dion", "", "", "Camino que sale de Dion", ""},
		{"en el viejo molino", "", "", "Viejo molino", ""},
		{"El Paso", "", "", "El Paso", ""},
	} {
		card, ok := ParseSceneWish(`{"where": "`+x.where+`", "inside": "`+x.inside+`", "near": "", "minutes": 5, "with": []}`, in)
		if !ok {
			t.Fatal("unread")
		}
		np := card.NewPlace
		if x.name == "" {
			if np != nil || card.Place != x.place {
				t.Errorf("%q in %q: %+v at %q", x.where, x.inside, np, card.Place)
			}
		} else if np == nil || np.Name != x.name || np.Inside != x.in {
			t.Errorf("%q in %q: %+v at %q", x.where, x.inside, np, card.Place)
		}
	}
}

func TestAWishKnowsWhatHoldsWhat(t *testing.T) {
	in := SceneCardsInput{PlayerName: "Kael", Here: "Kitchen (Apartment)", Places: []ScenePlace{
		{Name: "Kitchen (Apartment)", Inside: "Apartment"}, {Name: "Kitchen (The Rusty Anchor)", Inside: "The Rusty Anchor"},
		{Name: "The Rusty Anchor", Inside: "Durnhal"}, {Name: "Apartment", Inside: "Durnhal"}, {Name: "Durnhal"}, {Name: "Dion"}}}
	for _, x := range []struct{ where, inside, place, name, in string }{
		// An outer holder is no reason for a second one, and here is no name.
		{"here", "Durnhal", "Kitchen (Apartment)", "", ""},
		{"", "Dion", "Kitchen (Apartment)", "", ""},
		{"the kitchen", "Durnhal", "Kitchen (Apartment)", "", ""},
		{"the kitchen", "Dion", "", "Kitchen", "Dion"},
		// What holds a room is not its name.
		{"at the Anchor", "", "The Rusty Anchor", "", ""},
		{"Kitchen (The Rusty Anchor)", "", "Kitchen (The Rusty Anchor)", "", ""},
		// By a place, or named for it, is not in it.
		{"the road out of Dion", "", "", "Road Out of Dion", ""},
		{"Dion's Rest", "", "", "Dion's Rest", ""},
		{"Dion's Rest", "Dion", "", "Rest", "Dion"},
		{"Dion's Market", "", "", "Market", "Dion"},
	} {
		card, ok := ParseSceneWish(`{"where": "`+x.where+`", "inside": "`+x.inside+`", "near": "", "minutes": 5, "with": []}`, in)
		if !ok {
			t.Fatal("unread")
		}
		np := card.NewPlace
		if x.name == "" {
			if np != nil || card.Place != x.place {
				t.Errorf("%q in %q: %+v at %q", x.where, x.inside, np, card.Place)
			}
		} else if np == nil || !strings.EqualFold(np.Name, x.name) || np.Inside != x.in {
			t.Errorf("%q in %q: %+v at %q", x.where, x.inside, np, card.Place)
		}
	}
}

func TestResolveWhere(t *testing.T) {
	in := sceneInput()
	in.Places = append(in.Places, ScenePlace{Name: "The Rusty Anchor", Minutes: 10})
	for _, c := range []struct{ where, place, name, near string }{
		{"", "Giran", "", ""},
		{"here", "Giran", "", ""},
		{"the same place", "Giran", "", ""},
		{"Dion", "Dion", "", ""},
		{"back to dion", "Dion", "", ""},
		{"the Rusty Anchor", "The Rusty Anchor", "", ""},
		{"the Anchor", "The Rusty Anchor", "", ""},
		{"the old lighthouse", "", "Old Lighthouse", ""},
		{"Mira's house", "", "Mira's house", ""},
		{"the docks of Giran", "", "Docks of Giran", "Giran"},
		{"Ysolde's Rest", "", "Ysolde's Rest", ""},
	} {
		place, name, near := resolveWhere(c.where, in)
		if place != c.place || name != c.name || near != c.near {
			t.Errorf("resolveWhere(%q) = %q, %q, %q; want %q, %q, %q", c.where, place, name, near, c.place, c.name, c.near)
		}
	}
}

func TestSceneFactsCarryTheWays(t *testing.T) {
	in := sceneInput()
	in.Ways = []SceneWay{{From: "Dion", To: "Gludio", Minutes: 60}, {From: "Giran", To: "Dion", Minutes: 120, Dir: "north"}}
	msgs, grammar := BuildSceneCards(in)
	want := "Ways between them: Giran – Dion, 120 minutes (Dion lies north); Dion – Gludio, 60 minutes"
	if !strings.Contains(msgs[1].Content, want) {
		t.Errorf("facts lack the ways (here's first):\n%s", msgs[1].Content)
	}
	if !strings.Contains(grammar, `"\"dir\":" ws dir`) {
		t.Errorf("card grammar has no direction:\n%s", grammar)
	}
	if CompassKey("North East") != "ne" || CompassKey("SW") != "sw" || CompassKey("up") != "" {
		t.Error("CompassKey misreads")
	}
}

func TestParseSceneWish(t *testing.T) {
	in := sceneInput()
	in.Hint = "we head to the Drowned Chapel with Mira and meet two pilgrims"
	msgs, grammar := BuildSceneWish(in)
	if !strings.Contains(msgs[1].Content, "The player's wish for the next scene: we head to the Drowned Chapel") {
		t.Errorf("prompt lacks the wish:\n%s", msgs[1].Content)
	}
	if !strings.Contains(grammar, `( newcomer ( "," ws newcomer ){0,1} )?`) || !strings.Contains(grammar, `{0,3}`) {
		t.Errorf("grammar caps:\n%s", grammar)
	}
	card, ok := ParseSceneWish(`{"place": "Giran", "newPlace": {"name": "Drowned Chapel", "about": "Half under the lake.", "near": "Giran", "minutes": 45},
	 "with": ["Mira", "Nobody"], "newcomers": [{"name": "Sister Ysolde", "idea": "a pilgrim"}, {"name": "Brother Anselm", "idea": "another"}]}`, in)
	if !ok || card.Pitch != in.Hint || card.NewPlace == nil || card.NewPlace.Name != "Drowned Chapel" || card.NewPlace.Minutes != 45 ||
		strings.Join(card.With, ",") != "Mira" || len(card.Newcomers) != 2 {
		t.Errorf("wish = %+v (%v)", card, ok)
	}
	// The answer copies where from the wish, and Go decides whether it is on the map.
	if !strings.Contains(grammar, `root ::= "{" ws "\"where\":" ws str`) || !strings.Contains(grammar, `"\"north-east\""`) {
		t.Errorf("wish grammar does not start from where:\n%s", grammar)
	}
	card, ok = ParseSceneWish(`{"where": "the Drowned Chapel", "about": "Half under the lake.", "near": "Giran", "dir": "north-east",
	 "minutes": 45, "with": ["Mira"], "newcomers": []}`, in)
	if !ok || card.NewPlace == nil || card.NewPlace.Name != "Drowned Chapel" || card.NewPlace.Near != "Giran" ||
		card.NewPlace.Dir != "ne" || card.NewPlace.Minutes != 45 || card.NewPlace.About != "Half under the lake." {
		t.Errorf("new place from where = %+v (%v)", card.NewPlace, ok)
	}
	// An old-shaped answer (a kept capture) is still read.
	if card, ok := ParseSceneWish(`{"place": "Dion", "newPlace": null, "with": [], "newcomers": []}`, in); !ok || card.Place != "Dion" || card.NewPlace != nil {
		t.Errorf("old-shaped wish = %+v (%v)", card, ok)
	}
	// An unusable answer says so, and keeps the scene where it is.
	if card, ok := ParseSceneWish("I cannot do that.", in); ok || card.Place != "Giran" {
		t.Errorf("broken wish = %+v (%v)", card, ok)
	}
}
