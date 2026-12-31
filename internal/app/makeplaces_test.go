package app

import (
	"fmt"
	"slices"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

func TestInventedPlacesAreReviewedAddedAndTakenBack(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	im := NewMapImportService(f.chat)
	ids := threePlaces(t, f, m)
	id := f.world.ID
	f.model.picks = []string{`{"name":"Crypt","about":"Cold steps.","indoors":true,"rooms":[
		{"name":"Gate","about":"Rusted.","spots":["altar"],"indoors":true,"from":[],"minutes":1},
		{"name":"Hall","about":"Long.","spots":[],"indoors":true,"from":["Gate"],"minutes":2},
		{"name":"Vault","about":"Deep.","spots":[],"indoors":true,"from":["Hall"],"minutes":3}]}`}
	made, err := f.chat.InventPlaces(f.ctx, id, InventRequest{Idea: "a crypt", Size: prompt.SizeSmall})
	must(t, err)
	before, err := m.View(f.ctx, id)
	must(t, err)
	if len(made.Rooms) != 3 || len(before.Locations) != 4 || before.ImportUndo {
		t.Fatalf("made %+v, stored %d", made, len(before.Locations))
	}

	// The hall is left out: the vault is reached from the gate. A name of the map is refused.
	made.Rooms[1].Skip = true
	made.NearID, made.NearMinutes = ids["Docks"], 7
	taken := made
	taken.Name = "tavern"
	if _, err := f.chat.AddInventedPlaces(f.ctx, id, taken); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("a taken name: %v", err)
	}
	got, err := f.chat.AddInventedPlaces(f.ctx, id, made)
	must(t, err)
	v := got.View
	crypt, gate, vault := placeNamed(t, v, "Crypt"), placeNamed(t, v, "Gate"), placeNamed(t, v, "Vault")
	if got.PlaceID != crypt.ID || len(v.Locations) != 7 || gate.ParentID != crypt.ID || vault.ParentID != crypt.ID || !vault.Indoors || len(gate.Spots) != 1 || !v.ImportUndo {
		t.Errorf("added: %+v", v.Locations)
	}
	way := func(v MapView, a, b string) int {
		w, ok := store.WayBetween(v.Connections, a, b)
		if !ok {
			return -1
		}
		return w
	}
	if way(v, crypt.ID, ids["Docks"]) != 7 || way(v, gate.ID, crypt.ID) != 1 || way(v, gate.ID, vault.ID) != 3 || way(v, vault.ID, crypt.ID) != -1 {
		t.Errorf("ways: %+v", v.Connections)
	}

	// More rooms go beside those there, which stay put.
	f.model.picks = []string{`{"rooms":[{"name":"Gate","about":"again","from":[]},{"name":"Well","about":"w","from":[],"minutes":1},{"name":"Shaft","about":"s","from":["Well"],"minutes":1}]}`}
	more, err := f.chat.InventPlaces(f.ctx, id, InventRequest{ParentID: crypt.ID, Fill: true, Size: prompt.SizeSmall})
	must(t, err)
	got, err = f.chat.AddInventedPlaces(f.ctx, id, more)
	must(t, err)
	v = got.View
	if g := placeNamed(t, v, "Gate"); g.X != gate.X || g.Y != gate.Y || placeNamed(t, v, "Well").X <= max(gate.X, vault.X) || len(v.Locations) != 9 {
		t.Errorf("filled: %+v", v.Locations)
	}
	v, err = im.UndoMapImport(f.ctx, id)
	must(t, err)
	if len(v.Locations) != 7 || v.ImportUndo {
		t.Errorf("undone: %+v", v.Locations)
	}
}

func TestUndoKeepsInventedPlacesSomebodyIsIn(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	id := f.world.ID
	got, err := f.chat.AddInventedPlaces(f.ctx, id, Invented{Name: "Crypt", Rooms: []InventedRoom{
		{MadeRoom: prompt.MadeRoom{Name: "Gate"}}, {MadeRoom: prompt.MadeRoom{Name: "Hall", From: []int{0}, Minutes: 1}}, {MadeRoom: prompt.MadeRoom{Name: "Vault", From: []int{1}, Minutes: 1}}}})
	must(t, err)
	sam, err := f.st.CreateCharacter(f.ctx, id, store.CharacterFields{Name: "Sam"}, "")
	must(t, err)
	must(t, f.st.SetCharacterLocation(f.ctx, sam.ID, placeNamed(t, got.View, "Hall").ID))
	_, err = NewMapImportService(f.chat).UndoMapImport(f.ctx, id)
	must(t, err)
	v, err := m.View(f.ctx, id)
	must(t, err)
	if len(v.Locations) != 2 || placeNamed(t, v, "Hall").ParentID != placeNamed(t, v, "Crypt").ID {
		t.Errorf("left: %+v", v.Locations)
	}
}

// The same cases as waysIn in mapview.test.ts, by index among the kept.
func TestRoomsPastOneLeftOutAreStillReached(t *testing.T) {
	for _, x := range []struct {
		skip []int
		want string
	}{
		{nil, "[[] [0] [1] [2 0] [2]]"},
		{[]int{2}, "[[] [0] [1 0] [1]]"},
		{[]int{0}, "[[] [0] [1] [1]]"},
		{[]int{1, 2}, "[[] [0] [0]]"},
	} {
		var rooms []InventedRoom
		for i, from := range [][]int{{}, {0}, {1}, {2, 0}, {2}} {
			rooms = append(rooms, InventedRoom{MadeRoom: prompt.MadeRoom{From: from}, Skip: slices.Contains(x.skip, i)})
		}
		var got [][]int
		for _, r := range keptRooms(rooms) {
			got = append(got, r.From)
		}
		if fmt.Sprint(got) != x.want {
			t.Errorf("without %v: %v, want %s", x.skip, got, x.want)
		}
	}
}

func TestInventPlacesNeedsSomethingToGoOn(t *testing.T) {
	f := newChatFixture(t)
	for _, r := range []InventRequest{{Size: prompt.SizeOne}, {Idea: "x", Size: "huge"}, {Fill: true, Size: prompt.SizeSmall}, {Fill: true, ParentID: "p", Size: prompt.SizeOne}} {
		if _, err := f.chat.InventPlaces(f.ctx, f.world.ID, r); apperr.CodeOf(err) != apperr.CodeInvalidInput {
			t.Errorf("%+v: %v", r, err)
		}
	}
}
