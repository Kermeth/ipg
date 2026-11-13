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
