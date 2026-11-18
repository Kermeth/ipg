package app

import (
	"strings"
	"testing"

	"ipg/internal/store"
)

func TestLorePeopleBecomeCast(t *testing.T) {
	f := newChatFixture(t)
	odo := f.npc(t, "Odo", "")
	if _, err := f.chat.View(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	docks, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Docks", "Wet planks.", 0, 0)
	ls := NewLoreService(f.chat)
	v, _ := ls.CreateBook(f.ctx, f.world.ID, "Saltmarsh lore")
	book := v.Books[0].ID
	var ids []string
	for _, e := range []store.LoreEntry{
		{Title: "Mira Vance", Keys: []string{"Mira", "Vance"}, Content: "Mira Vance runs the smugglers at the docks. Scar on her chin."},
		{Title: "Einhasad", Keys: []string{"Einhasad"}, Content: "The goddess of light."},
		{Title: "Odo", Keys: []string{"Odo"}, Content: "Odo the ferryman."},
		{Title: "Captain Hollis", Keys: []string{"Hollis"}, Content: "The harbour master."},
		{Title: "Mira", Keys: []string{"Mira"}, Content: "Mira sails the Gull by night."}, // the book's second entry about her
	} {
		e.LorebookID, e.Enabled, e.WholeWords = book, true, true
		got, err := ls.SaveEntry(f.ctx, f.world.ID, e)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, got[len(got)-1].ID)
	}

	f.model.picks = []string{`{"entries":[
		{"i":0,"person":true,"name":"Mira Vance","at":"the docks"},
		{"i":1,"person":"yes","name":"Einhasad's temple","at":""},
		{"i":2,"person":true,"name":"Odo","at":""},
		{"i":3,"person":true,"name":"Captain Hollis","at":"Harbour"},
		{"i":4,"person":true,"name":"Mira","at":""}]}`}
	if n, err := f.chat.readPeople(f.ctx, f.world.ID, 1); err != nil || n != 5 {
		t.Fatalf("read people = %d %v", n, err)
	}
	// Read once: nothing is left to read.
	if n, _ := f.chat.readPeople(f.ctx, f.world.ID, 1); n != 0 {
		t.Errorf("read again: %d", n)
	}
	links, _ := f.st.CharacterLore(f.ctx, f.world.ID)
	if links[odo.ID] != ids[2] {
		t.Errorf("Odo not linked to his entry: %v", links)
	}

	cs := NewCharacterService(f.st)
	lore := func() []Idea {
		all, err := cs.Ideas(f.ctx, f.world.ID)
		if err != nil {
			t.Fatal(err)
		}
		var out []Idea
		for _, i := range all {
			if i.Kind == "lore" {
				out = append(out, i)
			}
		}
		return out
	}
	got := lore()
	if len(got) != 2 || got[0].Name != "Mira Vance" || got[0].LoreEntryID != ids[0] || got[1].Name != "Captain Hollis" {
		t.Fatalf("lore ideas = %+v", got)
	}
	if err := cs.DismissLorePerson(f.ctx, f.world.ID, ids[3]); err != nil {
		t.Fatal(err)
	}
	if got = lore(); len(got) != 1 {
		t.Fatalf("after dismissing: %+v", got)
	}

	f.model.picks = []string{conceivedAnswer}
	c, err := f.chat.DraftFromLore(f.ctx, f.world.ID, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if c.Fields.Name != "Mira Vance" || c.PlaceID != docks.ID {
		t.Errorf("draft = %+v", c)
	}
	user := f.model.lastRequest()["messages"].([]any)[1].(map[string]any)["content"].(string)
	if !strings.Contains(user, "Scar on her chin") {
		t.Errorf("the entry is not the card to keep:\n%s", user)
	}
	f.model.looks = []string{`{"count": "1girl", "tags": ["scar"]}`}
	ad, err := f.chat.AdoptFromLore(f.ctx, f.world.ID, ids[0], c, false)
	if err != nil {
		t.Fatal(err)
	}
	if ad.Character.LocationID != docks.ID {
		t.Errorf("adopted = %+v", ad.Character)
	}
	if links, _ = f.st.CharacterLore(f.ctx, f.world.ID); links[ad.Character.ID] != ids[0] {
		t.Errorf("not linked: %v", links)
	}
	if got = lore(); len(got) != 0 {
		t.Errorf("adopted person still offered: %+v", got)
	}

	// Away, her entry activates as any; in the scene, her card says it instead.
	// Both entries about her go: the linked one and the other the pass found by her name.
	hit := func(id string) bool {
		r, err := ls.Test(f.ctx, f.world.ID, "Where is Mira tonight?")
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range r.Hits {
			if h.ID == id && !h.Dropped {
				return true
			}
		}
		return false
	}
	if !hit(ids[0]) || !hit(ids[4]) {
		t.Error("absent: her entries did not activate")
	}
	if _, err := f.chat.Travel(f.ctx, f.world.ID, docks.ID, nil); err != nil {
		t.Fatal(err)
	}
	if hit(ids[0]) || hit(ids[4]) {
		t.Error("present: an entry about her still activated")
	}

	// Any entry can be made a character by hand, even one the pass read as no person: it is
	// named by its title, linked, and a person from then on; a held entry is refused.
	f.model.picks = []string{conceivedAnswer}
	c, err = f.chat.DraftFromLore(f.ctx, f.world.ID, ids[1])
	if err != nil {
		t.Fatal(err)
	}
	if c.Fields.Name != "Einhasad" {
		t.Errorf("by hand: name %q", c.Fields.Name)
	}
	f.model.looks = []string{`{"count": "1girl", "tags": ["halo"]}`}
	ad, err = f.chat.AdoptFromLore(f.ctx, f.world.ID, ids[1], c, false)
	if err != nil {
		t.Fatal(err)
	}
	if p, _, _ := f.st.PersonEntry(f.ctx, ids[1]); p.Status != store.PersonYes || p.Name != "Einhasad" {
		t.Errorf("entry after adopting by hand = %+v", p)
	}
	holders, err := ls.LoreHolders(f.ctx, f.world.ID)
	if err != nil || holders[ids[1]] != "Einhasad" || holders[ids[0]] != "Mira Vance" || holders[ids[2]] != "Odo" {
		t.Errorf("holders = %v %v", holders, err)
	}
	if _, err := f.chat.DraftFromLore(f.ctx, f.world.ID, ids[1]); err == nil {
		t.Error("a held entry was drafted again")
	}
}
