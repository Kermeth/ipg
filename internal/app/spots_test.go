package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSpotsGrowWithThePassAndTellMemoryWhoWasApart(t *testing.T) {
	f := newChatFixture(t)
	saveTrackerOptions(f.ctx, f.st, TrackerOptions{Presence: true, Positions: true})
	mira := f.npc(t, "Mira", "")
	odo := f.npc(t, "Odo", "")
	inn, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Gilded Eel", "", 0, 0)
	if _, err := f.chat.Travel(f.ctx, f.world.ID, inn.ID, nil); err != nil { // a scene with no place only gets one
		t.Fatal(err)
	}
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	f.chat.SetPresent(f.ctx, f.world.ID, odo.ID, true)
	f.model.replies = []string{"Odo polishes the bar. Mira sits alone at the corner table."}
	cv, _ := f.chat.Send(f.ctx, f.world.ID, "I take a stool.", NarratorID)
	read := cv.Messages[len(cv.Messages)-1]

	pass := `{"minutes": 0, "characters": [
		{"name": "You", "spot": "bar", "position": "on a stool"},
		{"name": "Odo", "spot": "The Bar", "position": "polishing it"},
		{"name": "Mira", "spot": "corner table", "position": "alone"}],
		"arrived": [], "left": []}`
	f.model.picks = []string{pass}
	v, err := f.chat.UpdateTrackers(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(v.Spots, "|") != "bar|corner table" {
		t.Errorf("spots = %v", v.Spots)
	}
	if s := trackerByName(v, "Odo").State.Spot; s != "bar" {
		t.Errorf("odo at %q", s)
	}
	raw, _ := f.st.MessageSpots(f.ctx, read.ID)
	var at map[string]string
	if json.Unmarshal([]byte(raw), &at) != nil || at["Mira"] != "corner table" || at["You"] != "bar" {
		t.Errorf("recorded spots = %q", raw)
	}

	// Undo takes back the spots it found and the record.
	v, _ = f.chat.UndoTrackers(f.ctx, f.world.ID)
	if raw, _ := f.st.MessageSpots(f.ctx, read.ID); len(v.Spots) != 0 || raw != "" || trackerByName(v, "Mira").State.Spot != "" {
		t.Errorf("after undo: spots %v record %q mira %q", v.Spots, raw, trackerByName(v, "Mira").State.Spot)
	}
	f.model.picks = []string{pass}
	f.chat.UpdateTrackers(f.ctx, f.world.ID)

	// The story prompt names the parts of the place and who is in which.
	f.model.replies = []string{"Odo leans in."}
	f.chat.Send(f.ctx, f.world.ID, "*I murmur to Odo.* Is she trustworthy?", odo.ID)
	msgs, _ := json.Marshal(f.model.lastRequest()["messages"])
	for _, want := range []string{"Parts of this place: bar, corner table.", "- Mira: corner table · alone", "- Odo: bar · polishing it"} {
		if !strings.Contains(string(msgs), want) {
			t.Errorf("prompt misses %q: %s", want, msgs)
		}
	}

	// Memory is told who was where, and that quiet words do not carry across the room.
	ms := NewMemoryService(f.chat)
	f.model.picks = []string{`{"events": [{"text": "You asked Odo quietly whether Mira could be trusted.", "kind": "dialogue", "importance": 5, "persist": false, "characters": ["Odo"], "witnesses": ["You", "Odo"], "keywords": []}], "new_people": [], "new_places": []}`}
	mv, err := ms.ExtractNow(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	ex, _ := json.Marshal(f.model.lastRequest()["messages"])
	for _, want := range []string{"Where they were in the place: ", "You: bar", "Mira: corner table", "Odo: bar", "- Earshot:"} {
		if !strings.Contains(string(ex), want) {
			t.Errorf("extraction misses %q: %s", want, ex)
		}
	}
	if len(mv.Events) != 1 || containsID(mv.Events[0].Witnesses, mira.ID) {
		t.Errorf("events = %+v", mv.Events)
	}

	// A hand edit takes the place's spelling, or adds the spot it names.
	v, _ = f.chat.SaveState(f.ctx, f.world.ID, mira.ID, StateInput{Spot: "BAR", Position: "beside Odo"})
	if s := trackerByName(v, "Mira").State.Spot; s != "bar" {
		t.Errorf("hand edit spot = %q", s)
	}
	v, _ = f.chat.SaveState(f.ctx, f.world.ID, odo.ID, StateInput{Spot: "hearth"})
	if strings.Join(v.Spots, "|") != "bar|corner table|hearth" || trackerByName(v, "Odo").State.Position != "" {
		t.Errorf("hand-added spot: %v, odo %+v", v.Spots, trackerByName(v, "Odo").State)
	}

	// The map edits them by hand: blanks and repeats go.
	maps := NewMapService(f.st, f.chat.queue)
	if _, err := maps.SetSpots(f.ctx, f.world.ID, inn.ID, []string{" bar ", "", "Bar", "back  room"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := f.st.Location(f.ctx, inn.ID); strings.Join(l.Spots, "|") != "bar|back room" {
		t.Errorf("map spots = %v", l.Spots)
	}
}

func TestExitsSayWhichWayAndTheAbsentAreNamed(t *testing.T) {
	f := newChatFixture(t)
	mira := f.npc(t, "Mira", "")
	f.npc(t, "Stranger", "") // never met, nothing tracked: not named
	inn, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Gilded Eel", "", 500, 300)
	market, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Market", "", 500, 100)
	docks, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Docks", "", 700, 500)
	f.st.Connect(f.ctx, f.world.ID, inn.ID, market.ID, 10)
	f.st.Connect(f.ctx, f.world.ID, inn.ID, docks.ID, 20)
	f.chat.Travel(f.ctx, f.world.ID, inn.ID, nil)
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, false)

	f.model.replies = []string{"The fire crackles."}
	f.chat.Send(f.ctx, f.world.ID, "I wait.", NarratorID)
	msgs, _ := json.Marshal(f.model.lastRequest()["messages"])
	for _, want := range []string{"Market (north, 10 minutes)", "Docks (south-east, 20 minutes)", "Not here: Mira ("} {
		if !strings.Contains(string(msgs), want) {
			t.Errorf("prompt misses %q: %s", want, msgs)
		}
	}
	if strings.Contains(string(msgs), "Stranger") {
		t.Errorf("a stranger is named: %s", msgs)
	}
}
