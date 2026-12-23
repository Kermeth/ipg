package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ipg/internal/llm"
)

const lateClockDelta = `{"minutes":17,"characters":[],"arrived":[],"left":[]}`

func checkStoryTime(t *testing.T, f *chatFixture, want int) {
	t.Helper()
	w, err := f.st.World(f.ctx, f.world.ID)
	must(t, err)
	if w.Clock != want {
		t.Fatalf("story time=%d, want %d", w.Clock, want)
	}
}

func TestClockSetAfterTracker(t *testing.T) {
	f, _ := trackedReply(t)
	ctx, w := f.ctx, f.world.ID
	_, err := f.chat.SetClock(ctx, w, ClockInput{Day: 1, Hour: 20, Minute: 15, CalendarStart: "2026-03-15"})
	must(t, err)
	f.model.replies = []string{"The gate stays shut."}
	_, err = f.chat.Regenerate(ctx, w)
	must(t, err)
	if !strings.Contains(f.model.lastPrompt(), "20:15") {
		t.Error("rewrite preview subtracted time from an absolute clock setting")
	}
	checkStoryTime(t, f, 1215)
	f.model.picks = []string{lateClockDelta}
	_, err = f.chat.UpdateTrackers(ctx, w)
	must(t, err)
	checkStoryTime(t, f, 1215)
}

func TestClockSetCutsTrackerBacklog(t *testing.T) {
	f := newChatFixture(t)
	ctx, w := f.ctx, f.world.ID
	unreadLines(t, f, 2)
	_, err := f.chat.SetClock(ctx, w, ClockInput{Day: 1, Hour: 20, Minute: 15})
	must(t, err)
	unreadLines(t, f, 1)
	f.model.picks = []string{lateClockDelta, lateClockDelta}
	v, err := f.chat.UpdateTrackers(ctx, w)
	must(t, err)
	if v.Unread != 1 || strings.Contains(f.model.lastPrompt(), "20:15") {
		t.Errorf("the earlier request reached beyond a hand edit, unread=%d", v.Unread)
	}
	checkStoryTime(t, f, 1215)
	v, err = f.chat.UpdateTrackers(ctx, w)
	must(t, err)
	if v.Unread != 0 || !strings.Contains(f.model.lastPrompt(), "20:15") {
		t.Fatal("later request did not see the new time")
	}
	checkStoryTime(t, f, 1232)
	// A relative jump stays additive. Undo removes just the tracker's 17.
	_, err = f.chat.AdvanceClock(ctx, w, 30)
	must(t, err)
	for range 2 {
		_, err = f.chat.UndoTrackers(ctx, w)
		must(t, err)
		checkStoryTime(t, f, 1245)
	}
}

func TestClockSetDuringTrackerCall(t *testing.T) {
	f := newChatFixture(t)
	ctx, id := f.ctx, f.world.ID
	unreadLines(t, f, 1)
	// The panel remains usable during inference. Change the time after
	// the request has been built but before the result is applied.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		if _, err := f.chat.SetClock(ctx, id, ClockInput{Day: 1, Hour: 20, Minute: 15}); err != nil {
			t.Error(err)
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, lateClockDelta)
	}))
	defer srv.Close()
	client, err := llm.New(llm.Config{BaseURL: srv.URL})
	must(t, err)
	f.chat.settings.client = client
	f.chat.settings.remember(client, llm.Info{Kobold: true}, nil)
	v, err := f.chat.UpdateTrackers(ctx, id)
	must(t, err)
	checkStoryTime(t, f, 1215)
	if v.Unread != 0 || !v.CanUndo || len(v.Changes) != 0 {
		t.Fatal("the pass should finish without charging the old minutes")
	}
	_, err = f.chat.UndoTrackers(ctx, id)
	must(t, err)
	checkStoryTime(t, f, 1215)
}
