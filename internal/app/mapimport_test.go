package app

import (
	"encoding/json"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/mapread"
	"ipg/internal/store"
)

// A 1200x600 picture is three sections across: 0-650, 275-925, 550-1200.
func tileAnswer(places ...any) string {
	var ps []map[string]any
	for i := 0; i+2 < len(places); i += 3 {
		ps = append(ps, map[string]any{"name": places[i], "x": places[i+1], "y": places[i+2]})
	}
	raw, _ := json.Marshal(map[string]any{"places": ps})
	return string(raw)
}

func TestReadMapNeedsVision(t *testing.T) {
	f := newChatFixture(t)
	mi := NewMapImportService(f.chat)
	if _, err := mi.ReadMap(f.ctx, f.world.ID, pngDataURL(t, 1200, 600)); apperr.CodeOf(err) != apperr.CodeNoVision {
		t.Errorf("without vision: %v", err)
	}
	if f.model.tileCalls != 0 {
		t.Errorf("%d section calls without vision", f.model.tileCalls)
	}
	f.model.setVision(true)
	if _, err := mi.ReadMap(f.ctx, f.world.ID, "data:image/png;base64,bm90IGFuIGltYWdl"); apperr.CodeOf(err) != apperr.CodeImageUnreadable {
		t.Errorf("not a picture: %v", err)
	}
}

func TestReadMapResumesAndMerges(t *testing.T) {
	f := newChatFixture(t)
	f.model.setVision(true)
	mi := NewMapImportService(f.chat)
	pic := pngDataURL(t, 1200, 600)
	// Grey Marsh at (400, 300) lies in sections 0 and 1.
	f.model.tiles = []string{tileAnswer("Grey Marsh", 615, 500, "Stonebridge", 100, 100), "!fail"}
	if _, err := mi.ReadMap(f.ctx, f.world.ID, pic); err == nil {
		t.Fatal("a failed section should end the read with its error")
	}
	part, ok := mi.CurrentMapRead(f.ctx, f.world.ID)
	if !ok || part.Done != 1 || part.Total != 3 || len(part.Places) != 2 {
		t.Fatalf("after the failure: %+v %v", part, ok)
	}
	// Again with the same picture: only the sections not read yet are sent.
	f.model.tiles = []string{tileAnswer("Grey Marsh", 192, 500), tileAnswer("Hill Fort", 900, 800)}
	got, err := mi.ReadMap(f.ctx, f.world.ID, pic)
	if err != nil {
		t.Fatal(err)
	}
	if f.model.tileCalls != 4 {
		t.Errorf("%d section calls, want 4 (one failed, none read twice)", f.model.tileCalls)
	}
	if got.Done != 3 || got.Total != 3 || got.Width != 1200 || got.Height != 600 || len(got.Places) != 3 {
		t.Fatalf("%+v", got)
	}
	for _, p := range got.Places {
		if p.Name == "Grey Marsh" && p.Reads != 2 {
			t.Errorf("grey marsh: %+v", p)
		}
	}
	if len(got.Ways) < 2 {
		t.Errorf("ways %+v", got.Ways)
	}
	// Another picture starts over.
	f.model.tiles = []string{tileAnswer(), tileAnswer(), tileAnswer()}
	other, err := mi.ReadMap(f.ctx, f.world.ID, pngDataURL(t, 1200, 601))
	if err != nil || len(other.Places) != 0 || other.Done != 3 {
		t.Errorf("another picture: %+v %v", other, err)
	}
}

func TestApplyMapImportLinksAndUndoes(t *testing.T) {
	f := newChatFixture(t)
	mi := NewMapImportService(f.chat)
	maps := NewMapService(f.st, f.chat.queue)
	// On the map already, drawn by hand.
	old, err := f.st.CreateLocation(f.ctx, f.world.ID, "Stonebridge", "An old bridge.", 10, 10)
	if err != nil {
		t.Fatal(err)
	}
	// A place in the lore, named by a key.
	book, _ := f.st.CreateLorebook(f.ctx, store.Lorebook{WorldID: f.world.ID, Name: "World", Enabled: true})
	entry, _ := f.st.SaveLoreEntry(f.ctx, store.LoreEntry{LorebookID: book.ID, Title: "The Grey Marsh",
		Keys: []string{"Grey Marsh"}, Content: "Reeds and fog.", Enabled: true})
	if err := f.st.SetPlaceInfo(f.ctx, entry.ID, store.PlaceInfo{IsPlace: true, Name: "Grey Marsh"}); err != nil {
		t.Fatal(err)
	}
	in := MapImport{
		Places: []ImportPlace{{Name: "Stonebridge", X: 65, Y: 60}, {Name: "Grey Marsh", X: 400, Y: 300}, {Name: "Hill Fort", X: 1135, Y: 480}},
		Ways:   []ImportWay{{A: 0, B: 1, Minutes: 60}, {A: 1, B: 2, Minutes: 120}, {A: 2, B: 2, Minutes: 5}},
	}
	view, err := mi.ApplyMapImport(f.ctx, f.world.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]store.Location{}
	for _, l := range view.Locations {
		by[l.Name] = l
	}
	if len(by) != 3 || by["Stonebridge"].ID != old.ID || by["Stonebridge"].X != 10 {
		t.Errorf("the hand-drawn place should stay where it is: %+v", by["Stonebridge"])
	}
	if m := by["Grey Marsh"]; m.LoreEntryID != entry.ID || m.Description != "Reeds and fog." || m.X != 400 || m.Y != 300 {
		t.Errorf("lore place: %+v", m)
	}
	if len(view.Connections) != 2 || !view.ImportUndo {
		t.Errorf("ways %+v, undo %v", view.Connections, view.ImportUndo)
	}

	// Someone moves into Hill Fort: undo keeps it, and its way to a kept place.
	cast, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Odo"})
	if _, err := maps.PlaceCharacter(f.ctx, f.world.ID, cast.ID, by["Hill Fort"].ID); err != nil {
		t.Fatal(err)
	}
	after, err := mi.UndoMapImport(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, l := range after.Locations {
		names = append(names, l.Name)
	}
	if len(after.Locations) != 2 || after.ImportUndo {
		t.Errorf("after undo: %v, undo %v", names, after.ImportUndo)
	}
	if len(after.Connections) != 0 {
		t.Errorf("ways left: %+v", after.Connections)
	}
	if _, err := mi.UndoMapImport(f.ctx, f.world.ID); apperr.CodeOf(err) != apperr.CodeNothingToRetry {
		t.Errorf("a second undo: %v", err)
	}
	// The lore place can be drawn again: undo did not mark it deleted.
	entries, _ := f.st.PlaceEntries(f.ctx, f.world.ID)
	if len(entries) != 1 || entries[0].MapState == "removed" {
		t.Errorf("lore entry after undo: %+v", entries)
	}
}

func TestApplyMapImportKeepsThePictureUnderTheMap(t *testing.T) {
	f := newChatFixture(t)
	f.model.setVision(true)
	mi := NewMapImportService(f.chat)
	maps := NewMapService(f.st, f.chat.queue)
	f.model.tiles = []string{tileAnswer("Grey Marsh", 615, 500), tileAnswer(), tileAnswer()}
	if _, err := mi.ReadMap(f.ctx, f.world.ID, pngDataURL(t, 1200, 600)); err != nil {
		t.Fatal(err)
	}
	view, err := mi.ApplyMapImport(f.ctx, f.world.ID, MapImport{
		Places: []ImportPlace{{Name: "Grey Marsh", X: 400, Y: 300}}, Scale: 0.5, Background: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	bg := view.Background
	if !bg.Has || bg.X != 0 || bg.Y != 0 || bg.W != 600 || bg.H != 300 {
		t.Errorf("background %+v, want 600x300 at the origin (the picture at the import's scale)", bg)
	}
	if len(view.Locations) != 1 || view.Locations[0].X != 200 || view.Locations[0].Y != 150 {
		t.Errorf("the place should sit on its mark: %+v", view.Locations)
	}
	if uri, err := maps.MapBackground(f.ctx, f.world.ID, ""); err != nil || len(uri) < 30 {
		t.Errorf("picture %q %v", uri[:min(len(uri), 30)], err)
	}
	after, err := mi.UndoMapImport(f.ctx, f.world.ID)
	if err != nil || after.Background.Has {
		t.Errorf("undo should take the picture off: %+v %v", after.Background, err)
	}
	// A map imported without its picture gets it back at the import's own scale.
	set, err := maps.SetMapBackground(f.ctx, f.world.ID, "", pngDataURL(t, 1200, 600))
	if err != nil || !set.Background.Has || set.Background.W != 1200 || set.Background.H != 600 {
		t.Errorf("set by hand: %+v %v", set.Background, err)
	}
	if _, err := maps.SetMapBackground(f.ctx, f.world.ID, "", "data:image/png;base64,bm9wZQ=="); apperr.CodeOf(err) != apperr.CodeImageUnreadable {
		t.Errorf("not a picture: %v", err)
	}
	if cleared, err := maps.ClearMapBackground(f.ctx, f.world.ID, ""); err != nil || cleared.Background.Has {
		t.Errorf("cleared: %+v %v", cleared.Background, err)
	}
}

func TestSuggestFerriesMarksWhatTheModelNames(t *testing.T) {
	f := newChatFixture(t)
	mi := NewMapImportService(f.chat)
	if _, err := mi.SuggestFerries(f.ctx, f.world.ID, nil, nil); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("without a read: %v", err)
	}
	f.model.setVision(true)
	f.model.tiles = []string{tileAnswer(), tileAnswer(), tileAnswer()}
	if _, err := mi.ReadMap(f.ctx, f.world.ID, pngDataURL(t, 1200, 600)); err != nil {
		t.Fatal(err)
	}
	// Three ways, one in the left section, two in the right one.
	pts := []mapread.Point{{X: 50, Y: 100}, {X: 150, Y: 120}, {X: 1000, Y: 300}, {X: 1100, Y: 320}, {X: 1050, Y: 500}}
	ways := [][2]int{{0, 1}, {2, 3}, {3, 4}}
	f.model.seas = []string{`{"water": []}`, `{"water": [2]}`}
	got, err := mi.SuggestFerries(f.ctx, f.world.ID, pts, ways)
	if err != nil {
		t.Fatal(err)
	}
	if f.model.seaCalls != 2 || len(got) != 1 || got[0] != 2 {
		t.Errorf("%d calls, suggested %v; want 2 calls and way 2", f.model.seaCalls, got)
	}
}
