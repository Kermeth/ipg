package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/store"
)

// TestLiveDice checks that a real model asks for rolls in the built-in preset's format: once
// for the player (the turn waits) and once for an NPC (resolved in the same turn). Whether a
// model writes the marker is its choice, so a miss is logged, not failed.
func TestLiveDice(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	settings := NewSettingsService(st)
	if _, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url}); err != nil {
		t.Fatal(err)
	}
	chat := NewChatService(st, settings, NewModelQueue())
	saveTrackerOptions(ctx, st, TrackerOptions{})
	mo := defaultMemoryOptions()
	mo.Auto = false
	saveMemoryOptions(ctx, st, mo)

	w, _ := st.CreateWorld(ctx, "Varra", "A harsh mountain kingdom.")
	aria, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aria", Description: "A sellsword.",
		Strengths: []string{"athletics", "swordplay"}, Weaknesses: []string{"afraid of heights"}}, "")
	st.SetPlayer(ctx, w.ID, aria.ID)
	odo, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Odo", Description: "A burly caravan guard.",
		Strengths: []string{"brawling"}}, "")

	v, err := chat.Send(ctx, w.ID, "*The bridge is gone. I back up, take a running start and leap for the far ledge of the chasm.*", NarratorID)
	if err != nil {
		t.Fatal(err)
	}
	last := v.Messages[len(v.Messages)-1]
	t.Logf("Narrator: %s", last.Content)
	if v.Pending != nil {
		t.Logf("PLAYER ROLL ASKED: %+v", *v.Pending)
		v, err = chat.ResolveRoll(ctx, w.ID, true)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("after rolling:\n%s", v.Messages[len(v.Messages)-1].Content)
	} else {
		t.Logf("no player roll asked")
	}

	chat.SetPresent(ctx, w.ID, odo.ID, true)
	v, err = chat.Send(ctx, w.ID, "Odo! A bandit is charging you with an axe!", odo.ID)
	if err != nil {
		t.Fatal(err)
	}
	last = v.Messages[len(v.Messages)-1]
	t.Logf("Odo: %s", last.Content)
	t.Logf("NPC roll resolved: %v", strings.Contains(last.Content, "[🎲 "))
}
