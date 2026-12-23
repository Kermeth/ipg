package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

const noTrackerChanges = `{"minutes":0,"characters":[],"arrived":[],"left":[]}`

func unreadLines(t *testing.T, f *chatFixture, n int) []store.Message {
	t.Helper()
	sc, err := f.st.OpenScene(f.ctx, f.world.ID)
	must(t, err)
	var msgs []store.Message
	must(t, f.st.Atomic(f.ctx, func(tx *store.Store) error {
		for i := range n {
			m, err := tx.AppendMessage(f.ctx, store.NewMessage{WorldID: f.world.ID, SceneID: sc.ID,
				Role: store.RoleNarrator, Swipes: []string{fmt.Sprintf("signal-%04d", i)}})
			if err != nil {
				return err
			}
			msgs = append(msgs, m)
		}
		return nil
	}))
	return msgs
}

func TestTrackerBacklogStartsAtCursorAndUndoesOneBatch(t *testing.T) {
	f := newChatFixture(t)
	ctx, id := f.ctx, f.world.ID
	lines := unreadLines(t, f, loadWindow+12)
	must(t, f.st.DeleteMessage(ctx, lines[2].ID))
	f.model.picks = []string{noTrackerChanges, noTrackerChanges}
	for i := range 2 {
		v, err := f.chat.UpdateTrackers(ctx, id)
		must(t, err)
		want := len(lines) - 1 - (i+1)*prompt.TrackerNewLines
		if v.Unread != want {
			t.Fatalf("batch %d left %d unread, want %d", i, v.Unread, want)
		}
		_, fresh, ok := strings.Cut(f.model.lastPrompt(), "NEW lines:")
		if !ok || strings.Count(fresh, "signal-") != prompt.TrackerNewLines {
			t.Fatalf("wrong batch size: %s", fresh)
		}
		for j := range prompt.TrackerNewLines {
			pos := i*prompt.TrackerNewLines + j
			if pos >= 2 {
				pos++ // deleted message left a gap
			}
			if !strings.Contains(fresh, lines[pos].Content) {
				t.Fatalf("batch %d missed %d: %s", i, pos, fresh)
			}
		}
	}
	v, err := f.chat.UndoTrackers(ctx, id)
	must(t, err)
	if v.Unread != len(lines)-1-prompt.TrackerNewLines {
		t.Fatalf("undo left %d unread", v.Unread)
	}
}

func TestTrackerCatchUpIsBoundedAndResumesAfterFailure(t *testing.T) {
	f := newChatFixture(t)
	ctx, id := f.ctx, f.world.ID
	unreadLines(t, f, 3*prompt.TrackerNewLines+1)
	must(t, saveTrackerOptions(ctx, f.st, TrackerOptions{Auto: true, Time: true}))
	run := func(replies []string, want int) {
		t.Helper()
		f.model.picks = replies
		calls := len(f.model.requests)
		f.chat.scheduleBackground(id)
		f.chat.queue.idle()
		v, err := f.chat.Trackers(ctx, id)
		must(t, err)
		if got := len(f.model.requests) - calls; got != len(replies) || v.Unread != want {
			t.Fatalf("calls=%d unread=%d, want %d and %d", got, v.Unread, len(replies), want)
		}
	}
	run([]string{noTrackerChanges, "invalid"}, 2*prompt.TrackerNewLines+1)
	run([]string{noTrackerChanges, noTrackerChanges}, 1)
	run([]string{noTrackerChanges}, 0)
	run(nil, 0)
}

func TestTrackerPreemptionKeepsOnlyCommittedBatch(t *testing.T) {
	f := newChatFixture(t)
	ctx, id := f.ctx, f.world.ID
	unreadLines(t, f, 12)
	must(t, saveTrackerOptions(ctx, f.st, TrackerOptions{Auto: true, Time: true}))
	var calls atomic.Int32
	second := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		switch calls.Add(1) {
		case 2:
			close(second)
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		case 3:
			if !strings.Contains(string(body), "signal-0008") || !strings.Contains(string(body), "signal-0011") {
				t.Error("retry did not contain the interrupted batch")
			}
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, noTrackerChanges)
	}))
	defer srv.Close()
	defer close(release)
	client, err := llm.New(llm.Config{BaseURL: srv.URL})
	must(t, err)
	f.chat.settings.client = client
	f.chat.settings.remember(client, llm.Info{Kobold: true}, nil)
	f.chat.scheduleBackground(id)
	select {
	case <-second:
	case <-time.After(5 * time.Second):
		t.Fatal("second batch did not start")
	}
	must(t, f.chat.queue.run(ctx, id, func(context.Context) error { return nil }))
	v, err := f.chat.Trackers(ctx, id)
	must(t, err)
	if v.Unread != 4 || len(v.Changes) != 1 {
		t.Fatalf("interrupted at unread=%d changes=%d", v.Unread, len(v.Changes))
	}
	f.chat.scheduleBackground(id)
	f.chat.queue.idle()
	v, err = f.chat.Trackers(ctx, id)
	must(t, err)
	w, err := f.st.World(ctx, id)
	must(t, err)
	if v.Unread != 0 || calls.Load() != 3 || len(v.Changes) != 2 || w.Clock-f.world.Clock != 12 {
		t.Fatalf("resumed at unread=%d calls=%d changes=%d minutes=%d", v.Unread, calls.Load(), len(v.Changes), w.Clock-f.world.Clock)
	}
}

func TestTrackerCatchUpDoesNotMoveCurrentCastFromOldScene(t *testing.T) {
	f := newChatFixture(t)
	ctx, id := f.ctx, f.world.ID
	mira := f.npc(t, "Mira", "")
	odo := f.npc(t, "Odo", "")
	_, err := f.chat.SetPresent(ctx, id, mira.ID, true)
	must(t, err)
	unreadLines(t, f, 2)
	newScene, err := f.st.StartScene(ctx, id, "")
	must(t, err)
	must(t, joinScene(ctx, f.st, id, newScene, odo.ID))
	_, err = f.st.AppendMessage(ctx, store.NewMessage{WorldID: id, SceneID: newScene.ID, Role: store.RoleSystem, Swipes: []string{"Travel"}})
	must(t, err)
	_, err = f.st.AppendMessage(ctx, store.NewMessage{WorldID: id, SceneID: newScene.ID, Role: store.RoleNarrator, Swipes: []string{"Mira leaves the tavern."}})
	must(t, err)
	f.model.picks = []string{
		`{"minutes":30,"characters":[{"name":"Mira","gained":["token"]}],"arrived":["Mira"],"left":["Odo"]}`,
		`{"minutes":120,"characters":[],"arrived":[],"left":[]}`,
	}
	start, err := f.st.World(ctx, id)
	must(t, err)
	v, err := f.chat.UpdateTrackers(ctx, id)
	must(t, err)
	if v.Unread != 1 || strings.Contains(f.model.lastPrompt(), "Mira leaves the tavern.") {
		t.Fatal("the old batch crossed a journey")
	}
	m := trackerByName(v, "Mira")
	if m.Present || !trackerByName(v, "Odo").Present || len(m.State.Inventory) != 1 || m.State.Inventory[0] != "token" {
		t.Fatal("a past change should reach its original recipient without changing today's cast")
	}
	v, err = f.chat.UpdateTrackers(ctx, id)
	must(t, err)
	end, err := f.st.World(ctx, id)
	must(t, err)
	if v.Unread != 0 || end.Clock != start.Clock || strings.Contains(f.model.lastPrompt(), "signal-") {
		t.Fatalf("arrival inherited old lines or repeated time: unread=%d clock delta=%d", v.Unread, end.Clock-start.Clock)
	}
}
