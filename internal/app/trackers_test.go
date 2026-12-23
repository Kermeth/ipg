package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"ipg/internal/apperr"
)

const trackerAnswer = `{"minutes": 5, "characters": [
	{"name": "Mira", "outfit": null, "gained": ["letter"], "lost": [], "mood": "anxious", "relation": "reluctant ally", "closeness": 1},
	{"name": "You", "outfit": "wet cloak", "gained": ["lantern"], "lost": [], "mood": null, "relation": null, "closeness": 0}],
	"arrived": ["Odo"], "left": []}`

func trackerByName(v TrackerView, name string) TrackedCharacter {
	for _, c := range v.Characters {
		if c.Name == name {
			return c
		}
	}
	return TrackedCharacter{}
}

func TestTrackerPassAppliesAndUndoes(t *testing.T) {
	f := newChatFixture(t)
	mira := f.npc(t, "Mira", "")
	f.npc(t, "Odo", "")
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	f.model.replies = []string{"Mira hands you a letter. Odo bursts in."}
	f.chat.Send(f.ctx, f.world.ID, "I light a lantern.", NarratorID)

	f.model.picks = []string{trackerAnswer}
	v, err := f.chat.UpdateTrackers(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	req := f.model.lastRequest()
	if g, _ := req["grammar"].(string); !strings.Contains(g, `arrivedname ::= "\"Odo\""`) {
		t.Errorf("tracker grammar = %q", g)
	}
	m := trackerByName(v, "Mira")
	if m.State.Mood != "anxious" || m.State.Relation != "reluctant ally" || m.State.Closeness != 1 || m.State.Inventory[0] != "letter" {
		t.Errorf("mira = %+v", m.State)
	}
	if p := trackerByName(v, "You"); p.State.Outfit != "wet cloak" || p.State.Inventory[0] != "lantern" {
		t.Errorf("player = %+v", p.State)
	}
	if !trackerByName(v, "Odo").Present || v.Unread != 0 || !v.CanUndo || len(v.Changes) != 1 {
		t.Errorf("view = present %v unread %d undo %v changes %d", trackerByName(v, "Odo").Present, v.Unread, v.CanUndo, len(v.Changes))
	}
	cv, _ := f.chat.View(f.ctx, f.world.ID)
	if cv.Clock.Minutes != 480+5 {
		t.Errorf("clock = %d", cv.Clock.Minutes)
	}

	// The next reply's prompt carries the state.
	f.model.replies = []string{"Odo nods. Mira slips out the door."}
	f.chat.Send(f.ctx, f.world.ID, "Hello Odo.", NarratorID)
	msgs, _ := json.Marshal(f.model.lastRequest()["messages"])
	for _, want := range []string{
		"Mira — mood: anxious; toward You: reluctant ally (closeness +1/10); carrying: letter",
		"You — wearing: wet cloak; carrying: lantern",
	} {
		if !strings.Contains(string(msgs), want) {
			t.Errorf("prompt missing %q: %s", want, msgs)
		}
	}

	// A pass over that reply, then regenerating it, undoes the pass before writing a new swipe.
	f.model.picks = []string{`{"minutes": 30, "characters": [{"name": "Odo", "mood": "grim"}], "arrived": [], "left": ["Mira"]}`}
	if _, err := f.chat.UpdateTrackers(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	cv, _ = f.chat.View(f.ctx, f.world.ID)
	if cv.Clock.Minutes != 515 || entry(cv.Cast, "Mira").Present {
		t.Fatalf("second pass: clock %d mira present %v", cv.Clock.Minutes, entry(cv.Cast, "Mira").Present)
	}
	f.model.replies = []string{"Odo smiles."}
	if _, err := f.chat.Regenerate(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	v, _ = f.chat.Trackers(f.ctx, f.world.ID)
	cv, _ = f.chat.View(f.ctx, f.world.ID)
	if cv.Clock.Minutes != 485 || !entry(cv.Cast, "Mira").Present || trackerByName(v, "Odo").State.Mood != "" || v.Unread != 2 {
		t.Errorf("after regenerate: clock %d mira %v odo %+v unread %d", cv.Clock.Minutes, entry(cv.Cast, "Mira").Present, trackerByName(v, "Odo").State, v.Unread)
	}

	// Undo by hand takes the first pass back too.
	v, err = f.chat.UndoTrackers(f.ctx, f.world.ID)
	if err != nil || trackerByName(v, "Mira").State.Mood != "" || trackerByName(v, "Odo").Present || v.CanUndo {
		t.Errorf("undo: %v mira %+v odo present %v", err, trackerByName(v, "Mira").State, trackerByName(v, "Odo").Present)
	}
	if _, err := f.chat.UndoTrackers(f.ctx, f.world.ID); apperr.CodeOf(err) != apperr.CodeNothingToRetry {
		t.Errorf("undo with nothing left: %v", err)
	}
}

// Undoing a pass that changed a character deleted since must not fail: deleting the reply
// the pass read once reported a foreign key error.
func TestUndoSkipsADeletedCharacter(t *testing.T) {
	f := newChatFixture(t)
	mira := f.npc(t, "Mira", "")
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	f.model.replies = []string{"Mira frowns."}
	f.chat.Send(f.ctx, f.world.ID, "Hello.", NarratorID)
	f.model.picks = []string{`{"minutes": 2, "characters": [{"name": "Mira", "mood": "cross"}], "arrived": [], "left": []}`}
	if _, err := f.chat.UpdateTrackers(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.chars.Delete(f.ctx, mira.ID, false); err != nil {
		t.Fatal(err)
	}
	cv, _ := f.chat.View(f.ctx, f.world.ID)
	last := cv.Messages[len(cv.Messages)-1]
	if _, err := f.chat.Delete(f.ctx, f.world.ID, last.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if v, _ := f.chat.Trackers(f.ctx, f.world.ID); v.CanUndo {
		t.Error("the pass was not undone")
	}
}

func TestTrackerPassRunsInTheBackgroundAfterAReply(t *testing.T) {
	f := newChatFixture(t)
	mira := f.npc(t, "Mira", "")
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	saveTrackerOptions(f.ctx, f.st, TrackerOptions{Auto: true, Time: true, Wardrobe: true, Relations: false, Presence: true})
	f.model.replies = []string{"She frowns."}
	f.model.picks = []string{`{"minutes": 2, "characters": [{"name": "Mira", "mood": "cross", "gained": ["coin"]}], "arrived": [], "left": []}`}
	f.chat.Send(f.ctx, f.world.ID, "I take her coin.", NarratorID)
	f.chat.queue.idle()

	v, _ := f.chat.Trackers(f.ctx, f.world.ID)
	m := trackerByName(v, "Mira").State
	// Relations are off: the mood is dropped, the coin is kept.
	if m.Mood != "" || len(m.Inventory) != 1 || v.Unread != 0 {
		t.Errorf("mira = %+v unread %d", m, v.Unread)
	}
	var sawBackground bool
	for _, e := range f.events {
		if cs, ok := e.(ChatState); ok && cs.Background && cs.State != "idle" {
			sawBackground = true
		}
	}
	if !sawBackground {
		t.Error("the background pass was not reported as background")
	}
}

func TestHandEditsAreClamped(t *testing.T) {
	f := newChatFixture(t)
	mira := f.npc(t, "Mira", "")
	v, err := f.chat.SaveState(f.ctx, f.world.ID, mira.ID, StateInput{
		Outfit: "  green   dress ", Inventory: []string{"knife", " ", "rope"}, Mood: "calm", Relation: "friend", Closeness: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := trackerByName(v, "Mira").State; s.Outfit != "green dress" || len(s.Inventory) != 2 || s.Closeness != 10 {
		t.Errorf("state = %+v", s)
	}
	cv, _ := f.chat.View(f.ctx, f.world.ID)
	v, _ = f.chat.SaveState(f.ctx, f.world.ID, cv.PlayerID, StateInput{Relation: "self", Closeness: 3})
	if s := trackerByName(v, "You").State; s.Relation != "" || s.Closeness != 0 {
		t.Errorf("player relation kept: %+v", s)
	}
}

func TestForegroundWorkPreemptsBackground(t *testing.T) {
	q := NewModelQueue()
	started := make(chan struct{})
	stopped := make(chan struct{})
	q.runBackground("w", time.Minute, func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	})
	<-started
	if q.foregroundBusy() || !q.backgroundFor("w") {
		t.Fatal("a background job should not count as the user waiting")
	}
	ran := false
	done := make(chan error, 1)
	go func() {
		done <- q.run(context.Background(), "w", func(context.Context) error { ran = true; return nil })
	}()
	select {
	case err := <-done:
		if err != nil || !ran {
			t.Fatalf("foreground run: %v ran=%v", err, ran)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("foreground run waited on the background job")
	}
	select {
	case <-stopped:
	default:
		t.Error("background job was not stopped")
	}
	// A background job never starts while something else runs.
	block := make(chan struct{})
	go q.run(context.Background(), "w", func(context.Context) error { <-block; return nil })
	for !q.q.Busy() {
		time.Sleep(time.Millisecond)
	}
	q.runBackground("w", time.Minute, func(context.Context) error { t.Error("background started over a turn"); return nil })
	close(block)
}

// Passes over nothing but journeys succeed quietly. (They once reported a failure: a nil
// storage error wrapped into a non-nil one.)
func TestPassesOverOnlyJourneysSucceed(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	ids := threePlaces(t, f, m)
	f.chat.Travel(f.ctx, f.world.ID, ids["Tavern"], nil)
	if _, err := f.chat.Travel(f.ctx, f.world.ID, ids["Market"], nil); err != nil {
		t.Fatal(err)
	}
	v, err := f.chat.UpdateTrackers(f.ctx, f.world.ID)
	if err != nil || v.Unread != 0 {
		t.Errorf("tracker pass over a journey: %v unread=%d", err, v.Unread)
	}
	mv, err := NewMemoryService(f.chat).ExtractNow(f.ctx, f.world.ID)
	if err != nil || mv.Status.Unread != 0 || len(mv.Events) != 0 {
		t.Errorf("extraction over a journey: %v %+v", err, mv.Status)
	}
	if len(f.model.requests) != 0 {
		t.Errorf("journeys cost %d model calls", len(f.model.requests))
	}
}

func TestBackgroundWorkIsLogged(t *testing.T) {
	f := newChatFixture(t)
	fourExchanges(t, f)
	saveTrackerOptions(f.ctx, f.st, TrackerOptions{Auto: true, Time: true, Wardrobe: true, Relations: true, Presence: true})
	mo := loadMemoryOptions(f.ctx, f.st)
	mo.Auto, mo.Meanwhile = true, false
	saveMemoryOptions(f.ctx, f.st, mo)

	// One run: eight unread lines, then two more, then memory extraction.
	f.model.replies = []string{"Rain."}
	f.model.picks = []string{
		`{"minutes": 10, "characters": [{"name": "Mira", "mood": "tense"}], "arrived": [], "left": []}`,
		noTrackerChanges,
		extraction,
	}
	f.chat.Send(f.ctx, f.world.ID, "Wait.", NarratorID)
	f.chat.queue.idle()
	v, _ := f.chat.Activity(f.ctx, f.world.ID)
	if len(v.Entries) != 4 {
		t.Fatalf("entries = %+v", v.Entries)
	}
	emb, mem, extra, trk := v.Entries[0], v.Entries[1], v.Entries[2], v.Entries[3] // newest first
	if extra.Kind != KindTrackers || extra.Code != "trackersTime" || extra.M != 2 || extra.MsgIdx != 9 || trk.MsgIdx != 7 {
		t.Errorf("tracker batch boundaries: %+v %+v", trk, extra)
	}
	if trk.Kind != KindTrackers || trk.Code != "trackersChanged" || trk.N != 1 || trk.M != 10 || trk.Status != "done" {
		t.Errorf("tracker entry = %+v", trk)
	}
	if mem.Kind != KindMemory || mem.Code != "remembered" || mem.N != 2 || mem.From != 0 || mem.To != 7 || mem.M != 2 {
		t.Errorf("memory entry = %+v", mem)
	}
	if emb.Kind != KindEmbed || emb.Code != "embedded" || emb.N != 2 {
		t.Errorf("embed entry = %+v", emb)
	}
	if v.Running {
		t.Error("still running after idle")
	}

	// A pass the model answers with nonsense is logged as failed, with why.
	f.model.replies = []string{"Thunder."}
	f.model.picks = []string{"I am not JSON."}
	f.chat.Send(f.ctx, f.world.ID, "Listen.", NarratorID)
	f.chat.queue.idle()
	v, _ = f.chat.Activity(f.ctx, f.world.ID)
	if e := v.Entries[0]; e.Kind != KindTrackers || e.Status != "failed" || e.ErrorCode != "ERR_LLM_BAD_RESPONSE" {
		t.Errorf("failure entry = %+v", e)
	}
	var sawEvent bool
	for _, e := range f.events {
		if _, ok := e.(ActivityUpdated); ok {
			sawEvent = true
		}
	}
	if !sawEvent {
		t.Error("no activity event")
	}
}
