package app

import (
	"fmt"
	"strings"
	"testing"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Every shipped example builds into a whole world: its places, ways, cast, lore and rumour
// exist; each card has the tidied shape the app reads (a "Look:" paragraph, tags within the
// tidy's caps, bonds to someone of the cast, example lines in the reply convention); what they
// wear and carry is tracked; their past is memory only they hold; and a world reads as the
// language it says.
func TestExamplesBuild(t *testing.T) {
	f := newChatFixture(t)
	ws := NewWorldService(f.st)
	list, err := ws.Examples()
	if err != nil || len(list) == 0 {
		t.Fatalf("examples: %v %v", list, err)
	}
	specs, _ := exampleSpecs()
	for i, ex := range list {
		sp := specs[i]
		w, err := ws.AddExample(f.ctx, ex.ID)
		if err != nil {
			t.Fatalf("%s: %v", ex.ID, err)
		}
		if lang := prompt.StoryLanguage(w.Description); lang != map[string]string{"es": "Spanish", "en": "English"}[ex.Language] {
			t.Errorf("%s: description reads as %q", ex.ID, lang)
		}
		if sp.StartHour > 0 && w.Clock != sp.StartHour*60 {
			t.Errorf("%s: clock = %d", ex.ID, w.Clock)
		}
		if v, _ := f.chat.View(f.ctx, w.ID); v.OpeningHint != sp.Opening {
			t.Errorf("%s: opening hint = %q", ex.ID, v.OpeningHint)
		}
		locs, _ := f.st.Locations(f.ctx, w.ID)
		if sp.MapImage != "" {
			if _, err := examplesFS.ReadFile(sp.picture(sp.MapImage)); err == nil {
				info, _ := f.st.MapImageInfo(f.ctx, w.ID)
				if info.W <= 0 {
					t.Errorf("%s: the map picture was not laid", ex.ID)
				}
				for _, l := range locs {
					if l.X < info.X || l.Y < info.Y || l.X > info.X+info.W || l.Y > info.Y+info.H {
						t.Errorf("%s: %s at (%v, %v) is off the map picture", ex.ID, l.Name, l.X, l.Y)
					}
				}
			}
		}
		// An entry marked notAPlace is read already, so the place pass never grows it.
		notPlaces := 0
		for _, e := range sp.Lore.Entries {
			if e.NotAPlace {
				notPlaces++
			}
		}
		if unread, _, err := f.st.LoreUnread(f.ctx, w.ID); err != nil || unread != len(sp.Lore.Entries)-notPlaces {
			t.Errorf("%s: %d entries left for the place pass, want %d (%v)", ex.ID, unread, len(sp.Lore.Entries)-notPlaces, err)
		}
		if len(locs) != len(sp.Places) {
			t.Errorf("%s: %d places, want %d", ex.ID, len(locs), len(sp.Places))
		}
		for _, l := range locs {
			if len(l.Spots) > prompt.MaxSpots {
				t.Errorf("%s: %s has %d spots", ex.ID, l.Name, len(l.Spots))
			}
		}
		conns, _ := f.st.Connections(f.ctx, w.ID)
		if len(conns) != len(sp.Ways) {
			t.Errorf("%s: %d ways, want %d", ex.ID, len(conns), len(sp.Ways))
		}
		chars, _ := f.st.Characters(f.ctx, w.ID)
		states, _ := f.st.States(f.ctx, w.ID)
		events, _ := f.st.Events(f.ctx, w.ID)
		names := map[string]bool{}
		for _, c := range chars {
			names[c.Name] = true
		}
		for _, ec := range sp.Characters {
			var c store.Character
			for _, x := range chars {
				if x.Name == ec.Name {
					c = x
				}
			}
			if c.ID == "" {
				t.Errorf("%s: %s was not made", ex.ID, ec.Name)
				continue
			}
			if prompt.LookOf(c.Description) == "" {
				t.Errorf("%s: %s has no Look: paragraph", ex.ID, c.Name)
			}
			if len(c.Strengths) > 4 || len(c.Weaknesses) > 4 {
				t.Errorf("%s: %s has too many tags", ex.ID, c.Name)
			}
			if !strings.HasPrefix(c.MesExample, "<START>") || !strings.Contains(c.MesExample, `"`) {
				t.Errorf("%s: %s examples = %q", ex.ID, c.Name, c.MesExample)
			}
			for _, b := range c.Bonds {
				if !names[b.With] && !prompt.BondIsPlayer(b.With) {
					t.Errorf("%s: %s's bond names %q, who is not in the cast", ex.ID, c.Name, b.With)
				}
			}
			if ec.Portrait != "" {
				_, err := examplesFS.ReadFile(sp.picture(ec.Portrait))
				if shipped := err == nil; c.HasPortrait != shipped || c.HasStageImage != shipped {
					t.Errorf("%s: %s portrait %v, stage %v, file shipped %v", ex.ID, c.Name, c.HasPortrait, c.HasStageImage, shipped)
				}
			}
			if c.LocationID == "" {
				t.Errorf("%s: %s is nowhere", ex.ID, c.Name)
			}
			if st := states[c.ID]; st.Outfit != ec.Outfit || len(st.Inventory) != len(ec.Inventory) {
				t.Errorf("%s: %s state = %+v", ex.ID, c.Name, st)
			}
			held := 0
			for _, e := range events {
				if e.Origin == store.OriginCard && len(e.Witnesses) == 1 && e.Witnesses[0] == c.ID {
					held++
				}
			}
			if held != len(ec.Past) {
				t.Errorf("%s: %s holds %d memories, want %d", ex.ID, c.Name, held, len(ec.Past))
			}
		}
		books, _ := f.st.Lorebooks(f.ctx, w.ID)
		if len(books) != 1 {
			t.Fatalf("%s: %d lorebooks", ex.ID, len(books))
		}
		if entries, _ := f.st.LoreEntries(f.ctx, books[0].ID); len(entries) != len(sp.Lore.Entries) {
			t.Errorf("%s: %d lore entries, want %d", ex.ID, len(entries), len(sp.Lore.Entries))
		}
		if sp.Rumour != nil {
			threads, _ := f.st.Threads(f.ctx, w.ID)
			if len(threads) != 1 || threads[0].Status != store.ThreadSeed || threads[0].LocationID == "" {
				t.Errorf("%s: threads = %+v", ex.ID, threads)
			}
		}
	}
	if _, err := ws.AddExample(f.ctx, "nope"); err == nil {
		t.Error("an unknown example was added")
	}
}

// Valdoria ships in two languages: one world, so a change to its shape goes into both.
func TestValdoriaIsTheSameInBothLanguages(t *testing.T) {
	specs, err := exampleSpecs()
	if err != nil {
		t.Fatal(err)
	}
	shape := map[string]string{}
	for _, sp := range specs {
		if sp.ID != "valdoria" && sp.ID != "valdoria-en" {
			continue
		}
		var b strings.Builder
		place := map[string]int{}
		fmt.Fprintln(&b, sp.StartHour, sp.MapImage)
		for _, e := range sp.Lore.Entries {
			fmt.Fprintln(&b, "lore", e.Constant, e.NotAPlace)
		}
		for i, p := range sp.Places {
			place[p.Name] = i + 1
			fmt.Fprintln(&b, "place", p.X, p.Y, p.Indoors, len(p.Spots))
		}
		for _, w := range sp.Ways {
			fmt.Fprintln(&b, "way", place[w.From], place[w.To], w.Minutes)
		}
		for _, c := range sp.Characters {
			fmt.Fprintln(&b, "character", place[c.Place], sp.picture(c.Portrait), c.Appearance, c.OutfitTags,
				len(c.Strengths), len(c.Weaknesses), len(c.Examples), len(c.Bonds), len(c.Inventory))
			for _, p := range c.Past {
				fmt.Fprintln(&b, "past", p.Importance)
			}
		}
		if sp.Rumour != nil {
			fmt.Fprintln(&b, "rumour", place[sp.Rumour.Place])
		}
		shape[sp.ID] = b.String()
	}
	if len(shape) != 2 || shape["valdoria"] != shape["valdoria-en"] {
		t.Errorf("the two differ:\n%s\n---\n%s", shape["valdoria"], shape["valdoria-en"])
	}
}
