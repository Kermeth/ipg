package app

import (
	"encoding/json"
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

func TestLoreEntersThePrompt(t *testing.T) {
	f := newChatFixture(t)
	ls := NewLoreService(f.chat)
	v, err := ls.CreateBook(f.ctx, f.world.ID, "Varra")
	if err != nil || len(v.Books) != 1 {
		t.Fatalf("create = %+v %v", v, err)
	}
	book := v.Books[0].Lorebook
	save := func(e store.LoreEntry) {
		t.Helper()
		e.LorebookID, e.Enabled, e.WholeWords = book.ID, true, true
		if _, err := ls.SaveEntry(f.ctx, f.world.ID, e); err != nil {
			t.Fatal(err)
		}
	}
	save(store.LoreEntry{Title: "Sunstone", Keys: []string{"sunstone"}, Content: "The Sunstone is a relic of the sun god.", Position: "after"})
	save(store.LoreEntry{Title: "Kingdom", Constant: true, Content: "Varra is ruled by a council of guilds."})
	save(store.LoreEntry{Title: "Temple", Semantic: true, Content: "The temple priests guard sacred relics in the vault."})
	save(store.LoreEntry{Title: "Dragons", Keys: []string{"dragon"}, Content: "Dragons sleep under the mountains."})
	if _, err := ls.SaveEntry(f.ctx, f.world.ID, store.LoreEntry{LorebookID: book.ID, Content: " "}); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("empty entry: %v", err)
	}
	book.Threshold = 0.3 // the fake embedder is a bag of words
	ls.UpdateBook(f.ctx, f.world.ID, book)

	f.model.replies = []string{"Odo shrugs."}
	f.chat.Send(f.ctx, f.world.ID, "Have you heard of the Sunstone? The priests in the vault guard relics.", NarratorID)
	msgs, _ := json.Marshal(f.model.lastRequest()["messages"])
	all := string(msgs)
	for _, want := range []string{"relic of the sun god", "council of guilds", "temple priests guard sacred relics"} {
		if !strings.Contains(all, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	if strings.Contains(all, "Dragons sleep") {
		t.Error("an entry whose key was never mentioned entered the prompt")
	}

	test, err := ls.Test(f.ctx, f.world.ID, "a dragon!")
	if err != nil {
		t.Fatal(err)
	}
	reasons := map[string]string{}
	for _, h := range test.Hits {
		reasons[h.Title] = h.Reason
	}
	if reasons["Dragons"] != "key" || reasons["Kingdom"] != "constant" || reasons["Sunstone"] != "" {
		t.Errorf("test hits = %+v", test.Hits)
	}
}

func TestLoreImports(t *testing.T) {
	f := newChatFixture(t)
	ls := NewLoreService(f.chat)
	wi := `{"entries":{"0":{"uid":0,"key":["Brannoc"],"content":"Captain Brannoc has a burned ear.","position":2}}}`
	res, err := ls.Import(f.ctx, f.world.ID, wi, "Caravan.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.View.Books) != 1 || res.View.Books[0].Name != "Caravan" || res.View.Books[0].Entries != 1 || len(res.Warnings) != 1 {
		t.Errorf("import = %+v", res)
	}
	if _, err := ls.Import(f.ctx, f.world.ID, `{"name":"x"}`, "x.json"); apperr.CodeOf(err) != apperr.CodeNotALorebook {
		t.Errorf("not a lorebook: %v", err)
	}
	c, _ := f.st.CreateCharacter(f.ctx, f.world.ID, store.CharacterFields{Name: "Odo"},
		`{"entries":[{"keys":["Gilded Eel"],"content":"Odo's tavern.","enabled":true,"insertion_order":1}]}`)
	res, err = ls.ImportCharacterBook(f.ctx, f.world.ID, c.ID)
	if err != nil || len(res.View.Books) != 2 {
		t.Fatalf("character book: %+v %v", res, err)
	}
	es, _ := ls.Entries(f.ctx, f.world.ID, res.BookID)
	if len(es) != 1 || es[0].Keys[0] != "Gilded Eel" {
		t.Errorf("entries = %+v", es)
	}
}

func TestMeanwhileMovesTheWorldOnASceneChange(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	ids := threePlaces(t, f, m)
	mira := f.npc(t, "Mira", "")
	m.PlaceCharacter(f.ctx, f.world.ID, mira.ID, ids["Market"])
	f.chat.Travel(f.ctx, f.world.ID, ids["Tavern"], nil)
	mo := loadMemoryOptions(f.ctx, f.st)
	mo.Auto = true
	saveMemoryOptions(f.ctx, f.st, mo)

	// The first background run only marks the scene.
	f.model.replies = []string{"The tavern is quiet."}
	f.chat.Send(f.ctx, f.world.ID, "I sit down.", NarratorID)
	f.chat.queue.idle()
	if n := len(f.model.requests); n != 1 {
		t.Fatalf("first run made %d calls", n)
	}

	// A journey: the ended scene is remembered, then the off-screen world moves.
	f.model.picks = []string{
		`{"events":[],"new_people":[],"new_places":[]}`,
		`{"events":[{"text":"Mira haggled with a fishmonger and learned of a smuggling run.","characters":["Mira"],"witnesses":["Mira"],"importance":5,"persist":false}],
		  "moves":[{"name":"Mira","to":"Docks"},{"name":"Mira","to":"Tower"}]}`,
	}
	f.chat.Travel(f.ctx, f.world.ID, ids["Docks"], nil)
	f.chat.queue.idle()
	req := f.model.lastRequest()
	// The player's own place is not on offer: nobody walks into the scene off-screen. (A
	// rumour may still be about it.)
	if g, _ := req["grammar"].(string); !strings.Contains(g, `cname ::= "\"Mira\""`) ||
		!strings.Contains(g, "\n"+`place ::= "\"Market\"" | "\"Tavern\"" | "\"Tower\""`+"\n") {
		t.Errorf("meanwhile grammar = %q", g)
	}
	msgs, _ := json.Marshal(req["messages"])
	if !strings.Contains(string(msgs), "Mira (at Market)") || !strings.Contains(string(msgs), "Time since the last update: 25 minutes") {
		t.Errorf("meanwhile prompt = %s", msgs)
	}
	ms := NewMemoryService(f.chat)
	v, _ := ms.View(f.ctx, f.world.ID)
	var off *EventView
	for i := range v.Events {
		if v.Events[i].Origin == store.OriginMeanwhile {
			off = &v.Events[i]
		}
	}
	if off == nil || strings.Join(off.WitnessNames, ",") != "Mira" || off.LocationName != "Market" {
		t.Fatalf("meanwhile event = %+v", off)
	}
	// The move into the player's scene is refused; the move to the tower is made.
	mv, _ := m.View(f.ctx, f.world.ID)
	if entry(mv.Characters, "Mira").LocationID != ids["Tower"] {
		t.Errorf("mira is at %q", entry(mv.Characters, "Mira").LocationName)
	}
	// Only she remembers it.
	cv, _ := f.chat.View(f.ctx, f.world.ID)
	if d, _ := ms.Debug(f.ctx, f.world.ID, cv.PlayerID, "smuggling"); len(d.Hits) != 0 {
		t.Errorf("the player recalls what happened off-screen: %+v", d.Hits)
	}
	// The same scene does not run it again.
	before := len(f.model.requests)
	f.chat.scheduleBackground(f.world.ID)
	f.chat.queue.idle()
	if len(f.model.requests) != before {
		t.Error("meanwhile ran twice for one scene")
	}
}
