package app

import (
	"encoding/json"
	"strings"
	"testing"

	"ipg/internal/store"
)

func TestMapGrowsFromLore(t *testing.T) {
	f := newChatFixture(t)
	ls := NewLoreService(f.chat)
	ms := NewMapService(f.st, f.chat.queue)
	v, _ := ls.CreateBook(f.ctx, f.world.ID, "Lineage")
	book := v.Books[0].ID
	for _, e := range []store.LoreEntry{
		{Title: "Gludio and Gludin", Keys: []string{"Gludio", "Gludin"}, Content: "Gludio is a castle town in the southwest of Aden."},
		{Title: "Ruins of Despair", Keys: []string{"Ruins of Despair"}, Content: "Broken ruins near Gludio, haunted by the dead."},
		{Title: "Einhasad", Keys: []string{"Einhasad"}, Content: "The goddess of light."},
	} {
		e.LorebookID, e.Enabled, e.WholeWords = book, true, true
		if _, err := ls.SaveEntry(f.ctx, f.world.ID, e); err != nil {
			t.Fatal(err)
		}
	}

	// Read the places once.
	f.model.picks = []string{`{"entries":[
		{"i":0,"place":true,"name":"Gludio","near":[],"dir":"sw"},
		{"i":1,"place":true,"name":"Ruins of Despair","near":[{"name":"Gludio","minutes":60}],"dir":"sw"},
		{"i":2,"place":false,"name":"","near":[],"dir":""}]}`}
	st, err := ls.ReadPlaces(f.ctx, f.world.ID)
	if err != nil || st.Read != 3 || st.Places != 2 {
		t.Fatalf("read places = %+v %v", st, err)
	}
	f.st.SetSetting(f.ctx, mapGrowKey, "1")

	// The story names Gludio: it appears on the map after the reply, with no model call.
	calls := len(f.model.requests)
	f.model.replies = []string{"The road to Gludio winds south through the fields."}
	f.chat.Send(f.ctx, f.world.ID, "Which way is the nearest town?", NarratorID)
	f.chat.queue.idle()
	if n := len(f.model.requests) - calls; n != 1 {
		t.Errorf("growing the map cost %d extra calls", n-1)
	}
	mv, _ := ms.View(f.ctx, f.world.ID)
	if len(mv.Locations) != 1 || mv.Locations[0].Name != "Gludio" || !strings.Contains(mv.Locations[0].Description, "castle town") ||
		mv.Locations[0].OriginMsg == "" || mv.Locations[0].X >= 500 {
		t.Fatalf("map = %+v", mv.Locations)
	}
	gludio := mv.Locations[0]
	var added []string
	for _, e := range f.events {
		if u, ok := e.(MapUpdated); ok {
			added = append(added, u.Added...)
		}
	}
	if strings.Join(added, ",") != "Gludio" {
		t.Errorf("map events = %v", added)
	}

	// The ruins come up next: added, and joined to Gludio by the way the lore gave.
	f.model.replies = []string{"Beyond the town lie the Ruins of Despair."}
	f.chat.Send(f.ctx, f.world.ID, "And past it?", NarratorID)
	f.chat.queue.idle()
	mv, _ = ms.View(f.ctx, f.world.ID)
	if len(mv.Locations) != 2 || len(mv.Connections) != 1 || mv.Connections[0].Minutes != 60 {
		t.Fatalf("after the ruins: %+v %+v", mv.Locations, mv.Connections)
	}

	// Regenerating the reply that named them takes them off again; the new swipe does not.
	f.model.replies = []string{"Beyond the town there is only farmland."}
	f.chat.Regenerate(f.ctx, f.world.ID)
	f.chat.queue.idle()
	mv, _ = ms.View(f.ctx, f.world.ID)
	if len(mv.Locations) != 1 || mv.Locations[0].Name != "Gludio" {
		t.Errorf("after regenerating: %+v", mv.Locations)
	}

	// In Gludio, its lore entry is not added on top of the place's own description.
	f.chat.Travel(f.ctx, f.world.ID, gludio.ID, nil)
	p, _ := f.chat.Preview(f.ctx, f.world.ID, NarratorID)
	all, _ := json.Marshal(p.Messages)
	if n := strings.Count(string(all), "castle town in the southwest"); n != 1 {
		t.Errorf("gludio's text appears %d times in the prompt", n)
	}

	// A lore place the user deletes stays deleted.
	f.chat.Travel(f.ctx, f.world.ID, gludio.ID, nil) // already there: refused, harmless
	f.st.SetSceneLocation(f.ctx, cvScene(t, f), "")
	if _, err := ms.DeleteLocation(f.ctx, f.world.ID, gludio.ID); err != nil {
		t.Fatal(err)
	}
	f.model.replies = []string{"Gludio's walls rise ahead."}
	f.chat.Send(f.ctx, f.world.ID, "Onward.", NarratorID)
	f.chat.queue.idle()
	if mv, _ = ms.View(f.ctx, f.world.ID); len(mv.Locations) != 0 {
		t.Errorf("a deleted place grew back: %+v", mv.Locations)
	}
}

func cvScene(t *testing.T, f *chatFixture) string {
	t.Helper()
	v, err := f.chat.View(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	return v.SceneID
}
