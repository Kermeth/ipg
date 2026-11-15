package app

import (
	"strings"
	"testing"

	"ipg/internal/store"
)

// TestLiveSceneCards asks the local model for the next scene's three openings after a short
// tavern scene, and then begins the second one. It checks the cards are three, distinct and
// usable, and logs them and the opening for a read.
func TestLiveSceneCards(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	market, _ := r.st.CreateLocation(r.ctx, r.w.ID, "Market Square", "Stalls of fish, silk and ore.", 200, 0)
	r.st.SetCharacterLocation(r.ctx, r.mira.ID, market.ID)
	r.say(t, store.RoleNarrator, "Narrator", "", "The Gilded Eel is loud tonight. Odo polishes a mug and watches Aria over it.")
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "\"Any work for a sword, Odo?\"")
	r.say(t, store.RoleCharacter, "Odo", r.odo.ID, "\"Maybe. A merchant lost a caravan by the lake. Pays well, if you live.\" *He leans closer.* \"Ask Mira at the market tomorrow.\"")
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "\"Then I'll sleep here tonight.\" *She tosses him a coin for a room.*")

	cards, err := r.chat.SuggestScenes(r.ctx, r.w.ID, SceneRequest{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range cards {
		t.Logf("%s %s [%s] at %q, +%dh, with %v\n    %s", c.Emoji, c.Title, c.Direction, c.Place, c.Hours, c.With, c.Pitch)
		if seen[c.Pitch] {
			t.Errorf("repeated pitch %q", c.Pitch)
		}
		seen[c.Pitch] = true
	}
	if len(cards) != 3 {
		t.Fatalf("got %d cards", len(cards))
	}
	c := cards[1]
	v, err := r.chat.NewScene(r.ctx, r.w.ID, SceneChoice{Title: c.Title, Pitch: c.Pitch, Place: c.Place, Hours: c.Hours, With: c.With})
	if err != nil {
		t.Fatal(err)
	}
	n := len(v.Messages)
	t.Logf("--- %s\n%s", v.Messages[n-2].Content, v.Messages[n-1].Content)
	if !strings.HasPrefix(v.Messages[n-2].Content, "A new scene begins") || v.Messages[n-1].Content == "" {
		t.Error("no new scene")
	}
}
