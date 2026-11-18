package app

import (
	"fmt"
	"strings"
	"testing"

	"ipg/internal/store"
)

func TestTurnBringsLorePeopleIntoTheCast(t *testing.T) {
	f := newChatFixture(t)
	if _, err := f.chat.View(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	docks, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Docks", "Wet planks.", 0, 0)
	if _, err := f.chat.Travel(f.ctx, f.world.ID, docks.ID, nil); err != nil {
		t.Fatal(err)
	}
	ls := NewLoreService(f.chat)
	v, _ := ls.CreateBook(f.ctx, f.world.ID, "Saltmarsh lore")
	book := v.Books[0].ID
	for _, e := range []store.LoreEntry{
		{Title: "Mira Vance", Keys: []string{"Mira"}, Content: "Mira Vance runs the smugglers at the docks."},
		{Title: "Hollis", Keys: []string{"Hollis"}, Content: "The harbour master."},
		{Title: "Bram", Keys: []string{"Bram"}, Content: "Bram mends nets."},
		{Title: "Tess", Keys: []string{"Tess"}, Content: "Tess sells eels."},
		{Title: "Oh~ Sweetie", Keys: []string{"Oh"}, Content: "Monica, a sweet-shop owner."},
	} {
		e.LorebookID, e.Enabled, e.WholeWords = book, true, true
		if _, err := ls.SaveEntry(f.ctx, f.world.ID, e); err != nil {
			t.Fatal(err)
		}
	}
	// The background passes have read the book: no places, five people.
	f.model.picks = []string{`{"entries":[
		{"i":0,"place":false,"name":"","near":[],"dir":""},{"i":1,"place":false,"name":"","near":[],"dir":""},
		{"i":2,"place":false,"name":"","near":[],"dir":""},{"i":3,"place":false,"name":"","near":[],"dir":""},
		{"i":4,"place":false,"name":"","near":[],"dir":""}]}`,
		`{"entries":[{"i":0,"person":true,"name":"Mira Vance","at":"Docks"},{"i":1,"person":true,"name":"Hollis","at":""},
		{"i":2,"person":true,"name":"Bram","at":""},{"i":3,"person":true,"name":"Tess","at":""},
		{"i":4,"person":true,"name":"Monica","at":""}]}`}
	if _, err := f.chat.readPlaces(f.ctx, f.world.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := f.chat.readPeople(f.ctx, f.world.ID, 1); err != nil {
		t.Fatal(err)
	}
	f.st.SetSetting(f.ctx, mapGrowKey, "1")
	names := func() []string {
		cast, _ := f.st.Characters(f.ctx, f.world.ID)
		var out []string
		for _, c := range cast {
			if !c.IsPlayer {
				out = append(out, c.Name)
			}
		}
		return out
	}

	// Four people named at once (and a loose key, "Oh", whose person is not named): three
	// join this turn, before the reply.
	f.model.picks = []string{conceivedAnswer, conceivedAnswer, conceivedAnswer}
	f.model.looks = []string{`{"count":"1girl","tags":["a"]}`, `{"count":"1boy","tags":["b"]}`, `{"count":"1boy","tags":["c"]}`}
	f.model.replies = []string{"The docks are busy."}
	if _, err := f.chat.Send(f.ctx, f.world.ID, "Oh, I ask after Mira, Hollis, Bram and Tess.", NarratorID); err != nil {
		t.Fatal(err)
	}
	f.chat.queue.idle()
	got := names()
	if len(got) != 3 || strings.Contains(strings.Join(got, ","), "Monica") {
		t.Fatalf("after one turn: %v", got)
	}
	joined := false
	for _, e := range f.events {
		if j, ok := e.(CastJoined); ok && len(j.Names) == 3 {
			joined = true
		}
	}
	if !joined {
		t.Error("no cast.joined event")
	}
	// Mira lives where the scene is: she is here. The others live nowhere on the map: offstage.
	sc, _ := f.chat.load(f.ctx, f.world.ID)
	if len(sc.present) != 1 || sc.present[0].Name != "Mira Vance" {
		t.Errorf("present = %v", sc.present)
	}

	// The fourth comes on the next turn.
	f.model.picks = []string{conceivedAnswer}
	f.model.looks = []string{`{"count":"1girl","tags":["d"]}`}
	f.model.replies = []string{"Nets everywhere."}
	if _, err := f.chat.Send(f.ctx, f.world.ID, "And Tess?", NarratorID); err != nil {
		t.Fatal(err)
	}
	f.chat.queue.idle()
	if got = names(); len(got) != 4 {
		t.Fatalf("after two turns: %v", got)
	}

	// Deleted is not wanted: naming her again brings nobody, at no model call.
	cast, _ := f.st.Characters(f.ctx, f.world.ID)
	for _, c := range cast {
		if c.Name == "Mira Vance" {
			if err := f.chars.Delete(f.ctx, c.ID, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	calls := len(f.model.requests)
	f.model.replies = []string{"Gone."}
	if _, err := f.chat.Send(f.ctx, f.world.ID, "Where did Mira go?", NarratorID); err != nil {
		t.Fatal(err)
	}
	f.chat.queue.idle()
	if got = names(); len(got) != 3 {
		t.Errorf("a deleted lore person came back: %v", got)
	}
	if n := len(f.model.requests) - calls; n != 1 {
		t.Errorf("the turn made %d calls, want the reply alone", n)
	}
}

// loreFixture is a world with a book of people the background passes have read, and growing
// from lore on.
func loreFixture(t *testing.T, people ...string) (*chatFixture, *LoreService) {
	t.Helper()
	f := newChatFixture(t)
	if _, err := f.chat.View(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	ls := NewLoreService(f.chat)
	v, _ := ls.CreateBook(f.ctx, f.world.ID, "People")
	book := v.Books[0].ID
	var places, found []string
	for i, n := range people {
		e := store.LoreEntry{LorebookID: book, Title: n, Keys: []string{n}, Content: n + " is somebody of this town.", Enabled: true, WholeWords: true}
		if _, err := ls.SaveEntry(f.ctx, f.world.ID, e); err != nil {
			t.Fatal(err)
		}
		places = append(places, fmt.Sprintf(`{"i":%d,"place":false,"name":"","near":[],"dir":""}`, i))
		found = append(found, fmt.Sprintf(`{"i":%d,"person":true,"name":%q,"at":""}`, i, n))
	}
	f.model.picks = []string{`{"entries":[` + strings.Join(places, ",") + `]}`, `{"entries":[` + strings.Join(found, ",") + `]}`}
	if _, err := ls.ReadAll(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	f.st.SetSetting(f.ctx, mapGrowKey, "1")
	return f, ls
}

func presentNames(t *testing.T, f *chatFixture) []string {
	t.Helper()
	sc, err := f.chat.load(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range sc.present {
		out = append(out, c.Name)
	}
	return out
}

func TestOpeningWishBringsLorePeopleIn(t *testing.T) {
	f, _ := loreFixture(t, "Belle", "Bram")
	// The wish names Belle: she is made from the lore before the setup, and is in the opening.
	f.model.picks = []string{conceivedAnswer}
	f.model.looks = []string{`{"count":"1girl","tags":["a"]}`}
	f.model.replies = []string{"The shop's shutters rattle up."}
	if _, err := f.chat.Begin(f.ctx, f.world.ID, "Belle opens the video store at dawn."); err != nil {
		t.Fatal(err)
	}
	f.chat.queue.idle()
	if got := presentNames(t, f); len(got) != 1 || got[0] != "Belle" {
		t.Errorf("present at the opening = %v", got)
	}
}

func TestNewScenePitchBringsLorePeopleIn(t *testing.T) {
	f, _ := loreFixture(t, "Belle", "Bram")
	f.model.replies = []string{"Morning."}
	if _, err := f.chat.Send(f.ctx, f.world.ID, "I wait.", NarratorID); err != nil {
		t.Fatal(err)
	}
	f.chat.queue.idle()
	f.model.picks = []string{conceivedAnswer}
	f.model.looks = []string{`{"count":"1boy","tags":["b"]}`}
	f.model.replies = []string{"Bram hauls the nets in."}
	if _, err := f.chat.NewScene(f.ctx, f.world.ID, SceneChoice{Title: "Nets", Pitch: "Bram needs a hand with the nets."}); err != nil {
		t.Fatal(err)
	}
	f.chat.queue.idle()
	if got := presentNames(t, f); len(got) != 1 || got[0] != "Bram" {
		t.Errorf("present in the new scene = %v", got)
	}
}

func TestReadAllReadsEverythingAndSkipsAnUnreadableBatch(t *testing.T) {
	f := newChatFixture(t)
	ls := NewLoreService(f.chat)
	v, _ := ls.CreateBook(f.ctx, f.world.ID, "Book")
	book := v.Books[0].ID
	for _, n := range []string{"Ana", "Bea"} {
		e := store.LoreEntry{LorebookID: book, Title: n, Keys: []string{n}, Content: n + " lives here.", Enabled: true}
		if _, err := ls.SaveEntry(f.ctx, f.world.ID, e); err != nil {
			t.Fatal(err)
		}
	}
	// Places read fine; the people answer is unreadable: the batch reads as nobody, and the
	// read finishes.
	f.model.picks = []string{`{"entries":[{"i":0,"place":false,"name":"","near":[],"dir":""},{"i":1,"place":false,"name":"","near":[],"dir":""}]}`, "I cannot help with that."}
	st, err := ls.ReadAll(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Places != 0 || st.People != 0 || st.Found != 0 {
		t.Errorf("status = %+v", st)
	}
	var phases []string
	for _, e := range f.events {
		if r, ok := e.(LoreReading); ok {
			phases = append(phases, fmt.Sprintf("%s:%d", r.Phase, r.Left))
		}
	}
	if strings.Join(phases, ",") != "places:2,places:0,people:2,people:0" {
		t.Errorf("progress = %v", phases)
	}
}
