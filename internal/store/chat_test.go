package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func newWorld(t *testing.T, st *Store) World {
	t.Helper()
	w, err := st.CreateWorld(context.Background(), "Saltmarsh", "")
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestAppendMessageSharesPresenceTransaction(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	w := newWorld(t, st)
	sc, err := st.OpenScene(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	c, err := st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Mira"}, "")
	if err != nil {
		t.Fatal(err)
	}
	stop := errors.New("cancel turn")
	err = st.Atomic(ctx, func(tx *Store) error {
		if err := tx.SetPresence(ctx, w.ID, sc.ID, c.ID, true); err != nil {
			return err
		}
		if _, err := tx.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc.ID,
			Role: RoleNarrator, Swipes: []string{"Mira?"}}); err != nil {
			return err
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if next, err := st.NextIdx(ctx, w.ID); err != nil || next != 0 {
		t.Fatalf("rolled back counter = %d, err = %v", next, err)
	}
	if ids, err := st.PresentIDs(ctx, sc.ID); err != nil || len(ids) != 0 {
		t.Fatalf("rolled back presence = %v, err = %v", ids, err)
	}
}

func TestCharacterRoundTripAndOnePlayer(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	w := newWorld(t, st)

	if _, err := st.CreateCharacter(ctx, w.ID, CharacterFields{Name: " "}, ""); err == nil {
		t.Fatal("blank name accepted")
	}
	if _, err := st.CreateCharacter(ctx, "wld_nope", CharacterFields{Name: "X"}, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing world: %v", err)
	}

	a, err := st.CreateCharacter(ctx, w.ID, CharacterFields{
		Name: " Torvin ", FirstMes: "He looks up.", AlternateGreetings: []string{"Hm.", "  "},
		SystemPrompt: "obey", HonourCardPrompts: true,
	}, `{"entries":[]}`)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "Torvin" || len(a.AlternateGreetings) != 1 || !a.HasCharacterBook || !a.HonourCardPrompts {
		t.Errorf("created = %+v", a)
	}
	b, _ := st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Aria"}, "")

	if _, err := st.Player(ctx, w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no player yet: %v", err)
	}
	if err := st.SetPlayer(ctx, w.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPlayer(ctx, w.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	p, err := st.Player(ctx, w.ID)
	if err != nil || p.ID != b.ID {
		t.Fatalf("player = %+v, %v", p, err)
	}
	list, _ := st.Characters(ctx, w.ID)
	if len(list) != 2 || list[0].ID != b.ID {
		t.Errorf("player should list first: %+v", list)
	}

	other := newWorld(t, st)
	if err := st.SetPlayer(ctx, other.ID, a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a character from another world became player: %v", err)
	}
}

func TestMessagesTakeTheNextIndexAndNeverRewind(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	w := newWorld(t, st)
	sc, err := st.OpenScene(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := st.OpenScene(ctx, w.ID)
	if again.ID != sc.ID {
		t.Fatal("OpenScene started a second scene")
	}

	m0, err := st.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: RolePlayer, SpeakerName: "You", Swipes: []string{"Hello"}})
	if err != nil {
		t.Fatal(err)
	}
	m1, _ := st.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: RoleNarrator, Swipes: []string{"a", "b"}, ActiveSwipe: 1})
	if m0.Idx != 0 || m1.Idx != 1 || m1.Content != "b" {
		t.Fatalf("m0=%+v m1=%+v", m0, m1)
	}
	if err := st.DeleteMessage(ctx, m1.ID); err != nil {
		t.Fatal(err)
	}
	m2, _ := st.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: RoleNarrator, Swipes: []string{"c"}})
	if m2.Idx != 2 {
		t.Errorf("a deleted index was reused: %d", m2.Idx)
	}

	got, err := st.SetSwipes(ctx, m2.ID, []string{"c", "d"}, 1)
	if err != nil || got.Content != "d" || got.ActiveSwipe != 1 {
		t.Fatalf("SetSwipes = %+v, %v", got, err)
	}
	if _, err := st.SetSwipes(ctx, m2.ID, []string{"c"}, 3); err == nil {
		t.Error("out-of-range swipe accepted")
	}

	msgs, _ := st.SceneMessages(ctx, sc.ID)
	if len(msgs) != 2 || msgs[0].ID != m0.ID {
		t.Errorf("scene messages = %+v", msgs)
	}
}

// The chat screen asks for the view and the trackers of a new world at once; both used to
// find no scene and the second insert failed on the one-open-scene index.
func TestOpenSceneAtOnceStartsOneScene(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	for round := range 20 {
		w := newWorld(t, st)
		const callers = 8
		ids := make(chan string, callers)
		errs := make(chan error, callers)
		for range callers {
			go func() {
				sc, err := st.OpenScene(ctx, w.ID)
				ids <- sc.ID
				errs <- err
			}()
		}
		seen := map[string]bool{}
		for range callers {
			if err := <-errs; err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
			seen[<-ids] = true
		}
		if len(seen) != 1 {
			t.Fatalf("round %d: callers got %d different scenes", round, len(seen))
		}
	}
}

func TestPresenceIsHistory(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	w := newWorld(t, st)
	sc, _ := st.OpenScene(ctx, w.ID)
	a, _ := st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "A"}, "")
	b, _ := st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "B"}, "")

	for i := 0; i < 2; i++ { // idempotent
		if err := st.SetPresence(ctx, w.ID, sc.ID, a.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.SetPresence(ctx, w.ID, sc.ID, b.ID, true)
	ids, _ := st.PresentIDs(ctx, sc.ID)
	if len(ids) != 2 || ids[0] != a.ID {
		t.Fatalf("present = %v", ids)
	}

	_ = st.SetPresence(ctx, w.ID, sc.ID, a.ID, false)
	ids, _ = st.PresentIDs(ctx, sc.ID)
	if len(ids) != 1 || ids[0] != b.ID {
		t.Fatalf("after leaving = %v", ids)
	}
	// Rejoining makes a second presence row rather than reopening the first.
	_, _ = st.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: RoleNarrator, Swipes: []string{"x"}})
	_ = st.SetPresence(ctx, w.ID, sc.ID, a.ID, true)
	var rows int
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM scene_presence WHERE character_id = ?`, a.ID).Scan(&rows)
	if rows != 2 {
		t.Errorf("presence rows for A = %d, want 2", rows)
	}

	// Becoming the player takes them out of presence.
	if err := st.SetPlayer(ctx, w.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	ids, _ = st.PresentIDs(ctx, sc.ID)
	if len(ids) != 1 || ids[0] != a.ID {
		t.Errorf("the player is still present: %v", ids)
	}
}

func TestDeletingAWorldTakesEverythingWithIt(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	w := newWorld(t, st)
	sc, _ := st.OpenScene(ctx, w.ID)
	c, _ := st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "A"}, "")
	_ = st.SetPresence(ctx, w.ID, sc.ID, c.ID, true)
	_, _ = st.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: RolePlayer, Swipes: []string{"x"}})
	if err := st.DeleteWorld(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"characters", "scenes", "scene_presence", "messages"} {
		var n int
		_ = st.DB().QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n)
		if n != 0 {
			t.Errorf("%s still has %d rows", table, n)
		}
	}
}

func TestPresetsAndReasoning(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	p, err := st.CreatePreset(ctx, " Mine ", `{"name":"Mine"}`, 1)
	if err != nil || p.Name != "Mine" || p.BuiltinVersion != 1 {
		t.Fatalf("create = %+v, %v", p, err)
	}
	if _, err := st.UpdatePreset(ctx, p.ID, "Renamed", `{}`, 0); err != nil {
		t.Fatal(err)
	}
	list, _ := st.Presets(ctx)
	if len(list) != 1 || list[0].Name != "Renamed" || list[0].Data != `{}` || list[0].BuiltinVersion != 0 {
		t.Errorf("list = %+v", list)
	}
	if err := st.DeletePreset(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Preset(ctx, p.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}

	w := newWorld(t, st)
	sc, _ := st.OpenScene(ctx, w.ID)
	m, _ := st.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: RoleNarrator, Swipes: []string{"x"}, Reasoning: "plan"})
	if m.Reasoning != "plan" {
		t.Errorf("reasoning = %q", m.Reasoning)
	}
	_ = st.SetReasoning(ctx, m.ID, "replan")
	if got, _ := st.Message(ctx, m.ID); got.Reasoning != "replan" {
		t.Errorf("after SetReasoning = %q", got.Reasoning)
	}
}

func TestMessagePages(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	w := newWorld(t, st)
	sc, _ := st.OpenScene(ctx, w.ID)
	for i := 0; i < 10; i++ {
		role := RolePlayer
		if i == 4 {
			role = RoleSystem
		}
		st.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: role, Swipes: []string{"m"}})
	}
	idxs := func(ms []Message) (out []int) {
		for _, m := range ms {
			out = append(out, m.Idx)
		}
		return
	}
	if got := idxs(must(st.LatestMessages(ctx, w.ID, 3))); fmt.Sprint(got) != "[7 8 9]" {
		t.Errorf("latest = %v", got)
	}
	if got := idxs(must(st.MessagesBefore(ctx, w.ID, 7, 3))); fmt.Sprint(got) != "[4 5 6]" {
		t.Errorf("before = %v", got)
	}
	if got := idxs(must(st.MessagesAfter(ctx, w.ID, 7, 5))); fmt.Sprint(got) != "[8 9]" {
		t.Errorf("after = %v", got)
	}
	if got := idxs(must(st.MessagesBetween(ctx, w.ID, 2, 4))); fmt.Sprint(got) != "[2 3 4]" {
		t.Errorf("between = %v", got)
	}
	if n, _ := st.CountMessages(ctx, w.ID); n != 10 {
		t.Errorf("count = %d", n)
	}
	if n, _ := st.CountStoryAfter(ctx, w.ID, 2); n != 6 {
		t.Errorf("story after 2 = %d (one journey excluded)", n)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// An opening alone is not having played; a message of the player's in any world is.
func TestPlayed(t *testing.T) {
	st, ctx := openTest(t), context.Background()
	w, _ := st.CreateWorld(ctx, "A", "")
	sc, _ := st.OpenScene(ctx, w.ID)
	for _, step := range []struct {
		role string
		want bool
	}{{RoleNarrator, false}, {RolePlayer, true}} {
		if _, err := st.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: step.role, Swipes: []string{"x"}}); err != nil {
			t.Fatal(err)
		}
		if got, err := st.Played(ctx); err != nil || got != step.want {
			t.Errorf("after a %s line: %v %v, want %v", step.role, got, err, step.want)
		}
	}
}
