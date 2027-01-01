package app

import (
	"testing"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

// TestLivePlacesInside asks the real model which lore places lie inside others, and for scenes
// that open in a room of the place the story is at. It logs every answer; a town put inside
// another, or a ruin outside one, is a failure.
func TestLivePlacesInside(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	ctx, c, wid := r.ctx, r.chat, r.w.ID
	ls := NewLoreService(c)
	lv, _ := ls.CreateBook(ctx, wid, "Varra")
	want := map[string]string{"Gludin": "", "Rusty Anchor": "Gludin", "Anchor Cellar": "Rusty Anchor", "Ruins of Despair": "",
		"Temple of Einhasad": "Gludio", "Gludio": "", "Orc Village": ""}
	for _, e := range []store.LoreEntry{
		{Title: "Gludin", Keys: []string{"Gludin"}, Content: "A harbour town in the west of the Kingdom of Aden, a day's walk from Gludio. Fishermen, smugglers and salt."},
		{Title: "The Rusty Anchor", Keys: []string{"Rusty Anchor"}, Content: "A low-beamed tavern on the docks of Gludin, run by Old Marta. Sailors drink here until dawn."},
		{Title: "Anchor Cellar", Keys: []string{"Anchor Cellar"}, Content: "The flooded cellar beneath the Rusty Anchor, where smugglers hide their barrels."},
		{Title: "Ruins of Despair", Keys: []string{"Ruins of Despair"}, Content: "Broken ruins an hour outside Gludio, haunted by the dead."},
		{Title: "Temple of Einhasad", Keys: []string{"Temple of Einhasad"}, Content: "The white temple on the main square of Gludio, where pilgrims light candles."},
		{Title: "Gludio", Keys: []string{"Gludio"}, Content: "A castle town in the southwest of the Kingdom of Aden."},
		{Title: "Orc Village", Keys: []string{"Orc Village"}, Content: "The orcs' home in the frozen north of the Kingdom of Aden, ringed with bone totems."},
	} {
		e.LorebookID, e.Enabled, e.WholeWords = lv.Books[0].ID, true, true
		if _, err := ls.SaveEntry(ctx, wid, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.readPlaces(ctx, wid, 1); err != nil {
		t.Fatal(err)
	}
	places, _ := c.st.PlaceEntries(ctx, wid)
	right := 0
	for _, p := range places {
		t.Logf("%s inside %q, near %v", p.PlaceName, p.Inside, p.Near)
		for name, in := range want {
			if prompt.SameName(p.PlaceName, name) || p.PlaceName == "The "+name {
				if p.Inside == in || p.Inside == "The "+in {
					right++
				} else {
					t.Errorf("%s: inside %q, want %q", name, p.Inside, in)
				}
			}
		}
	}
	t.Logf("%d of %d right", right, len(want))

	for _, x := range []struct{ wish, inside string }{
		{"Aria wakes in a cramped attic room upstairs at the Gilded Eel, someone is knocking", "Gilded Eel"},
		{"Down in the Gilded Eel's cellar, Odo shows Aria a hidden crate", "Gilded Eel"},
		{"The next day Aria and Mira reach an abandoned mill two hours up the river", ""},
	} {
		sc, err := c.load(ctx, wid)
		if err != nil {
			t.Fatal(err)
		}
		ch, err := c.readWish(ctx, c.settings.llmClient(), sc, SceneChoice{Pitch: x.wish})
		if err != nil {
			t.Fatal(err)
		}
		if ch.NewPlace == nil {
			t.Errorf("%q: no new place, at %q", x.wish, ch.Place)
			continue
		}
		t.Logf("%q: %+v", x.wish, *ch.NewPlace)
		if ch.NewPlace.Inside != x.inside {
			t.Errorf("%q: inside %q, want %q", x.wish, ch.NewPlace.Inside, x.inside)
		}
	}
}

// TestLiveWishInSpanish asks the real model, in a Spanish story, where scenes open. Its own words
// for "here", for a listed place and for a part of one must each come out as that.
func TestLiveWishInSpanish(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	ctx, c, wid := r.ctx, r.chat, r.w.ID
	ms := NewMapService(c.st, c.queue)
	add := func(name, in string) string {
		v, err := ms.CreateLocation(ctx, wid, LocationInput{Name: name, ParentID: in})
		if err != nil {
			t.Fatal(err)
		}
		return placeNamed(t, v, name).ID
	}
	flat, inn := add("Apartamento", ""), add("El Ancla Oxidada", "")
	add("Dion", "")
	kitchen := add("Cocina", flat)
	open, err := c.st.OpenScene(ctx, wid)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.st.SetSceneLocation(ctx, open.ID, kitchen); err != nil {
		t.Fatal(err)
	}
	if _, err := c.st.AppendMessage(ctx, store.NewMessage{WorldID: wid, SceneID: open.ID, Role: store.RoleNarrator, SpeakerName: "Narrator",
		Swipes: []string{"La lluvia cae sobre los tejados de la ciudad. En la cocina del apartamento huele a café, pero no queda nadie más que ella y el ruido de los platos."}}); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ wish, at, inside string }{
		{"A la mañana siguiente seguimos aquí, desayunando sin decir nada", kitchen, ""},
		{"Esa misma noche, cenando en el Ancla con mucho ruido alrededor", inn, ""},
		{"Bajamos a la bodega del Ancla Oxidada, donde alguien ha escondido un cofre", "", "El Ancla Oxidada"},
		{"Al día siguiente, de compras en el mercado de Dion", "", "Dion"},
		{"Dos días después, en un viejo molino abandonado junto al río", "", ""},
	} {
		sc, err := c.load(ctx, wid)
		if err != nil {
			t.Fatal(err)
		}
		ch, err := c.readWish(ctx, c.settings.llmClient(), sc, SceneChoice{Pitch: x.wish})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%q: at %q, new %+v", x.wish, ch.Place, ch.NewPlace)
		if x.at != "" {
			locs, _ := c.st.Locations(ctx, wid)
			if l, ok := findPlace(locs, ch.Place, kitchen); ch.NewPlace != nil || !ok || l.ID != x.at {
				t.Errorf("%q: at %q, new %+v", x.wish, ch.Place, ch.NewPlace)
			}
		} else if ch.NewPlace == nil || ch.NewPlace.Inside != x.inside {
			t.Errorf("%q: new %+v, want one inside %q", x.wish, ch.NewPlace, x.inside)
		}
	}
}
