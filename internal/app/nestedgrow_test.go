package app

import (
	"context"
	"testing"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

func TestANewSceneMayOpenInsideAPlace(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	ids := threePlaces(t, f, m)
	id := f.world.ID
	v, err := m.CreateLocation(f.ctx, id, LocationInput{Name: "Kitchen", ParentID: ids["Tavern"]})
	must(t, err)
	kitchen := placeNamed(t, v, "Kitchen").ID
	_, err = f.chat.Travel(f.ctx, id, kitchen, nil)
	must(t, err)

	draw := func(np prompt.NewPlace) (string, store.Location, MapView) {
		t.Helper()
		sc, err := f.chat.load(f.ctx, id)
		must(t, err)
		name, err := f.chat.addScenePlace(f.ctx, sc, np)
		must(t, err)
		v, err := m.View(f.ctx, id)
		must(t, err)
		l, ok := findPlace(v.Locations, name, "")
		if !ok {
			t.Fatalf("no %q", name)
		}
		return name, l, v
	}

	// The market gets a kitchen of its own, told apart by name, with a way in.
	name, l, v := draw(prompt.NewPlace{Name: "Kitchen", Inside: "Market", Near: "Tavern"})
	if name != "Kitchen (Market)" || l.ParentID != ids["Market"] {
		t.Errorf("second kitchen = %q %+v", name, l)
	}
	if w, ok := store.WayBetween(v.Connections, l.ID, ids["Market"]); !ok || w != 1 {
		t.Errorf("way in = %d %v", w, ok)
	}
	if again, l2, _ := draw(prompt.NewPlace{Name: "kitchen", Inside: "Market"}); again != name || l2.ID != l.ID {
		t.Errorf("drawn twice: %q", again)
	}
	// Beside another room it is reached from there, not from outside.
	_, l, v = draw(prompt.NewPlace{Name: "Larder", Inside: "Tavern", Near: "Kitchen (Tavern)", Minutes: 2})
	if _, out := store.WayBetween(v.Connections, l.ID, ids["Tavern"]); out || l.ParentID != ids["Tavern"] {
		t.Errorf("larder = %+v, way out %v", l, out)
	}
	if w, _ := store.WayBetween(v.Connections, l.ID, kitchen); w != 2 {
		t.Errorf("larder to kitchen = %d", w)
	}
	// Inside nothing: near by, on this map; a journey away, out in the world and from the door.
	if _, l, _ = draw(prompt.NewPlace{Name: "Scullery", Minutes: 1}); l.ParentID != ids["Tavern"] {
		t.Errorf("scullery = %+v", l)
	}
	_, l, v = draw(prompt.NewPlace{Name: "Old Mill", Minutes: 90})
	if w, _ := store.WayBetween(v.Connections, l.ID, ids["Tavern"]); l.ParentID != "" || w != 90 {
		t.Errorf("mill = %+v, %d from the tavern", l, w)
	}
}

func TestLorePlacesGrowInsideTheirs(t *testing.T) {
	f := newChatFixture(t)
	ls := NewLoreService(f.chat)
	ms := NewMapService(f.st, f.chat.queue)
	id := f.world.ID
	bv, err := ls.CreateBook(f.ctx, id, "Lineage")
	must(t, err)
	for _, e := range []store.LoreEntry{
		{Title: "Rusty Anchor", Keys: []string{"Rusty Anchor"}, Content: "A tavern in Gludin."},
		{Title: "Anchor Cellar", Keys: []string{"Anchor Cellar"}, Content: "The cellar of the Rusty Anchor."},
		{Title: "Gludin", Keys: []string{"Gludin"}, Content: "A harbour town."},
	} {
		e.LorebookID, e.Enabled, e.WholeWords = bv.Books[0].ID, true, true
		_, err := ls.SaveEntry(f.ctx, id, e)
		must(t, err)
	}
	answer := `{"entries":[
		{"i":0,"place":true,"name":"Rusty Anchor","inside":"Gludin","near":[],"dir":"w"},
		{"i":1,"place":true,"name":"Anchor Cellar","inside":"Rusty Anchor","near":[],"dir":""},
		{"i":2,"place":true,"name":"Gludin","inside":"","near":[],"dir":"w"}]}`
	f.model.picks = []string{answer}
	if n, err := f.chat.readPlaces(f.ctx, id, 1); err != nil || n != 3 {
		t.Fatalf("read %d %v", n, err)
	}
	f.st.SetSetting(f.ctx, mapGrowKey, "0")
	say := func(text string) store.Message {
		t.Helper()
		sc, err := f.chat.load(f.ctx, id)
		must(t, err)
		msg, err := f.st.AppendMessage(f.ctx, store.NewMessage{WorldID: id, SceneID: sc.open.ID, Role: store.RoleNarrator, SpeakerName: "Narrator", Swipes: []string{text}})
		must(t, err)
		return msg
	}
	view := func() MapView {
		t.Helper()
		v, err := ms.View(f.ctx, id)
		must(t, err)
		return v
	}

	// Naming the cellar brings the tavern and the town with it, each on the map of the next.
	msg := say("They met in the Anchor Cellar.")
	added, err := f.chat.growMap(f.ctx, id)
	must(t, err)
	v := view()
	town, inn, cellar := placeNamed(t, v, "Gludin"), placeNamed(t, v, "Rusty Anchor"), placeNamed(t, v, "Anchor Cellar")
	if len(added) != 3 || town.ParentID != "" || inn.ParentID != town.ID || cellar.ParentID != inn.ID || len(v.Connections) != 2 {
		t.Fatalf("grown: %v %+v %+v", added, v.Locations, v.Connections)
	}

	// Taken back together, but not while somebody is inside.
	sam, err := f.st.CreateCharacter(f.ctx, id, store.CharacterFields{Name: "Sam"}, "")
	must(t, err)
	ungrow := func() {
		t.Helper()
		must(t, f.st.Atomic(f.ctx, func(tx *store.Store) error {
			return (&ChatService{st: tx}).ungrow(context.Background(), id, msg, &revisionChanges{})
		}))
	}
	must(t, f.st.SetCharacterLocation(f.ctx, sam.ID, inn.ID))
	ungrow()
	if v = view(); len(v.Locations) != 2 || placeNamed(t, v, "Rusty Anchor").ParentID != town.ID {
		t.Fatalf("with someone in the tavern: %+v", v.Locations)
	}
	must(t, f.st.SetCharacterLocation(f.ctx, sam.ID, ""))
	ungrow()
	if v = view(); len(v.Locations) != 0 {
		t.Fatalf("taken back: %+v", v.Locations)
	}

	// The user takes the tavern off: its cellar is then in the town, and it never returns, not
	// even when the lore is read again.
	_, err = f.chat.drawPlaces(f.ctx, id)
	must(t, err)
	v = view()
	_, err = ms.DeleteLocation(f.ctx, id, placeNamed(t, v, "Anchor Cellar").ID)
	must(t, err)
	_, err = ms.DeleteLocation(f.ctx, id, placeNamed(t, v, "Rusty Anchor").ID)
	must(t, err)
	places, err := f.st.PlaceEntries(f.ctx, id)
	must(t, err)
	for _, p := range places {
		if p.PlaceName == "Anchor Cellar" {
			must(t, f.st.SetMapState(f.ctx, p.ID, ""))
		}
	}
	f.model.picks = []string{answer}
	if _, err := ls.ReadPlacesAgain(f.ctx, id); err != nil {
		t.Fatal(err)
	}
	v = view()
	if len(v.Locations) != 2 || placeNamed(t, v, "Anchor Cellar").ParentID != placeNamed(t, v, "Gludin").ID {
		t.Errorf("without the tavern: %+v", v.Locations)
	}
}

func TestLoreRoomsOfOneName(t *testing.T) {
	f := newChatFixture(t)
	ls := NewLoreService(f.chat)
	ms := NewMapService(f.st, f.chat.queue)
	id := f.world.ID
	f.st.SetSetting(f.ctx, mapGrowKey, "0")
	v, err := ms.CreateLocation(f.ctx, id, LocationInput{Name: "Apartment"})
	must(t, err)
	flat := placeNamed(t, v, "Apartment").ID
	_, err = ms.CreateLocation(f.ctx, id, LocationInput{Name: "Cellar", ParentID: flat})
	must(t, err)
	bv, err := ls.CreateBook(f.ctx, id, "Inns")
	must(t, err)
	for _, e := range []store.LoreEntry{
		{Title: "Gilded Eel", Keys: []string{"Gilded Eel"}, Content: "An inn."},
		{Title: "Cellar", Keys: []string{"Cellar"}, Content: "The cellar of the Gilded Eel."},
		{Title: "Red Lion", Keys: []string{"Red Lion"}, Content: "An inn."},
		{Title: "Cellar", Keys: []string{"Cellar"}, Content: "The cellar of the Red Lion."},
	} {
		e.LorebookID, e.Enabled, e.WholeWords = bv.Books[0].ID, true, true
		_, err := ls.SaveEntry(f.ctx, id, e)
		must(t, err)
	}
	f.model.picks = []string{`{"entries":[
		{"i":0,"place":true,"name":"Gilded Eel","inside":"","near":[],"dir":""},
		{"i":1,"place":true,"name":"Cellar","inside":"Gilded Eel","near":[],"dir":""},
		{"i":2,"place":true,"name":"Red Lion","inside":"","near":[],"dir":""},
		{"i":3,"place":true,"name":"Cellar","inside":"Red Lion","near":[],"dir":""}]}`}
	if n, err := f.chat.readPlaces(f.ctx, id, 1); err != nil || n != 4 {
		t.Fatalf("read %d %v", n, err)
	}
	cellars := func() map[string]string {
		t.Helper()
		locs, err := f.st.Locations(f.ctx, id)
		must(t, err)
		name, out := map[string]string{}, map[string]string{}
		for _, l := range locs {
			name[l.ID] = l.Name
		}
		for _, l := range locs {
			if l.Name == "Cellar" {
				out[name[l.ParentID]] = l.LoreEntryID
			}
		}
		return out
	}

	// Named with its inn, only that one comes; the name alone could be any of them.
	say := func(text string) {
		t.Helper()
		sc, err := f.st.OpenScene(f.ctx, id)
		must(t, err)
		_, err = f.st.AppendMessage(f.ctx, store.NewMessage{WorldID: id, SceneID: sc.ID, Role: store.RoleNarrator, SpeakerName: "Narrator", Swipes: []string{text}})
		must(t, err)
		_, err = f.chat.growMap(f.ctx, id)
		must(t, err)
	}
	say("The cellar is cold.")
	if got := cellars(); len(got) != 1 {
		t.Errorf("a cellar named alone drew %v", got)
	}
	say("They go down to the cellar of the Gilded Eel.")
	if got := cellars(); len(got) != 2 || got["Gilded Eel"] == "" || got["Apartment"] != "" {
		t.Errorf("with its inn: %v", got)
	}
	for range 2 {
		_, err = f.chat.drawPlaces(f.ctx, id)
		must(t, err)
		if got := cellars(); len(got) != 3 || got["Red Lion"] == "" || got["Red Lion"] == got["Gilded Eel"] || got["Apartment"] != "" {
			t.Errorf("all drawn: %v", got)
		}
	}

	// Read again by a model that fails, nothing known is lost.
	f.model.picks = []string{"no answer"}
	if _, err := ls.ReadPlacesAgain(f.ctx, id); err == nil {
		t.Error("a useless answer passed")
	}
	if places, err := f.st.PlaceEntries(f.ctx, id); err != nil || len(places) != 4 {
		t.Errorf("%d places known after a failed reading (%v)", len(places), err)
	}
}
