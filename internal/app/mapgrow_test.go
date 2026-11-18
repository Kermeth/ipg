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
	// The background pass reads them (Read places now would also draw them all at once).
	if n, err := f.chat.readPlaces(f.ctx, f.world.ID, 1); err != nil || n != 3 {
		t.Fatalf("read places = %d %v", n, err)
	}
	// The people pass reads what is not a place (Einhasad) once too.
	f.model.picks = []string{`{"entries":[{"i":0,"person":false,"name":"","at":""}]}`}
	if n, err := f.chat.readPeople(f.ctx, f.world.ID, 1); err != nil || n != 1 {
		t.Fatalf("read people = %d %v", n, err)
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

func TestReadPlacesDrawsMap(t *testing.T) {
	f := newChatFixture(t)
	ls := NewLoreService(f.chat)
	ms := NewMapService(f.st, f.chat.queue)
	v, _ := ls.CreateBook(f.ctx, f.world.ID, "Lineage")
	book := v.Books[0].ID
	for _, e := range []store.LoreEntry{
		{Title: "Gludio and Gludin", Keys: []string{"Gludio", "Gludin"}, Content: "Gludio is a castle town in the southwest of Aden."},
		{Title: "Ruins of Despair", Keys: []string{"Ruins of Despair"}, Content: "Broken ruins near Gludio."},
		{Title: "Einhasad", Keys: []string{"Einhasad"}, Content: "The goddess of light."},
		{Title: "Coin and Trade", Keys: []string{"Adena", "merchant"}, Content: "Giran is the great market town."},
		{Title: "Giran", Keys: []string{"Giran", "Giran Harbor"}, Content: "The richest town, in the east."},
		{Title: "Dragon Valley", Keys: []string{"Dragon Valley"}, Content: "A valley of drakes beyond Giran."},
	} {
		e.LorebookID, e.Enabled, e.WholeWords = book, true, true
		if _, err := ls.SaveEntry(f.ctx, f.world.ID, e); err != nil {
			t.Fatal(err)
		}
	}
	f.model.picks = []string{`{"entries":[
		{"i":0,"place":true,"name":"Gludio","near":[],"dir":"sw"},
		{"i":1,"place":true,"name":"Ruins of Despair","near":[{"name":"Gludio","minutes":60}],"dir":""},
		{"i":2,"place":false,"name":"","near":[],"dir":""},
		{"i":3,"place":true,"name":"Giran","near":[],"dir":""},
		{"i":4,"place":true,"name":"Giran","near":[{"name":"Dragon Valley","minutes":90}],"dir":"e"},
		{"i":5,"place":true,"name":"Dragon Valley","near":[{"name":"Giran Harbor","minutes":120}],"dir":""}]}`}

	// Reading draws every place at once, before the story has named any of them.
	st, err := ls.ReadPlaces(f.ctx, f.world.ID)
	if err != nil || st.Read != 6 || st.Places != 4 || st.Undrawn != 0 {
		t.Fatalf("read places = %+v %v", st, err)
	}
	mv, _ := ms.View(f.ctx, f.world.ID)
	at := map[string]store.Location{}
	for _, l := range mv.Locations {
		if l.OriginMsg != "" || l.LoreEntryID == "" {
			t.Errorf("%s belongs to a message or to no entry: %+v", l.Name, l)
		}
		at[l.Name] = l
	}
	if len(at) != 4 || at["Gludio"].ID == "" || at["Ruins of Despair"].ID == "" || at["Giran"].ID == "" || at["Dragon Valley"].ID == "" {
		t.Fatalf("map = %+v", mv.Locations)
	}
	if at["Gludio"].X >= 500 || at["Giran"].X <= 500 {
		t.Errorf("compass ignored: gludio %v, giran %v", at["Gludio"].X, at["Giran"].X)
	}
	ways := map[string]int{}
	for _, c := range mv.Connections {
		ways[c.A+c.B], ways[c.B+c.A] = c.Minutes, c.Minutes
	}
	// The valley's "Giran Harbor" is a key of Giran's entry; the two disagree, the shorter wins.
	if len(mv.Connections) != 2 || ways[at["Gludio"].ID+at["Ruins of Despair"].ID] != 60 ||
		ways[at["Giran"].ID+at["Dragon Valley"].ID] != 90 {
		t.Errorf("ways = %+v", mv.Connections)
	}

	// Drawn places stay through regenerations, and a deleted one is not drawn again.
	f.model.replies = []string{"The road to Gludio.", "Only farmland."}
	f.chat.Send(f.ctx, f.world.ID, "Where now?", NarratorID)
	f.chat.queue.idle()
	f.chat.Regenerate(f.ctx, f.world.ID)
	f.chat.queue.idle()
	if mv, _ = ms.View(f.ctx, f.world.ID); len(mv.Locations) != 4 {
		t.Errorf("after regenerating: %+v", mv.Locations)
	}
	if _, err := ms.DeleteLocation(f.ctx, f.world.ID, at["Gludio"].ID); err != nil {
		t.Fatal(err)
	}
	if st, err = ls.ReadPlaces(f.ctx, f.world.ID); err != nil || st.Undrawn != 0 {
		t.Fatalf("reread = %+v %v", st, err)
	}
	if mv, _ = ms.View(f.ctx, f.world.ID); len(mv.Locations) != 3 {
		t.Errorf("a deleted place came back: %+v", mv.Locations)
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
