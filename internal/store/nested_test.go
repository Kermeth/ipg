package store

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func nestedWorld(t *testing.T) (*Store, World, map[string]Location) {
	t.Helper()
	ctx := context.Background()
	st := openTest(t)
	w, err := st.CreateWorld(ctx, "Nest", "")
	if err != nil {
		t.Fatal(err)
	}
	ls := map[string]Location{}
	add := func(name, in string, x, y float64) {
		l, err := st.CreateLocationIn(ctx, w.ID, ls[in].ID, name, "", x, y, "", "")
		if err != nil {
			t.Fatal(err)
		}
		ls[name] = l
	}
	add("City", "", 500, 300)
	add("Apartment", "City", 100, 100)
	add("Kitchen", "Apartment", 200, 300)
	add("Bedroom", "Apartment", 400, 300)
	for _, c := range [][2]string{{"City", "Apartment"}, {"Apartment", "Kitchen"}, {"Kitchen", "Bedroom"}} {
		if err := st.Connect(ctx, w.ID, ls[c[0]].ID, ls[c[1]].ID, 2); err != nil {
			t.Fatal(err)
		}
	}
	return st, w, ls
}

func TestSetParentRefusesLoopsAndStrangers(t *testing.T) {
	ctx := context.Background()
	st, _, ls := nestedWorld(t)
	for _, to := range []string{"City", "Kitchen"} {
		if err := st.SetParent(ctx, ls["City"].ID, ls[to].ID, 0, 0); !errors.Is(err, ErrPlaceLoop) {
			t.Errorf("City into %s: %v", to, err)
		}
	}
	other, _ := st.CreateWorld(ctx, "Other", "")
	far, _ := st.CreateLocation(ctx, other.ID, "Far", "", 0, 0)
	if err := st.SetParent(ctx, ls["Kitchen"].ID, far.ID, 0, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("into another world: %v", err)
	}
	if _, err := st.CreateLocationIn(ctx, other.ID, ls["City"].ID, "X", "", 0, 0, "", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("created into another world: %v", err)
	}
	if err := st.SetParent(ctx, ls["Kitchen"].ID, "", 7, 8); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.Location(ctx, ls["Kitchen"].ID); l.ParentID != "" || l.X != 7 || l.Y != 8 {
		t.Errorf("kitchen = %+v", l)
	}
}

func TestDeletingAContainerKeepsItsContents(t *testing.T) {
	ctx := context.Background()
	st, w, ls := nestedWorld(t)
	if err := st.DeleteLocation(ctx, ls["Apartment"].ID); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"Kitchen", "Bedroom"} {
		l, err := st.Location(ctx, ls[n].ID)
		if err != nil || l.ParentID != ls["City"].ID {
			t.Errorf("%s: %+v, %v", n, l, err)
		}
	}
	conns, _ := st.Connections(ctx, w.ID)
	if m, ok := WayBetween(conns, ls["Kitchen"].ID, ls["City"].ID); !ok || m != 2 {
		t.Errorf("the kitchen lost its way out: %v", conns)
	}
	if _, ok := WayBetween(conns, ls["Bedroom"].ID, ls["City"].ID); ok {
		t.Error("the bedroom gained a way out it never had")
	}
}

func TestDeletingAnOutermostPlaceJoinsItsRoomsToItsNeighbours(t *testing.T) {
	ctx := context.Background()
	st, w, ls := nestedWorld(t)
	add := func(name, in string, to string, minutes int) {
		t.Helper()
		l, err := st.CreateLocationIn(ctx, w.ID, ls[in].ID, name, "", 0, 0, "", "")
		if err != nil {
			t.Fatal(err)
		}
		ls[name] = l
		if err := st.Connect(ctx, w.ID, l.ID, ls[to].ID, minutes); err != nil {
			t.Fatal(err)
		}
	}
	add("Village", "", "City", 30)
	add("Market", "City", "City", 5)
	if err := st.DeleteLocation(ctx, ls["City"].ID); err != nil {
		t.Fatal(err)
	}
	conns, _ := st.Connections(ctx, w.ID)
	// The apartment, two minutes from the way out, is where the city was.
	for name, want := range map[string]int{"Village": 32, "Market": 7} {
		if m, _ := WayBetween(conns, ls["Apartment"].ID, ls[name].ID); m != want {
			t.Errorf("to the %s: %d, want %d", name, m, want)
		}
	}
	if m, _ := WayBetween(conns, ls["Apartment"].ID, ls["Kitchen"].ID); m != 2 {
		t.Errorf("its own way changed to %d", m)
	}
}

func TestNestedArchiveRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, w, _ := nestedWorld(t)
	a, err := st.ExportWorld(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := MarshalArchive(a)
	parents := func(a Archive) map[string]string {
		id, err := st.ImportWorld(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		locs, _ := st.Locations(ctx, id)
		names, out := map[string]string{}, map[string]string{}
		for _, l := range locs {
			names[l.ID] = l.Name
		}
		for _, l := range locs {
			out[l.Name] = names[l.ParentID]
		}
		return out
	}
	for _, reverse := range []bool{false, true} {
		a, _ := ParseArchive(data)
		if reverse {
			slices.Reverse(a.Tables["locations"])
		}
		got := parents(a)
		if len(got) != 4 || got["Kitchen"] != "Apartment" || got["Apartment"] != "City" || got["City"] != "" {
			t.Errorf("reverse %v: %v", reverse, got)
		}
	}
	// An archive from before nesting has no such column.
	old, _ := ParseArchive(data)
	for _, row := range old.Tables["locations"] {
		delete(row, "parent_id")
	}
	if got := parents(old); len(got) != 4 || got["Kitchen"] != "" {
		t.Errorf("old archive: %v", got)
	}
}
