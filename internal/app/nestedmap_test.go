package app

import (
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

func placeNamed(t *testing.T, v MapView, name string) store.Location {
	t.Helper()
	for _, l := range v.Locations {
		if l.Name == name {
			return l
		}
	}
	t.Fatalf("no %s", name)
	return store.Location{}
}

func TestPlacesGoInAndOutOfPlaces(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	ids := threePlaces(t, f, m)
	id := f.world.ID

	// Made inside: on that map, with a way in.
	v, err := m.CreateLocation(f.ctx, id, LocationInput{Name: "Cellar", ParentID: ids["Tavern"], X: 5, Y: 6})
	must(t, err)
	cellar := placeNamed(t, v, "Cellar")
	if w, ok := store.WayBetween(v.Connections, cellar.ID, ids["Tavern"]); cellar.ParentID != ids["Tavern"] || !ok || w != 1 {
		t.Errorf("cellar = %+v, ways %v", cellar, v.Connections)
	}

	// Moved in: its road to the docks stays and still leads there.
	v, err = m.CreateLocation(f.ctx, id, LocationInput{Name: "City"})
	must(t, err)
	city := placeNamed(t, v, "City")
	for _, n := range []string{"Tavern", "Market"} {
		v, err = m.SetParent(f.ctx, id, ids[n], city.ID)
		must(t, err)
	}
	if _, ok := store.WayBetween(v.Connections, ids["Market"], ids["Docks"]); !ok || placeNamed(t, v, "Market").ParentID != city.ID {
		t.Error("the market lost its road to the docks")
	}
	for _, to := range []string{ids["Tavern"], cellar.ID} {
		if _, err := m.SetParent(f.ctx, id, ids["Tavern"], to); apperr.CodeOf(err) != apperr.CodeInvalidInput {
			t.Errorf("into itself: %v", err)
		}
	}
	_, err = f.chat.Travel(f.ctx, id, cellar.ID, nil)
	must(t, err)
	cv, err := f.chat.View(f.ctx, id)
	must(t, err)
	for _, d := range cv.Destinations {
		if d.Name == "Docks" && d.Minutes != 1+1+1+15 && d.Minutes != 1+10+15 {
			t.Errorf("cellar to docks takes %d", d.Minutes)
		}
	}

	// Tidying one map leaves the others alone.
	before := placeNamed(t, v, "Docks")
	res, err := m.Tidy(f.ctx, id, city.ID)
	must(t, err)
	if after := placeNamed(t, res.View, "Docks"); after.X != before.X || after.Y != before.Y || len(res.Before) != 2 {
		t.Errorf("tidying the city moved the docks, or %d places", len(res.Before))
	}

	// Out again: drawn beside the city.
	v, err = m.SetParent(f.ctx, id, ids["Tavern"], "")
	must(t, err)
	tavern := placeNamed(t, v, "Tavern")
	city = placeNamed(t, v, "City")
	if dx, dy := tavern.X-city.X, tavern.Y-city.Y; tavern.ParentID != "" || dx*dx+dy*dy > 250*250 {
		t.Errorf("tavern at %v,%v and the city at %v,%v", tavern.X, tavern.Y, city.X, city.Y)
	}
}

func TestEachPlaceHasAPictureOfItsOwn(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	ids := threePlaces(t, f, m)
	id := f.world.ID
	v, err := m.SetMapBackground(f.ctx, id, ids["Tavern"], pngDataURL(t, 800, 500))
	must(t, err)
	if v.Background.Has || len(v.Pictures) != 1 || v.Pictures[ids["Tavern"]].W != 800 {
		t.Errorf("world %+v, places %+v", v.Background, v.Pictures)
	}
	if uri, err := m.MapBackground(f.ctx, id, ids["Tavern"]); err != nil || len(uri) < 30 {
		t.Errorf("picture %q, %v", uri, err)
	}
	if uri, err := m.MapBackground(f.ctx, id, ""); err != nil || uri != "" {
		t.Errorf("the world's is %q, %v", uri, err)
	}
	if _, err := m.SetMapBackground(f.ctx, id, "loc_other", pngDataURL(t, 8, 8)); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("a stranger's map: %v", err)
	}
	v, err = m.ClearMapBackground(f.ctx, id, ids["Tavern"])
	if err != nil || len(v.Pictures) != 0 {
		t.Errorf("cleared: %+v, %v", v.Pictures, err)
	}
}
