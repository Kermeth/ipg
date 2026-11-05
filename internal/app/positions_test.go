package app

import (
	"encoding/json"
	"strings"
	"testing"

	"ipg/internal/prompt"
)

func TestPositionsArePassStateThatHoldsForOnePresence(t *testing.T) {
	f := newChatFixture(t)
	saveTrackerOptions(f.ctx, f.st, TrackerOptions{Presence: true, Positions: true})
	mira := f.npc(t, "Mira", "")
	f.npc(t, "Odo", "")
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	f.model.replies = []string{"Mira sits by the window. Odo walks in and leans on the bar."}
	f.chat.Send(f.ctx, f.world.ID, "I take a stool.", NarratorID)

	pass := `{"minutes": 0, "characters": [
		{"name": "Mira", "position": "seated by the window"},
		{"name": "You", "position": "on a stool at the bar"},
		{"name": "Odo", "position": "leaning on the bar"}],
		"arrived": ["Odo"], "left": []}`
	f.model.picks = []string{pass}
	v, err := f.chat.UpdateTrackers(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := f.model.lastRequest()["grammar"].(string); !strings.Contains(g, `"\"position\":" ws strnull`) {
		t.Errorf("grammar = %q", g)
	}
	// Odo arrived and was placed in the same pass.
	for name, want := range map[string]string{"Mira": "seated by the window", "You": "on a stool at the bar", "Odo": "leaning on the bar"} {
		if got := trackerByName(v, name).State.Position; got != want {
			t.Errorf("%s at %q, want %q", name, got, want)
		}
	}
	cv, _ := f.chat.View(f.ctx, f.world.ID)
	if entry(cv.Cast, "Odo").Position != "leaning on the bar" {
		t.Errorf("cast = %+v", entry(cv.Cast, "Odo"))
	}

	// The next prompt carries them, at the anchor.
	f.model.replies = []string{"Mira nods."}
	f.chat.Send(f.ctx, f.world.ID, "Hello.", mira.ID)
	msgs, _ := json.Marshal(f.model.lastRequest()["messages"])
	for _, want := range []string{"- You: on a stool at the bar", "- Mira: seated by the window", "- Odo: leaning on the bar"} {
		if !strings.Contains(string(msgs), want) {
			t.Errorf("prompt misses %q: %s", want, msgs)
		}
	}

	// Undo takes them back.
	v, _ = f.chat.UndoTrackers(f.ctx, f.world.ID)
	if p := trackerByName(v, "Mira").State.Position; p != "" {
		t.Errorf("after undo mira at %q", p)
	}
	f.model.picks = []string{pass}
	f.chat.UpdateTrackers(f.ctx, f.world.ID)

	// Leaving and coming back later forgets where she was; Odo, who stayed, keeps his.
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, false)
	f.model.replies = []string{"The fire crackles."}
	f.chat.Send(f.ctx, f.world.ID, "I wait.", NarratorID)
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	v, _ = f.chat.Trackers(f.ctx, f.world.ID)
	if p := trackerByName(v, "Mira").State.Position; p != "" {
		t.Errorf("mira came back still %q", p)
	}
	if p := trackerByName(v, "Odo").State.Position; p != "leaning on the bar" {
		t.Errorf("odo at %q", p)
	}

	// A hand edit holds from now; saving again without changing it keeps it as it is.
	in := StateInput{Position: "  at the bar,  beside Odo "}
	if v, err = f.chat.SaveState(f.ctx, f.world.ID, mira.ID, in); err != nil || trackerByName(v, "Mira").State.Position != "at the bar, beside Odo" {
		t.Fatalf("hand edit: %v %+v", err, trackerByName(v, "Mira").State)
	}
	odo := trackerByName(v, "Odo")
	states, _ := f.st.States(f.ctx, f.world.ID)
	before := states[odo.ID]
	f.chat.SaveState(f.ctx, f.world.ID, odo.ID, StateInput{Position: odo.State.Position, Mood: "busy"})
	states, _ = f.st.States(f.ctx, f.world.ID)
	if after := states[odo.ID]; after.PositionIdx != before.PositionIdx || after.Position != before.Position || after.Mood != "busy" {
		t.Errorf("unchanged position restamped: %+v -> %+v", before, after)
	}

	// Travel opens a new scene: nobody's old position holds there.
	a, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Inn", "", 0, 0)
	b, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Docks", "", 0, 0)
	f.st.Connect(f.ctx, f.world.ID, a.ID, b.ID, 10)
	f.chat.Travel(f.ctx, f.world.ID, a.ID, nil) // a scene with no place only gets one
	if v, _ = f.chat.Trackers(f.ctx, f.world.ID); trackerByName(v, "You").State.Position == "" {
		t.Error("placing the scene on the map hid positions")
	}
	if _, err := f.chat.Travel(f.ctx, f.world.ID, b.ID, []string{odo.ID}); err != nil {
		t.Fatal(err)
	}
	v, _ = f.chat.Trackers(f.ctx, f.world.ID)
	if p, o := trackerByName(v, "You").State.Position, trackerByName(v, "Odo").State.Position; p != "" || o != "" {
		t.Errorf("after travel: you %q, odo %q", p, o)
	}
	f.model.replies = []string{"Gulls cry."}
	f.chat.Send(f.ctx, f.world.ID, "I look around.", NarratorID)
	if msgs, _ := json.Marshal(f.model.lastRequest()["messages"]); strings.Contains(string(msgs), "Where everyone is") {
		t.Errorf("stale positions in the prompt: %s", msgs)
	}
}

func TestPositionsOffKeepsThemOutOfThePrompt(t *testing.T) {
	f := newChatFixture(t)
	saveTrackerOptions(f.ctx, f.st, TrackerOptions{Positions: true})
	f.model.replies = []string{"The tide turns."}
	f.chat.Send(f.ctx, f.world.ID, "I sit on the pier.", NarratorID)
	f.model.picks = []string{`{"characters": [{"name": "You", "position": "sitting on the pier"}]}`}
	f.chat.UpdateTrackers(f.ctx, f.world.ID)

	saveTrackerOptions(f.ctx, f.st, TrackerOptions{})
	f.model.replies = []string{"Waves."}
	f.chat.Send(f.ctx, f.world.ID, "I wait.", NarratorID)
	if msgs, _ := json.Marshal(f.model.lastRequest()["messages"]); strings.Contains(string(msgs), prompt.PositionsHeader[:20]) {
		t.Errorf("positions sent while off: %s", msgs)
	}
}
