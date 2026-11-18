package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ipg/internal/store"
)

// TestLiveLorePeople reads a lorebook whose answers are known for people with the real model
// (the place pass first, as the background run does) and scores it; then, with IPG_LORE set
// to a SillyTavern World Info file, reads that whole book and lists who it found; then
// fleshes one person out.
func TestLiveLorePeople(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	ctx, c, wid := r.ctx, r.chat, r.w.ID
	// The test drives the passes itself: no background run races it.
	r.st.SetSetting(ctx, mapGrowKey, "0")
	ls := NewLoreService(c)
	lv, err := ls.CreateBook(ctx, wid, "Varra")
	if err != nil {
		t.Fatal(err)
	}
	book := lv.Books[0].ID
	want := map[string]bool{} // title -> is a person who could be in a scene
	for _, e := range []struct {
		title, keys, content string
		person               bool
	}{
		{"Captain Hollis Brand", "Hollis, Brand", "The harbour master of Varra, a grey-bearded former marine who takes bribes in salted fish. He keeps the tide ledgers at the Customs House and hates smugglers.", true},
		{"Selene Ashvale", "Selene", "A young alchemist with burn-scarred hands who runs a cramped shop in Ashford. Curious, impatient, owes money to half the town.", true},
		{"Grimjaw", "Grimjaw", "An old one-eyed troll who guards the toll at the Ashford bridge and talks in riddles. He can be bought off with cheese.", true},
		{"Einhasad", "Einhasad, goddess of light", "The goddess of light, worshipped across Varra. Her priests tend the eternal flame.", false},
		{"King Aldric the Bold", "Aldric", "The founder of Varra, who united the river clans three hundred years ago. He died at the battle of Redmere and is buried under the old keep.", false},
		{"The Merchant Council", "council, merchant council", "Seven merchant houses rule Varra from the harbour city. Their seats are bought, not inherited.", false},
		{"Elves", "elf, elves, elven", "The elves of the Silverwood are tall, long-lived and distrust humans.", false},
		{"Ashford", "Ashford", "A walled river town a day's ride north of the harbour, known for its stone bridge.", false},
		{"The Sunstone", "Sunstone", "A relic that glows at dawn. It was stolen from the temple vault.", false},
		{"Wyverns", "wyvern, wyverns", "Winged reptiles that nest in the eastern cliffs and snatch sheep.", false},
		{"Aldric's Crown", "crown of Aldric", "The crown the first king wore, lost at Redmere.", false},
		{"The Grey Hand", "Grey Hand, thieves", "A thieves' guild led by a woman known only as the Widow. They meet in the sewers under Ashford.", false},
	} {
		want[e.title] = e.person
		le := store.LoreEntry{LorebookID: book, Title: e.title, Keys: strings.Split(e.keys, ", "), Content: e.content, Enabled: true, WholeWords: true}
		if _, err := ls.SaveEntry(ctx, wid, le); err != nil {
			t.Fatal(err)
		}
	}
	readAll := func() time.Duration {
		start := time.Now()
		for {
			n, err := c.readPlaces(ctx, wid, 1)
			if err != nil {
				t.Fatalf("places: %v", err)
			}
			if n == 0 {
				break
			}
		}
		for {
			n, err := c.readPeople(ctx, wid, 1)
			if err != nil {
				t.Fatalf("people: %v", err)
			}
			if n == 0 {
				break
			}
		}
		return time.Since(start)
	}
	t.Logf("read in %s", readAll().Round(time.Millisecond))
	got, _ := ls.Entries(ctx, wid, book)
	people, _ := r.st.PersonEntries(ctx, wid)
	found := map[string]store.PersonEntry{}
	for _, p := range people {
		found[p.ID] = p
	}
	right := 0
	for _, e := range got {
		p, is := found[e.ID]
		mark := "ok"
		if is == want[e.Title] {
			right++
		} else {
			mark = "WRONG"
			t.Errorf("%s: person %v, want %v", e.Title, is, want[e.Title])
		}
		t.Logf("  %-5s %-22s place=%-3s person=%-5v name=%q at=%q", mark, e.Title, e.Place, is, p.Name, p.Place)
	}
	t.Logf("score %d/%d", right, len(got))

	if path := os.Getenv("IPG_LORE"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		imp, err := ls.Import(ctx, wid, string(raw), filepath.Base(path))
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("imported %s", filepath.Base(path))
		t.Logf("read in %s", readAll().Round(time.Millisecond))
		entries, _ := ls.Entries(ctx, wid, imp.BookID)
		people, _ := r.st.PersonEntries(ctx, wid)
		is := map[string]store.PersonEntry{}
		for _, p := range people {
			is[p.ID] = p
		}
		var yes, no []string
		for _, e := range entries {
			if p, ok := is[e.ID]; ok {
				yes = append(yes, p.Name+" @"+p.Place)
			} else {
				no = append(no, e.Title+"["+e.Place+"]")
			}
		}
		t.Logf("PEOPLE (%d): %s", len(yes), strings.Join(yes, " | "))
		t.Logf("NOT PEOPLE (%d): %s", len(no), strings.Join(no, " | "))
	}

	// Flesh the first person found out, as the New Character screen does.
	var pick store.PersonEntry
	for _, p := range people {
		if p.Name != "" {
			pick = p
			break
		}
	}
	if pick.ID == "" {
		t.Fatal("no person to flesh out")
	}
	start := time.Now()
	con, err := c.DraftFromLore(ctx, wid, pick.ID)
	if err != nil {
		t.Fatalf("draft %s: %v", pick.Name, err)
	}
	t.Logf("drafted %s in %s\nentry: %s\n--- description\n%s\n--- personality\n%s\n--- core\n%s\n--- examples\n%s\n--- outfit %q, inventory %v, past %v, tags +%v -%v",
		pick.Name, time.Since(start).Round(time.Millisecond), pick.Content, con.Fields.Description, con.Fields.Personality,
		con.Fields.Core, con.Fields.MesExample, con.Outfit, con.Inventory, con.Backstory, con.Fields.Strengths, con.Fields.Weaknesses)
	if con.Fields.Name != pick.Name || strings.TrimSpace(con.Fields.Description) == "" {
		t.Errorf("draft = %+v", con.Fields)
	}
}
