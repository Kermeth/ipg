package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ipg/internal/store"
)

func loc(id, name, in string) store.Location {
	return store.Location{ID: id, Name: name, ParentID: in}
}

func TestLabelledTellsKitchensApart(t *testing.T) {
	locs := []store.Location{
		loc("c", "Durnhal", ""), loc("a1", "Apartment", "c"), loc("v", "Vale", ""), loc("a2", "Apartment", "v"),
		loc("k1", "Kitchen", "a1"), loc("k2", "Kitchen", "a2"), loc("k3", "kitchen", ""), loc("t", "Tavern", "c"),
		loc("d1", "Docks", ""), loc("d2", "DOCKS", ""),
	}
	got := map[string]string{}
	for _, l := range labelled(locs) {
		got[l.ID] = l.Name
	}
	want := map[string]string{"c": "Durnhal", "a1": "Apartment (Durnhal)", "v": "Vale", "a2": "Apartment (Vale)",
		"k1": "Kitchen (Apartment, Durnhal)", "k2": "Kitchen (Apartment, Vale)", "k3": "kitchen", "t": "Tavern",
		"d1": "Docks", "d2": "DOCKS"}
	for id, n := range want {
		if got[id] != n {
			t.Errorf("%s = %q, want %q", id, got[id], n)
		}
	}
	if locs[4].Name != "Kitchen" {
		t.Error("the stored places were changed")
	}
	for _, c := range [][3]string{{"kitchen (apartment, vale)", "", "k2"}, {"Kitchen", "a1", "k3"}, {"Apartment", "t", "a1"},
		{"Apartment", "v", "a2"}, {"Tavern", "", "t"}, {"Attic", "", ""}} {
		if l, _ := findPlace(locs, c[0], c[1]); l.ID != c[2] {
			t.Errorf("findPlace(%q from %q) = %q, want %q", c[0], c[1], l.ID, c[2])
		}
	}
}

// bigCity is a city of 40 buildings, each with a kitchen, and a village an hour away.
func bigCity(t *testing.T, f *chatFixture) (city, village store.Location, buildings, kitchens []store.Location) {
	t.Helper()
	add := func(in, name string) store.Location {
		l, err := f.st.CreateLocationIn(f.ctx, f.world.ID, in, name, "All about "+name+".", 0, 0, "", "")
		must(t, err)
		return l
	}
	city, village = add("", "Durnhal"), add("", "Vale")
	must(t, f.st.Connect(f.ctx, f.world.ID, city.ID, village.ID, 60))
	for i := range 40 {
		b := add(city.ID, fmt.Sprintf("House %02d", i))
		k := add(b.ID, "Kitchen")
		must(t, f.st.Connect(f.ctx, f.world.ID, city.ID, b.ID, 1+i))
		must(t, f.st.Connect(f.ctx, f.world.ID, b.ID, k.ID, 1))
		buildings, kitchens = append(buildings, b), append(kitchens, k)
	}
	return
}

func TestPromptsStaySmallInABigCity(t *testing.T) {
	f := newChatFixture(t)
	city, _, _, kitchens := bigCity(t, f)
	_, err := f.chat.Travel(f.ctx, f.world.ID, city.ID, nil)
	must(t, err)
	f.model.replies = []string{"The city wakes."}
	_, err = f.chat.Send(f.ctx, f.world.ID, "Hello.", NarratorID)
	must(t, err)
	sc, err := f.chat.load(f.ctx, f.world.ID)
	must(t, err)
	if len(sc.exits) != maxExits || sc.exits[0].Name != "House 00" || sc.exits[0].Dir != "inside it" {
		t.Errorf("exits = %+v", sc.exits)
	}
	in, err := f.chat.sceneCardsInput(f.ctx, sc, "a quiet evening in Vale")
	must(t, err)
	names := []string{}
	for _, p := range in.Places {
		names = append(names, p.Name)
	}
	if len(names) != maxListedPlaces || !slices.Contains(names, "Vale") || !slices.Contains(names, "Durnhal") {
		t.Errorf("%d places: %v", len(names), names)
	}
	// Moving on to a kitchen: named with what it is in, one way out, and the right one of forty.
	f.model.replies = []string{"Night falls.", "Night falls."}
	_, err = f.chat.NewScene(f.ctx, f.world.ID, SceneChoice{Place: "Kitchen (House 07)", Pitch: "Supper."})
	must(t, err)
	sc, err = f.chat.load(f.ctx, f.world.ID)
	must(t, err)
	if sc.open.LocationID != kitchens[7].ID {
		t.Error("the wrong kitchen")
	}
	if sc.here != "Kitchen (House 07)" || !slices.Equal(sc.inside, []string{"House 07", "Durnhal"}) {
		t.Errorf("here = %q in %v", sc.here, sc.inside)
	}
	if len(sc.exits) != 1 || sc.exits[0].Dir != "the way out" {
		t.Errorf("exits = %+v", sc.exits)
	}
	f.model.requests = nil
	f.model.replies = []string{"Steam rises."}
	_, err = f.chat.Send(f.ctx, f.world.ID, "I look around.", NarratorID)
	must(t, err)
	sent := ""
	for _, r := range f.model.requests {
		for _, m := range r["messages"].([]any) {
			sent += fmt.Sprint(m.(map[string]any)["content"]) + "\n"
		}
	}
	for _, want := range []string{"Current location: Kitchen, in House 07, in Durnhal", "About House 07, which it is in: All about House 07."} {
		if !strings.Contains(sent, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
}

func TestSpotsAreKeptFromPlacesAroundOnly(t *testing.T) {
	locs := []store.Location{loc("c", "City", ""), loc("a", "Apartment", "c"), loc("k", "Kitchen", "a"), loc("t", "Tavern", "c"), loc("v", "Vale", "")}
	got := aroundPlace(locs, "t")
	if !slices.Equal(got, []string{"City", "Apartment", "Vale"}) {
		t.Errorf("around the tavern: %v", got)
	}
}

// Two kitchens in one meanwhile pass: each name goes to its own.
func TestMeanwhileMovesToTheRightKitchen(t *testing.T) {
	f, ids, mira, _ := meanwhileFixture(t)
	var kitchens []string
	for _, in := range []string{"Market", "Tower"} {
		l, err := f.st.CreateLocationIn(f.ctx, f.world.ID, ids[in], "Kitchen", "", 0, 0, "", "")
		must(t, err)
		kitchens = append(kitchens, l.ID)
	}
	f.model.picks = []string{`{"events":[],"moves":[{"name":"Mira","to":"Kitchen (Tower)"}]}`}
	_, err := f.chat.meanwhile(f.ctx, f.world.ID)
	must(t, err)
	who, err := f.st.Character(f.ctx, mira.ID)
	must(t, err)
	if who.LocationID != kitchens[1] {
		t.Errorf("Mira is at %q, kitchens %v", who.LocationID, kitchens)
	}
}
