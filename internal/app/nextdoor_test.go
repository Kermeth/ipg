package app

import (
	"testing"

	"ipg/internal/store"
)

func TestNextDoorIsTheSameHouse(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	ids := threePlaces(t, f, m)
	id := f.world.ID
	v, err := m.CreateLocation(f.ctx, id, LocationInput{Name: "Kitchen", ParentID: ids["Tavern"]})
	must(t, err)
	kitchen := placeNamed(t, v, "Kitchen").ID
	v, err = m.CreateLocation(f.ctx, id, LocationInput{Name: "Cellar", ParentID: ids["Tavern"]})
	must(t, err)
	cellar := placeNamed(t, v, "Cellar").ID
	v, err = m.CreateLocation(f.ctx, id, LocationInput{Name: "Stable", ParentID: ids["Tavern"]})
	must(t, err)
	stable := placeNamed(t, v, "Stable").ID
	must(t, f.st.Connect(f.ctx, id, stable, ids["Tavern"], 5))
	for name, at := range map[string]string{"Sam": cellar, "Una": ids["Docks"], "Far": stable} {
		c, err := f.st.CreateCharacter(f.ctx, id, store.CharacterFields{Name: name}, "")
		must(t, err)
		must(t, f.st.SetCharacterLocation(f.ctx, c.ID, at))
	}
	_, err = f.chat.Travel(f.ctx, id, kitchen, nil)
	must(t, err)
	sc, err := f.chat.load(f.ctx, id)
	must(t, err)
	locs, err := f.st.Locations(f.ctx, id)
	must(t, err)
	conns, err := f.st.Connections(f.ctx, id)
	must(t, err)
	got := nextDoor(sc, locs, conns)
	if len(got) != 1 || got[0].Name != "Sam" || got[0].Place != "Cellar" {
		t.Errorf("next door = %v", got)
	}

	// A crowd is not all in earshot.
	for range maxNextDoor + 2 {
		c, err := f.st.CreateCharacter(f.ctx, id, store.CharacterFields{Name: "Guest"}, "")
		must(t, err)
		must(t, f.st.SetCharacterLocation(f.ctx, c.ID, cellar))
	}
	sc, err = f.chat.load(f.ctx, id)
	must(t, err)
	if got = nextDoor(sc, locs, conns); len(got) != maxNextDoor {
		t.Errorf("%d next door", len(got))
	}
}
