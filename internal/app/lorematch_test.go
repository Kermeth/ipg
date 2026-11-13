package app

import (
	"testing"

	"ipg/internal/store"
)

// loreWorld gives the fixture's world a lorebook: two places and a people.
func loreWorld(t *testing.T, f *chatFixture) (orcVillage, greyMarsh, orcs store.LoreEntry) {
	t.Helper()
	book, err := f.st.CreateLorebook(f.ctx, store.Lorebook{WorldID: f.world.ID, Name: "World", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	save := func(title, content string, keys ...string) store.LoreEntry {
		e, err := f.st.SaveLoreEntry(f.ctx, store.LoreEntry{LorebookID: book.ID, Title: title, Keys: keys, Content: content, Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	return save("Orc Village", "A camp of the red clans. Smoke and drums.", "orc village"),
		save("The Grey Marsh", "Reeds and fog.", "Grey Marsh"),
		save("Orcs", "A proud people of the north.", "orc")
}

func TestMatchLoreExactAtOnceTheRestByTheModel(t *testing.T) {
	f := newChatFixture(t)
	mi := NewMapImportService(f.chat)
	village, marsh, _ := loreWorld(t, f)
	// "Grey Marsh" is a key: no model. "Oro Village" has candidates: one call.
	f.model.picks = []string{`{"matches": [{"place": "P1", "entry": "E1", "name": "Orc Village"}]}`}
	got, err := mi.MatchLore(f.ctx, f.world.ID, []string{"Grey Marsh", "Oro Village", "Lonely Hill"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	if m := got[0]; m.Index != 0 || m.EntryID != marsh.ID || !m.Exact || m.Name != "Grey Marsh" {
		t.Errorf("exact: %+v", m)
	}
	if m := got[1]; m.Index != 1 || m.EntryID != village.ID || m.Exact || m.Name != "Orc Village" || m.Gist == "" {
		t.Errorf("by the model: %+v", m)
	}
	if n := len(f.model.requests); n != 1 {
		t.Errorf("%d model calls, want 1", n)
	}
}

func TestMatchMapLoreAndApply(t *testing.T) {
	f := newChatFixture(t)
	mi := NewMapImportService(f.chat)
	village, marsh, _ := loreWorld(t, f)
	oro, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Oro Village", "", 10, 10)
	kept, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Grey Marsh", "Our own words.", 50, 50)
	f.model.picks = []string{`{"matches": [{"place": "P1", "entry": "E1", "name": "Orc Village"}]}`}
	matches, err := mi.MatchMapLore(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 2 {
		t.Fatalf("%+v", matches)
	}
	var links []LoreLink
	for _, m := range matches {
		links = append(links, LoreLink{LocationID: m.LocationID, EntryID: m.EntryID, Name: m.Name})
	}
	view, err := mi.ApplyLoreMatches(f.ctx, f.world.ID, links)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]store.Location{}
	for _, l := range view.Locations {
		by[l.ID] = l
	}
	if l := by[oro.ID]; l.Name != "Orc Village" || l.LoreEntryID != village.ID || l.Description != "A camp of the red clans. Smoke and drums." {
		t.Errorf("renamed and described: %+v", l)
	}
	if l := by[kept.ID]; l.LoreEntryID != marsh.ID || l.Description != "Our own words." {
		t.Errorf("a description written by hand stays: %+v", l)
	}
	// Linked places are not offered again.
	if again, err := mi.MatchMapLore(f.ctx, f.world.ID); err != nil || len(again) != 0 {
		t.Errorf("again: %+v %v", again, err)
	}
}

func TestApplyMapImportTakesTheReviewedLoreEntry(t *testing.T) {
	f := newChatFixture(t)
	mi := NewMapImportService(f.chat)
	village, _, _ := loreWorld(t, f)
	view, err := mi.ApplyMapImport(f.ctx, f.world.ID, MapImport{
		Places: []ImportPlace{{Name: "Orc Village", X: 10, Y: 10, LoreEntryID: village.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Locations) != 1 || view.Locations[0].LoreEntryID != village.ID || view.Locations[0].Description == "" {
		t.Errorf("%+v", view.Locations)
	}
}
