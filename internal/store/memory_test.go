package store

import (
	"context"
	"testing"
)

func TestMemoryWindowsEventsAndSearch(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	w := newWorld(t, st)
	mira, _ := st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Mira"}, "")
	odo, _ := st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Odo"}, "")
	sc, _ := st.OpenScene(ctx, w.ID)
	for i := 0; i < 4; i++ {
		st.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: RolePlayer, Swipes: []string{"x"}})
	}

	// Mira is there for messages 0-3, Odo only from message 2.
	st.counterTo(t, w.ID, 0)
	st.SetPresence(ctx, w.ID, sc.ID, mira.ID, true)
	st.counterTo(t, w.ID, 2)
	st.SetPresence(ctx, w.ID, sc.ID, odo.ID, true)
	st.counterTo(t, w.ID, 4)
	if got, _ := st.WitnessesInRange(ctx, w.ID, 0, 1); len(got) != 1 || got[0] != mira.ID {
		t.Errorf("witnesses 0-1 = %v", got)
	}
	if got, _ := st.WitnessesInRange(ctx, w.ID, 0, 3); len(got) != 2 {
		t.Errorf("witnesses 0-3 = %v", got)
	}

	win, err := st.SaveWindow(ctx, w.ID, "", sc.ID, 0, 3, []NewEvent{
		{FromIdx: 0, ToIdx: 3, Kind: "revelation", Importance: 8, Text: "Mira revealed the smuggler's tunnel under the chapel.",
			Keywords: []string{"tunnel", "chapel"}, Characters: []string{"Mira"}, Persist: true, Witnesses: []string{mira.ID, "chr_gone"}},
		{FromIdx: 0, ToIdx: 3, Kind: "dialogue", Importance: 3, Text: "Odo complained about the weather.", Witnesses: []string{mira.ID, odo.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if idx, _ := st.ExtractedIdx(ctx, w.ID); idx != 3 {
		t.Errorf("extracted idx = %d", idx)
	}
	// Both were present at index 3, but Odo missed one of the window's
	// events. Another dialogue cannot give him the raw lines indirectly.
	lines, err := st.MessagesBetween(ctx, w.ID, 3, 3)
	if err != nil || len(lines) != 1 {
		t.Fatalf("reading line: %v, %v", lines, err)
	}
	heard, err := st.LineWitnesses(ctx, lines[0])
	if err != nil || !heard[mira.ID] || heard[odo.ID] || len(heard) != 1 {
		t.Fatalf("line witnesses = %v, %v", heard, err)
	}
	evs, _ := st.Events(ctx, w.ID)
	if len(evs) != 2 || len(evs[0].Witnesses) != 1 || !evs[0].Persist || evs[0].Keywords[1] != "chapel" {
		t.Fatalf("events = %+v", evs)
	}
	// Diacritics and case fold; keywords and names are searchable too.
	hits, err := st.SearchEvents(ctx, w.ID, `"chapél" OR "weather"`, 10)
	if err != nil || len(hits) != 2 {
		t.Errorf("search = %v %v", hits, err)
	}
	if hits, _ := st.SearchEvents(ctx, w.ID, `"mira"`, 10); len(hits) != 1 {
		t.Errorf("name search = %v", hits)
	}

	// Vectors round-trip and count against one model.
	st.SetVector(ctx, evs[0].ID, "m1", []float32{0.5, -1.25, 3})
	vecs, _ := st.Vectors(ctx, w.ID, "m1")
	if v := vecs[evs[0].ID]; len(v) != 3 || v[1] != -1.25 {
		t.Errorf("vector = %v", v)
	}
	if missing, _ := st.MissingVectors(ctx, w.ID, "m1", 10); len(missing) != 1 || missing[0][0] != evs[1].ID {
		t.Errorf("missing = %v", missing)
	}
	if n, total, _ := st.VectorCount(ctx, w.ID, "m2"); n != 0 || total != 2 {
		t.Errorf("count for another model = %d/%d", n, total)
	}

	// Editing drops the vector and reindexes.
	st.UpdateEvent(ctx, evs[0].ID, EventEdit{Text: "Mira showed them the crypt.", Kind: "discovery", Importance: 9, Witnesses: []string{mira.ID, odo.ID}})
	if hits, _ := st.SearchEvents(ctx, w.ID, `"crypt"`, 10); len(hits) != 1 {
		t.Errorf("reindexed search = %v", hits)
	}
	if vecs, _ := st.Vectors(ctx, w.ID, "m1"); len(vecs) != 0 {
		t.Error("edit kept the old vector")
	}

	// A dirty window is re-extracted in place; deleting it cascades to events and the index.
	st.MarkWindowsDirty(ctx, w.ID, 2)
	ws, _ := st.Windows(ctx, w.ID)
	if len(ws) != 1 || !ws[0].Dirty {
		t.Fatalf("windows = %+v", ws)
	}
	if _, err := st.SaveWindow(ctx, w.ID, win, sc.ID, 0, 3, []NewEvent{{FromIdx: 0, ToIdx: 3, Text: "Only this now.", Witnesses: []string{mira.ID}}}); err != nil {
		t.Fatal(err)
	}
	if evs, _ := st.Events(ctx, w.ID); len(evs) != 1 {
		t.Errorf("after re-extraction: %d events", len(evs))
	}
	if hits, _ := st.SearchEvents(ctx, w.ID, `"crypt"`, 10); len(hits) != 0 {
		t.Errorf("index kept a replaced event: %v", hits)
	}
	st.DeleteWindow(ctx, win)
	if hits, _ := st.SearchEvents(ctx, w.ID, `"only"`, 10); len(hits) != 0 {
		t.Errorf("index kept a cascaded event: %v", hits)
	}

	// Suggestions are unique per name, case-insensitively, and a dismissal sticks.
	st.AddSuggestion(ctx, w.ID, "person", "The Farmer", "grows turnips", "msg_1")
	st.AddSuggestion(ctx, w.ID, "person", "the farmer", "again", "msg_2")
	gs, _ := st.Suggestions(ctx, w.ID)
	if len(gs) != 1 || gs[0].Note != "grows turnips" {
		t.Fatalf("suggestions = %+v", gs)
	}
	st.SetSuggestionStatus(ctx, gs[0].ID, "dismissed")
	st.AddSuggestion(ctx, w.ID, "person", "THE FARMER", "", "")
	if gs, _ := st.Suggestions(ctx, w.ID); len(gs) != 0 {
		t.Errorf("dismissed suggestion came back: %+v", gs)
	}
}

// counterTo sets a world's message counter, so presence can be placed at exact indexes.
func (s *Store) counterTo(t *testing.T, worldID string, n int) {
	t.Helper()
	if _, err := s.DB().Exec(`UPDATE worlds SET message_counter = ? WHERE id = ?`, n, worldID); err != nil {
		t.Fatal(err)
	}
}
