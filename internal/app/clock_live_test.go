package app

import (
	"testing"

	"ipg/internal/store"
)

// TestLiveSceneClock walks the path that once skipped time twice: a short scene, "Just begin"
// eight hours later, the tracker pass over the narrator's opening, then a turn in the new
// scene. The clock must move by the skip once, then by the turn's time.
func TestLiveSceneClock(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{Time: true, Wardrobe: true, Relations: true, Presence: true}, false)
	clock := func() int { v, _ := r.chat.View(r.ctx, r.w.ID); return v.Clock.Minutes }
	r.st.SetClock(r.ctx, r.w.ID, 22*60, "")
	r.say(t, store.RoleNarrator, "Narrator", "", "Night falls over the Gilded Eel. Odo wipes the bar as the last drinkers leave.")
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "\"A room for the night, Odo. I'm dead on my feet.\"")
	r.say(t, store.RoleCharacter, "Odo", r.odo.ID, "\"Top of the stairs, second door.\" *He slides a key over.* \"Breakfast is at dawn.\"")
	if _, err := r.chat.UpdateTrackers(r.ctx, r.w.ID); err != nil {
		t.Fatal(err)
	}
	before := clock()

	v, err := r.chat.NewScene(r.ctx, r.w.ID, SceneChoice{Pitch: "Aria wakes up and goes down for breakfast", Hours: 8, With: []string{"Odo"}})
	if err != nil {
		t.Fatal(err)
	}
	n := len(v.Messages)
	t.Logf("clock %d -> %d (%s)\n--- %s\n%s", before, clock(), v.Clock.Part, v.Messages[n-2].Content, v.Messages[n-1].Content)
	if got := clock(); got != before+8*60 {
		t.Fatalf("after the new scene: clock %d, want %d", got, before+480)
	}
	if _, err := r.chat.UpdateTrackers(r.ctx, r.w.ID); err != nil {
		t.Fatal(err)
	}
	if got := clock(); got != before+8*60 {
		t.Errorf("the pass over the opening moved the clock to %d, want %d", got, before+480)
	}

	at := clock()
	v, err = r.chat.Send(r.ctx, r.w.ID, "\"Morning, Odo. What's for breakfast?\" *I sit at the bar and stretch.*", r.odo.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("--- Odo: %s", v.Messages[len(v.Messages)-1].Content)
	if _, err := r.chat.UpdateTrackers(r.ctx, r.w.ID); err != nil {
		t.Fatal(err)
	}
	got := clock()
	t.Logf("turn: clock %d -> %d (+%d)", at, got, got-at)
	if got-at < 2 || got-at > 60 {
		t.Errorf("one breakfast exchange moved the clock by %d minutes", got-at)
	}
}
