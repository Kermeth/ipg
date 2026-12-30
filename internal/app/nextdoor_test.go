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
	for name, at := range map[string]string{"Sam": cellar, "Una": ids["Docks"]} {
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
	got := nextDoor(sc, locs)
	if len(got) != 1 || got[0].Name != "Sam" || got[0].Place != "Cellar" {
		t.Errorf("next door = %v", got)
	}
}
