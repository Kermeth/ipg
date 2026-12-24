package app

import (
	"context"
	"strings"
	"testing"

	"ipg/internal/store"
)

func TestSearchTheStory(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	w, _ := st.CreateWorld(ctx, "W", "")
	other, _ := st.CreateWorld(ctx, "Other", "")
	say := func(world, role, text string) {
		sc, _ := st.OpenScene(ctx, world)
		if _, err := st.AppendMessage(ctx, store.NewMessage{WorldID: world, SceneID: sc.ID, Role: role, SpeakerName: "Mira", Swipes: []string{text}}); err != nil {
			t.Fatal(err)
		}
	}
	say(w.ID, store.RoleNarrator, strings.Repeat("Lluvia. ", 30)+"El DRAGÓN rojo duerme. "+strings.Repeat("Oro. ", 40))
	say(w.ID, store.RolePlayer, "The red dragon is awake.")
	say(w.ID, store.RoleSystem, "a dragon in a system line")
	say(other.ID, store.RoleNarrator, "a dragon elsewhere")
	chat := &ChatService{st: st}

	got, err := chat.Search(ctx, w.ID, " dragon ")
	if err != nil || len(got.Hits) != 2 || got.More {
		t.Fatalf("hits = %+v, %v", got, err)
	}
	if h := got.Hits[0]; h.Before != "The red " || h.Match != "dragon" || h.After != " is awake." || h.Speaker != "Mira" {
		t.Errorf("newest = %+v", h)
	}
	if h := got.Hits[1]; h.Match != "DRAGÓN" || !strings.HasPrefix(h.Before, "…") || !strings.HasSuffix(h.After, "…") {
		t.Errorf("accented = %+v", h)
	}
	// Every word, in any order.
	if got, _ := chat.Search(ctx, w.ID, "rojo dragón"); len(got.Hits) != 1 {
		t.Errorf("two words = %+v", got.Hits)
	}
	for _, q := range []string{"", "  ", "%", "wyvern"} {
		if got, err := chat.Search(ctx, w.ID, q); err != nil || len(got.Hits) != 0 {
			t.Errorf("%q = %+v, %v", q, got.Hits, err)
		}
	}
	for range searchLimit {
		say(w.ID, store.RoleNarrator, "Another dragon.")
	}
	if got, _ := chat.Search(ctx, w.ID, "dragon"); len(got.Hits) != searchLimit || !got.More {
		t.Errorf("%d hits, more %v", len(got.Hits), got.More)
	}
}
