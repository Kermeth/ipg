package app

import (
	"context"
	"path/filepath"
	"testing"

	"ipg/internal/store"
)

// The chat screen opens a new world with several calls at once, and each looked for a player,
// found none and made one: the world was left with stray characters named "You".
func TestEnsurePlayerAtOnceMakesOnePlayer(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	for round := range 10 {
		w, err := st.CreateWorld(ctx, "Saltmarsh", "")
		if err != nil {
			t.Fatal(err)
		}
		const callers = 6
		errs := make(chan error, callers)
		for range callers {
			go func() {
				_, err := ensurePlayer(ctx, st, w.ID)
				errs <- err
			}()
		}
		for range callers {
			if err := <-errs; err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
		chars, err := st.Characters(ctx, w.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(chars) != 1 || !chars[0].IsPlayer {
			t.Fatalf("round %d: %d characters after opening a new world, want the one player", round, len(chars))
		}
	}
}

// A world's player starts as "You", which every prompt then names ("Write its opening for
// You"), pulling a small model into second person. The Begin panel names them first.
func TestNamePlayer(t *testing.T) {
	f := newChatFixture(t)
	v, err := f.chat.View(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !v.PlayerUnnamed {
		t.Fatal("a new world's player is not reported unnamed")
	}
	cs := f.chars
	if _, err := cs.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Aria"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "  ", "aria"} {
		if _, err := cs.NamePlayer(f.ctx, f.world.ID, name, ""); err == nil {
			t.Errorf("NamePlayer(%q) took a blank or taken name", name)
		}
	}
	p, err := cs.NamePlayer(f.ctx, f.world.ID, "  Tomás ", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Tomás" || !p.IsPlayer || p.ID != v.PlayerID || p.Description != "" {
		t.Fatalf("player = %+v", p)
	}
	// A description is set only when given, and nothing else of the card changes.
	f.st.UpdateCharacter(f.ctx, p.ID, store.CharacterFields{Name: "Tomás", Strengths: []string{"quick"}})
	p, err = cs.NamePlayer(f.ctx, f.world.ID, "Tomás", "A wandering cartographer.")
	if err != nil {
		t.Fatal(err)
	}
	if p.Description != "A wandering cartographer." || len(p.Strengths) != 1 {
		t.Fatalf("player = %+v", p)
	}
	if v, _ = f.chat.View(f.ctx, f.world.ID); v.PlayerUnnamed {
		t.Error("a named player is still reported unnamed")
	}
}

// A card's backstory happened before the story. Stored at clock 0, it read "Day 1, night" on
// the Memory screen and in recall, as if it happened tonight.
func TestBackstoryHasNoStoryTime(t *testing.T) {
	f := newChatFixture(t)
	ysolde, err := f.st.CreateCharacter(f.ctx, f.world.ID, store.CharacterFields{Name: "Ysolde"}, "")
	if err != nil {
		t.Fatal(err)
	}
	past, err := f.st.AddEvent(f.ctx, f.world.ID, store.NewEvent{Kind: "other", Importance: 8,
		Text: "Ysolde touched a rune at the sealed gate.", Origin: store.OriginCard, Witnesses: []string{ysolde.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.AddEvent(f.ctx, f.world.ID, store.NewEvent{Kind: "other", Importance: 5, Clock: 19 * 60,
		Text: "Ysolde unrolls her map.", Origin: store.OriginChat, Witnesses: []string{ysolde.ID}}); err != nil {
		t.Fatal(err)
	}
	if w := eventWhen(store.Event{Origin: store.OriginCard}, f.world); w != "" {
		t.Errorf("backstory dated %q", w)
	}
	if eventWhen(store.Event{Origin: store.OriginChat, Clock: 19 * 60}, f.world) == "" {
		t.Error("a story event lost its time")
	}
	v, err := NewMemoryService(f.chat).View(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range v.Events {
		if (e.ID == past) != (e.When == "") {
			t.Errorf("%q shown at %q", e.Text, e.When)
		}
	}
}
