package store

import (
	"bytes"
	"context"
	"testing"
)

func TestArchiveRoundTrip(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	w := newWorld(t, st)
	st.SetClock(ctx, w.ID, 2000, "1892-03-13")
	st.UpdateWorld(ctx, w.ID, "Saltmarsh", w.Description, "The dead stay dead.")
	tavern, _ := st.CreateLocation(ctx, w.ID, "Tavern", "Warm.", 100, 200)
	docks, _ := st.CreateLocation(ctx, w.ID, "Docks", "Wet.", 300, 200)
	st.Connect(ctx, w.ID, tavern.ID, docks.ID, 25)
	aria, _ := st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Aria", Strengths: []string{"climbing"}}, "")
	st.SetPlayer(ctx, w.ID, aria.ID)
	mira, _ := st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Mira"}, `{"entries":[]}`)
	st.SetPortrait(ctx, mira.ID, "image/png", []byte{0x89, 'P', 'N', 'G', 0, 1, 2})
	st.SetCharacterLocation(ctx, mira.ID, tavern.ID)
	st.SetState(ctx, CharacterState{CharacterID: mira.ID, Mood: "wary", Inventory: []string{"knife"}, Closeness: 3})
	sc, _ := st.OpenScene(ctx, w.ID)
	st.SetSceneLocation(ctx, sc.ID, tavern.ID)
	st.SetPresence(ctx, w.ID, sc.ID, mira.ID, true)
	m1, _ := st.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: RolePlayer, SpeakerID: aria.ID, SpeakerName: "Aria", Swipes: []string{"Hello."}})
	m2, _ := st.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: RoleCharacter, SpeakerID: mira.ID, SpeakerName: "Mira",
		Swipes: []string{"Go away.", "Hm."}, ActiveSwipe: 1, Reasoning: "She is tired."})
	st.SaveWindow(ctx, w.ID, "", sc.ID, m1.Idx, m2.Idx, []NewEvent{{FromIdx: m1.Idx, ToIdx: m2.Idx, Text: "Mira told Aria about the smuggler tunnel.",
		Keywords: []string{"tunnel"}, Characters: []string{"Mira"}, LocationID: tavern.ID, SceneID: sc.ID, Witnesses: []string{aria.ID, mira.ID}}})
	st.SetVector(ctx, "x", "m", []float32{1}) // not an event: nothing to carry
	st.AddSuggestion(ctx, w.ID, "place", "Hollow Mill", "a mill", m2.ID)
	st.SetPendingRoll(ctx, PendingRoll{WorldID: w.ID, MessageID: m2.ID, SpeakerID: mira.ID, Action: "climb", Difficulty: "hard", Tags: []string{"climbing"}})
	book, _ := st.CreateLorebook(ctx, Lorebook{WorldID: w.ID, Name: "Lore", Enabled: true, ScanDepth: 4, Budget: 600, Threshold: 0.55})
	entry, _ := st.SaveLoreEntry(ctx, LoreEntry{LorebookID: book.ID, Title: "Docks", Keys: []string{"docks"}, Content: "The docks.", Enabled: true, Position: "before", Logic: "and_any"})
	st.SetPlaceInfo(ctx, entry.ID, PlaceInfo{IsPlace: true, Name: "Docks", Dir: "e"})
	st.LinkLocationLore(ctx, docks.ID, entry.ID)

	a, err := st.ExportWorld(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := MarshalArchive(a)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseArchive(data)
	if err != nil {
		t.Fatal(err)
	}
	newID, err := st.ImportWorld(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	if newID == w.ID {
		t.Fatal("import reused the world id")
	}
	nw, _ := st.World(ctx, newID)
	if nw.Name != "Saltmarsh (imported)" || nw.Seed != w.Seed || nw.Clock != 2000 || nw.CalendarStart != "1892-03-13" || nw.Rules != "The dead stay dead." {
		t.Errorf("world = %+v (seed want %d)", nw, w.Seed)
	}
	chars, _ := st.Characters(ctx, newID)
	if len(chars) != 2 || chars[0].Name != "Aria" || !chars[0].IsPlayer || chars[0].Strengths[0] != "climbing" {
		t.Fatalf("characters = %+v", chars)
	}
	nm := chars[1]
	if nm.ID == mira.ID || !nm.HasCharacterBook || !nm.HasPortrait {
		t.Errorf("mira = %+v", nm)
	}
	if _, img, err := st.Portrait(ctx, nm.ID); err != nil || !bytes.Equal(img, []byte{0x89, 'P', 'N', 'G', 0, 1, 2}) {
		t.Errorf("portrait = %v %v", img, err)
	}
	locs, _ := st.Locations(ctx, newID)
	conns, _ := st.Connections(ctx, newID)
	if len(locs) != 2 || len(conns) != 1 || conns[0].Minutes != 25 {
		t.Fatalf("map = %+v %+v", locs, conns)
	}
	byName := map[string]Location{}
	for _, l := range locs {
		byName[l.Name] = l
	}
	if nm.LocationID != byName["Tavern"].ID {
		t.Errorf("mira's place was not remapped: %q", nm.LocationID)
	}
	states, _ := st.States(ctx, newID)
	if s := states[nm.ID]; s.Mood != "wary" || s.Closeness != 3 || s.Inventory[0] != "knife" {
		t.Errorf("state = %+v", s)
	}
	open, _ := st.OpenScene(ctx, newID)
	present, _ := st.PresentIDs(ctx, open.ID)
	if open.ID == sc.ID || open.LocationID != byName["Tavern"].ID || len(present) != 1 || present[0] != nm.ID {
		t.Errorf("scene = %+v present %v", open, present)
	}
	msgs, _ := st.WorldMessages(ctx, newID)
	if len(msgs) != 2 || msgs[1].Content != "Hm." || msgs[1].ActiveSwipe != 1 || msgs[1].Reasoning != "She is tired." || msgs[1].SpeakerID != nm.ID {
		t.Errorf("messages = %+v", msgs)
	}
	evs, _ := st.Events(ctx, newID)
	if len(evs) != 1 || len(evs[0].Witnesses) != 2 || evs[0].LocationID != byName["Tavern"].ID || evs[0].WindowID == "" {
		t.Errorf("events = %+v", evs)
	}
	if hits, _ := st.SearchEvents(ctx, newID, `"tunnel"`, 5); len(hits) != 1 || hits[0] != evs[0].ID {
		t.Errorf("keyword index not rebuilt: %v", hits)
	}
	if idx, _ := st.ExtractedIdx(ctx, newID); idx != m2.Idx {
		t.Errorf("extracted idx = %d", idx)
	}
	if p, err := st.PendingRollOf(ctx, newID); err != nil || p.MessageID != msgs[1].ID || p.SpeakerID != nm.ID {
		t.Errorf("pending roll = %+v %v", p, err)
	}
	if gs, _ := st.Suggestions(ctx, newID); len(gs) != 1 || gs[0].MessageID != msgs[1].ID {
		t.Errorf("suggestions = %+v", gs)
	}
	places, _ := st.PlaceEntries(ctx, newID)
	if len(places) != 1 || places[0].Dir != "e" || byName["Docks"].LoreEntryID != places[0].ID {
		t.Errorf("lore places = %+v, docks link %q", places, byName["Docks"].LoreEntryID)
	}
	// The original is untouched, and a second import gets its own name.
	if orig, _ := st.Characters(ctx, w.ID); len(orig) != 2 {
		t.Errorf("original world changed")
	}
	third, err := st.ImportWorld(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	if w3, _ := st.World(ctx, third); w3.Name != "Saltmarsh (imported 2)" {
		t.Errorf("second import name = %q", w3.Name)
	}
	if _, err := ParseArchive([]byte(`{"format":"something"}`)); err == nil {
		t.Error("accepted a non-archive")
	}
}

// Every table is either carried by the archive or deliberately left out. A migration that adds
// a table fails here until someone decides which.
func TestArchiveCoversEveryTable(t *testing.T) {
	st := openTest(t)
	left := map[string]bool{
		"settings": true, "schema_migrations": true, "presets": true, // app-wide
		"event_vectors": true, "lore_vectors": true, // belong to a model; rebuilt
		"tracker_updates": true, // snapshots hold ids inside JSON
	}
	carried := map[string]bool{}
	for _, tb := range archiveTables {
		carried[tb.name] = true
	}
	rows, err := st.DB().Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'events_fts%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		rows.Scan(&name)
		if !carried[name] && !left[name] {
			t.Errorf("table %s is neither archived nor deliberately left out", name)
		}
	}
}
