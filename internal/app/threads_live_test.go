package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/store"
)

// TestLiveThreads runs the open-threads passes against a real server on a scripted story: a
// calm control exchange (nothing should open), a rumour and a promise (both should open), lines
// that move one on and settle the other, a meanwhile pass that plants a rumour, and a narrator
// reply with that rumour on offer. It logs what the model did; it only fails on errors.
func TestLiveThreads(t *testing.T) {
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
	saveTrackerOptions(ctx, st, TrackerOptions{Time: true, Wardrobe: true, Relations: true, Presence: true, Threads: true, Seeds: true})
	chat := NewChatService(st, settings, NewModelQueue())

	w, _ := st.CreateWorld(ctx, "Varra", "A trade kingdom of caravans, lakes and old relics.")
	aria, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aria", Description: "A sellsword looking for work."}, "")
	st.SetPlayer(ctx, w.ID, aria.ID)
	odo, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Odo", Description: "The barkeep of the Gilded Eel, friendly and nosy."}, "")
	mira, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Mira", Description: "A hooded informant working for the temple."}, "")
	eel, _ := st.CreateLocation(ctx, w.ID, "Gilded Eel", "A smoky tavern by the harbour.", 0, 0)
	lake, _ := st.CreateLocation(ctx, w.ID, "Mirror Lake", "A cold lake north of town, ringed by reeds.", 0, 0)
	temple, _ := st.CreateLocation(ctx, w.ID, "Temple", "The Temple of Varra.", 0, 0)
	road, _ := st.CreateLocation(ctx, w.ID, "North Road", "The caravan road.", 0, 0)
	st.Connect(ctx, w.ID, eel.ID, temple.ID, 15)
	st.Connect(ctx, w.ID, eel.ID, lake.ID, 60)
	st.Connect(ctx, w.ID, eel.ID, road.ID, 240)
	st.SetCharacterLocation(ctx, mira.ID, temple.ID)
	sc, _ := st.OpenScene(ctx, w.ID)
	st.SetSceneLocation(ctx, sc.ID, eel.ID)
	joinScene(ctx, st, w.ID, sc, aria.ID)
	joinScene(ctx, st, w.ID, sc, odo.ID)

	say := func(role, name, id, text string) {
		if _, err := st.AppendMessage(ctx, store.NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: role, SpeakerID: id, SpeakerName: name, Swipes: []string{text}}); err != nil {
			t.Fatal(err)
		}
	}
	dump := func(label string) {
		ups, _ := st.TrackerUpdates(ctx, w.ID, 1)
		if len(ups) > 0 {
			var d map[string]any
			json.Unmarshal([]byte(ups[0].Delta), &d)
			th, _ := json.Marshal(d["threads"])
			t.Logf("[%s] pass threads delta: %s", label, th)
		}
		ths, _ := st.Threads(ctx, w.ID)
		for _, th := range ths {
			t.Logf("[%s]   %-8s %-5s %q note=%q loc=%s", label, th.Status, th.Origin, th.Text, th.Note, th.LocationID)
		}
	}
	pass := func(label string) {
		if err := chat.track(ctx, w.ID, loadTrackerOptions(ctx, st).kinds()); err != nil {
			t.Fatalf("[%s] track: %v", label, err)
		}
		dump(label)
	}

	// 1. Control: small talk. Nothing should open.
	say(store.RolePlayer, "Aria", aria.ID, "I shake the rain off my cloak and take a stool at the bar. \"Evening. Something warm, if you have it.\"")
	say(store.RoleCharacter, "Odo", odo.ID, "Odo slides a mug of spiced cider across the counter. \"Two coppers. Filthy night for travelling, eh? Sit by the fire, dry off.\"")
	say(store.RolePlayer, "Aria", aria.ID, "I pay and wrap my hands around the mug. \"Thanks. Busy tonight?\"")
	say(store.RoleCharacter, "Odo", odo.ID, "\"Quiet enough. The fishermen went home early.\" He wipes down the counter.")
	pass("1 control")

	// 2. A rumour and a promise.
	say(store.RolePlayer, "Aria", aria.ID, "\"Early? Fishermen usually drink till dawn.\"")
	say(store.RoleCharacter, "Odo", odo.ID, "Odo leans closer and lowers his voice. \"Not since the Hensley boy went missing up at Mirror Lake. Folk say something big lives in that water now, drags boats under at night. Nobody's fishing after dark.\"")
	say(store.RolePlayer, "Aria", aria.ID, "\"Has anyone gone looking for him?\"")
	say(store.RoleCharacter, "Odo", odo.ID, "\"The reeve won't pay for it. Tell you what: you look into it, and I'll give you a room here free for a week. My word on it.\"")
	pass("2 hooks")

	// 3. One moves on, the other settles.
	say(store.RolePlayer, "Aria", aria.ID, "\"Deal. But first, the room. I'm soaked.\"")
	say(store.RoleCharacter, "Odo", odo.ID, "Odo hands over a heavy iron key. \"Upstairs, second door. The week starts tonight, as promised.\"")
	say(store.RolePlayer, "Aria", aria.ID, "\"And the lake. What did the Hensley boy go there for?\"")
	say(store.RoleCharacter, "Odo", odo.ID, "\"His mother says he went to check his eel traps. They found his boat this morning, split clean in half, with claw marks on the hull.\"")
	pass("3 progress")

	// 4. Scene change: Aria takes the north road; Mira is away at the temple. Meanwhile plants
	// a rumour only while fewer than 3 threads are open, so close all but one first if needed.
	ths, _ := st.Threads(ctx, w.ID)
	open := 0
	for _, th := range ths {
		if th.Status == store.ThreadOpen {
			open++
		}
	}
	t.Logf("[4] open threads before meanwhile: %d (seed wanted while < 3)", open)
	st.SetMeanwhileMark(ctx, w.ID, sc.ID, 480)
	next, _ := st.StartScene(ctx, w.ID, road.ID)
	st.SetCharacterLocation(ctx, aria.ID, road.ID)
	st.AdvanceClock(ctx, w.ID, 240)
	st.AppendMessage(ctx, store.NewMessage{WorldID: w.ID, SceneID: next.ID, Role: store.RoleSystem, Swipes: []string{"Aria travelled to North Road, taking 4 hours."}})
	ran, err := chat.meanwhile(ctx, w.ID)
	if err != nil {
		t.Fatalf("meanwhile: %v", err)
	}
	t.Logf("[4] meanwhile ran=%v", ran)
	dump("4 meanwhile")

	// 5. A real narrator reply with the rumour on offer, then a pass over it.
	if _, err := chat.Send(ctx, w.ID, "I walk the north road until dusk, then make camp beside a waystone and share my fire with a passing peddler.", NarratorID); err != nil {
		t.Fatalf("send: %v", err)
	}
	chat.queue.idle()
	msgs, _ := st.WorldMessages(ctx, w.ID)
	last := msgs[len(msgs)-1]
	t.Logf("[5] narrator reply:\n%s", last.Swipes[last.ActiveSwipe])
	st.SetTrackedIdx(ctx, w.ID, msgs[len(msgs)-3].Idx)
	pass("5 after reply")

	// 6. The seed comes up in so many words: the pass should mark it heard.
	if _, err := chat.Send(ctx, w.ID, "\"What else do folk say about that lake?\"", NarratorID); err != nil {
		t.Fatalf("send: %v", err)
	}
	chat.queue.idle()
	msgs, _ = st.WorldMessages(ctx, w.ID)
	st.SetTrackedIdx(ctx, w.ID, msgs[len(msgs)-3].Idx)
	nsc, _ := st.OpenScene(ctx, w.ID)
	seed := ""
	ths, _ = st.Threads(ctx, w.ID)
	for _, th := range ths {
		if th.Status == store.ThreadSeed {
			seed = strings.TrimSpace(strings.TrimPrefix(th.Text, "Rumour:"))
		}
	}
	t.Logf("[6] repeating the seed: %q", seed)
	st.AppendMessage(ctx, store.NewMessage{WorldID: w.ID, SceneID: nsc.ID, Role: store.RoleNarrator, Swipes: []string{
		"The peddler grins. \"Greedier talk, too. Heard it at the last village: " + seed + " Half the folk I meet want to go looking.\""}})
	pass("6 seed heard")
}
