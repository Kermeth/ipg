package app

import (
	"strings"
	"testing"
	"time"

	"ipg/internal/store"
)

// TestLiveLoreCast plays a turn that names two lore people with the real model: both join the
// cast before the reply (one where the scene is, so she is here), and the reply is written.
func TestLiveLoreCast(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	ctx, c, wid := r.ctx, r.chat, r.w.ID
	r.st.SetSetting(ctx, mapGrowKey, "0")
	ls := NewLoreService(c)
	lv, _ := ls.CreateBook(ctx, wid, "Varra")
	book := lv.Books[0].ID
	for _, e := range []store.LoreEntry{
		{Title: "Selene Ashvale", Keys: []string{"Selene", "Ashvale"}, Content: "A young alchemist with burn-scarred hands who drinks every night at the Gilded Eel. Curious, impatient, owes money to half the town."},
		{Title: "Captain Hollis Brand", Keys: []string{"Hollis", "Brand"}, Content: "The harbour master of Varra, a grey-bearded former marine who takes bribes in salted fish. He keeps the tide ledgers at the Customs House."},
		{Title: "Einhasad", Keys: []string{"Einhasad"}, Content: "The goddess of light."},
	} {
		e.LorebookID, e.Enabled, e.WholeWords = book, true, true
		if _, err := ls.SaveEntry(ctx, wid, e); err != nil {
			t.Fatal(err)
		}
	}
	for {
		if n, err := c.readPlaces(ctx, wid, 1); err != nil || n == 0 {
			break
		}
	}
	for {
		if n, err := c.readPeople(ctx, wid, 1); err != nil || n == 0 {
			break
		}
	}
	r.st.SetSetting(ctx, mapGrowKey, "1")

	start := time.Now()
	if _, err := c.Send(ctx, wid, "Odo, has Selene been in tonight? And is Hollis still taking fish for bribes? Einhasad watch over us.", r.odo.ID); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	c.queue.idle()
	sc, _ := c.load(ctx, wid)
	var joined []string
	for _, ch := range sc.cast {
		if ch.ID == r.aria.ID || ch.ID == r.odo.ID || ch.ID == r.mira.ID {
			continue
		}
		joined = append(joined, ch.Name)
		t.Logf("joined: %s (at %q, present %v)\n  core: %s\n  %s", ch.Name, ch.LocationID, isPresent(sc.present, ch.ID), ch.Core, strings.SplitN(ch.Description, "\n", 2)[0])
	}
	t.Logf("turn took %s; reply: %s", took.Round(time.Millisecond), sc.msgs[len(sc.msgs)-1].Content)
	if len(joined) != 2 {
		t.Errorf("joined = %v, want Selene and Hollis", joined)
	}
}

// TestLiveLoreOpening begins a story with a wish naming a lore person with the real model:
// she is made before the setup and is in the opening the narrator writes.
func TestLiveLoreOpening(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	ctx, c, wid := r.ctx, r.chat, r.w.ID
	r.st.SetSetting(ctx, mapGrowKey, "0")
	ls := NewLoreService(c)
	lv, _ := ls.CreateBook(ctx, wid, "Varra")
	book := lv.Books[0].ID
	e := store.LoreEntry{LorebookID: book, Title: "Selene Ashvale", Keys: []string{"Selene", "Ashvale"}, Enabled: true, WholeWords: true,
		Content: "A young alchemist with burn-scarred hands who runs a cramped potion shop in Ashford. Curious, impatient, owes money to half the town."}
	if _, err := ls.SaveEntry(ctx, wid, e); err != nil {
		t.Fatal(err)
	}
	if _, err := ls.ReadAll(ctx, wid); err != nil {
		t.Fatal(err)
	}
	r.st.SetSetting(ctx, mapGrowKey, "1")
	start := time.Now()
	if _, err := c.Begin(ctx, wid, "Selene bursts into the Gilded Eel, her sleeve smoking, begging Aria for help."); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	c.queue.idle()
	sc, _ := c.load(ctx, wid)
	var present []string
	for _, p := range sc.present {
		present = append(present, p.Name)
	}
	t.Logf("opening took %s; present %v\n%s", took.Round(time.Millisecond), present, sc.msgs[len(sc.msgs)-1].Content)
	if !strings.Contains(strings.Join(present, ","), "Selene") {
		t.Errorf("Selene is not in the opening: %v", present)
	}
}
