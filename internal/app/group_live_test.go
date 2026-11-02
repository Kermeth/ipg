package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/store"
)

// TestLiveGroupScene shows how a real model handles two NPCs in one scene: who the pick
// chooses, whether empty turns let them answer each other, and whether the narrator speaks for
// carded characters. It logs; it fails only on errors.
func TestLiveGroupScene(t *testing.T) {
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
	// Short replies, to read the turn-taking rather than the prose.
	ps := NewPresetService(st)
	list, _ := ps.List(ctx)
	v, _ := ps.Get(ctx, list[0].ID)
	for i := range v.Preset.Prompts {
		switch v.Preset.Prompts[i].Identifier {
		case "lengthShort":
			v.Preset.Prompts[i].Enabled = true
		case "lengthMedium", "lengthLong":
			v.Preset.Prompts[i].Enabled = false
		}
	}
	ps.Save(ctx, v.ID, v.Preset)

	w, _ := st.CreateWorld(ctx, "Varra", "A trade kingdom of caravans and old relics.")
	aria, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aria", Description: "A sellsword."}, "")
	st.SetPlayer(ctx, w.ID, aria.ID)
	odo, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Odo",
		Description: "The barkeep of the Gilded Eel: friendly, nosy, a loyal subject who reveres the temple.",
		Personality: "chatty, pious, quick to take offence on the temple's behalf"}, "")
	mira, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Mira",
		Description: "A hooded informant who despises the temple priests and thinks them thieves.",
		Personality: "sharp-tongued, cynical, enjoys needling the pious"}, "")
	chat.SetPresent(ctx, w.ID, odo.ID, true)
	chat.SetPresent(ctx, w.ID, mira.ID, true)

	show := func(label string, v ChatView, from int) int {
		t.Logf("=== %s", label)
		for _, m := range v.Messages[from:] {
			t.Logf("[%s] %s", m.SpeakerName, m.Content)
		}
		return len(v.Messages)
	}
	n := 0
	turn := func(label, text, to string) {
		v, err := chat.Send(ctx, w.ID, text, to)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		n = show(label, v, n)
	}

	turn("1. Aria speaks to both; the app picks who answers",
		"*I set my mug down between them.* So. Is the temple of Varra holy, or a den of thieves? I want both your opinions.", "")
	v2, err := chat.LetThemTalk(ctx, w.ID)
	if err != nil {
		t.Fatalf("let them talk: %v", err)
	}
	n = show("2. Let them talk (up to three replies)", v2, n)
	turn("3. Handed to the narrator: does it still write their dialogue?",
		"*I lean back and let the two of them go at it.*", NarratorID)

	cv, _ := chat.View(ctx, w.ID)
	speakers := map[string]int{}
	for _, m := range cv.Messages {
		if m.Role != store.RolePlayer {
			speakers[m.SpeakerName]++
		}
	}
	t.Logf("replies by speaker: %v", speakers)
	last := cv.Messages[len(cv.Messages)-1]
	t.Logf("narrator wrote quoted lines for Odo or Mira: %v",
		last.SpeakerName == "Narrator" && (strings.Contains(last.Content, "Odo") || strings.Contains(last.Content, "Mira")) && strings.Contains(last.Content, "\""))
}
