package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"ipg/internal/apperr"
	"ipg/internal/llm"
	"ipg/internal/store"
)

const meanwhileTrip = `{"events":[
	{"text":"Mira bought some medicine.","characters":["Mira"],"witnesses":["Mira"],"importance":6,"persist":true},
	{"text":"Mira wrapped the medicine in a cloth.","characters":["Mira"],"witnesses":["Mira"],"importance":3,"persist":false}],
	"moves":[{"name":"Mira","to":"Tower"}],"rumour":{"text":"The apothecary is closing.","place":"Market"}}`

// The player has just travelled from the tavern to the docks. The first
// scene set the mark without spending a generation. Mira stayed at the market.
func meanwhileFixture(t *testing.T) (*chatFixture, map[string]string, store.Character, ChatView) {
	t.Helper()
	f := newChatFixture(t)
	ctx, id := f.ctx, f.world.ID
	m := NewMapService(f.st, f.chat.queue)
	ids := threePlaces(t, f, m)
	mira := f.npc(t, "Mira", "")
	_, err := m.PlaceCharacter(ctx, id, mira.ID, ids["Market"])
	must(t, err)
	v, err := f.chat.Travel(ctx, id, ids["Tavern"], nil)
	must(t, err)
	ran, err := f.chat.meanwhile(ctx, id)
	must(t, err)
	mark, clock, err := f.st.MeanwhileMark(ctx, id)
	must(t, err)
	if ran || len(f.model.requests) != 0 || mark != v.SceneID || clock != v.Clock.Minutes {
		t.Fatalf("first pass ran=%t calls=%d mark=%q clock=%d", ran, len(f.model.requests), mark, clock)
	}
	v, err = f.chat.Travel(ctx, id, ids["Docks"], nil)
	must(t, err)
	return f, ids, mira, v
}

func TestMeanwhileAtomicRetry(t *testing.T) {
	for _, step := range []struct{ name, trigger string }{
		{"second_event", "BEFORE INSERT ON events WHEN NEW.text LIKE '%wrapped%'"},
		{"witness", "BEFORE INSERT ON event_witnesses WHEN 1"},
		{"movement", "BEFORE UPDATE OF location_id ON characters WHEN 1"},
		{"replace_seed", "BEFORE INSERT ON threads WHEN 1"},
		{"mark", "BEFORE UPDATE OF meanwhile_scene ON worlds WHEN 1"},
	} {
		t.Run(step.name, func(t *testing.T) {
			f, ids, mira, v := meanwhileFixture(t)
			ctx, id := f.ctx, f.world.ID
			prev, clock, err := f.st.MeanwhileMark(ctx, id)
			must(t, err)
			old, err := f.st.AddThread(ctx, store.Thread{WorldID: id, Text: "An older rumour.", Status: store.ThreadSeed, Origin: store.ThreadFromSeed})
			must(t, err)
			// Advancing the clock by a minute later lets the same request succeed.
			_, err = f.st.DB().Exec(fmt.Sprintf(`CREATE TRIGGER interrupt_save %s AND (SELECT clock FROM worlds) = %d
				BEGIN SELECT RAISE(ABORT,'synthetic write failure'); END`, step.trigger, v.Clock.Minutes))
			must(t, err)
			f.model.picks = []string{meanwhileTrip, meanwhileTrip}
			f.events = nil
			check := func(done bool) {
				t.Helper()
				events, err := f.st.Events(ctx, id)
				must(t, err)
				indexed, err := f.st.SearchEvents(ctx, id, "medicine", 10)
				must(t, err)
				who, err := f.st.Character(ctx, mira.ID)
				must(t, err)
				threads, err := f.st.Threads(ctx, id)
				must(t, err)
				mark, at, err := f.st.MeanwhileMark(ctx, id)
				must(t, err)
				mem, trackers := 0, 0
				for _, e := range f.events {
					switch e.(type) {
					case MemoryUpdated:
						mem++
					case TrackersUpdated:
						trackers++
					}
				}
				n, place, scene, now, seed, updates := 0, ids["Market"], prev, clock, old.Text, 0
				if done {
					n, place, scene, now, seed, updates = 2, ids["Tower"], v.SceneID, v.Clock.Minutes+1, "The apothecary is closing.", 1
				}
				if len(events) != n || len(indexed) != n || who.LocationID != place || mark != scene || at != now ||
					mem != updates || trackers != updates || len(threads) != 1 || threads[0].Status != store.ThreadSeed ||
					threads[0].Text != seed || (!done && threads[0].ID != old.ID) {
					t.Errorf("done=%t events=%d indexed=%d location=%s mark=%s/%d updates=%d/%d threads=%+v",
						done, len(events), len(indexed), who.LocationID, mark, at, mem, trackers, threads)
				}
				for _, e := range events {
					if e.Origin != store.OriginMeanwhile || len(e.Witnesses) != 1 || e.Witnesses[0] != mira.ID || e.LocationID != ids["Market"] {
						t.Errorf("incorrect memory: %+v", e)
					}
				}
			}
			ran, err := f.chat.meanwhile(ctx, id)
			if !ran || apperr.CodeOf(err) != apperr.CodeStorage {
				t.Fatalf("failure at %s: ran=%t err=%v", step.name, ran, err)
			}
			check(false)
			must(t, f.st.AdvanceClock(ctx, id, 1))
			ran, err = f.chat.meanwhile(ctx, id)
			must(t, err)
			if !ran {
				t.Fatal("no retry")
			}
			check(true)
			ran, err = f.chat.meanwhile(ctx, id)
			must(t, err)
			if ran || len(f.model.requests) != 2 {
				t.Fatalf("after completion ran=%t calls=%d", ran, len(f.model.requests))
			}
			check(true)
		})
	}
}

func TestMeanwhilePreemption(t *testing.T) {
	f, ids, mira, v := meanwhileFixture(t)
	ctx, id := f.ctx, f.world.ID
	mark, clock, err := f.st.MeanwhileMark(ctx, id)
	must(t, err)
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		io.Copy(io.Discard, r.Body)
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, meanwhileTrip)
	}))
	defer srv.Close()
	defer close(release)
	client, err := llm.New(llm.Config{BaseURL: srv.URL})
	must(t, err)
	f.chat.settings.client = client
	f.chat.settings.remember(client, llm.Info{Kobold: true}, nil)
	run := func() {
		f.chat.queue.runBackground(id, 10*time.Second, func(ctx context.Context) error {
			f.chat.step(ctx, id, KindMeanwhile, func(ctx context.Context) error {
				_, err := f.chat.meanwhile(ctx, id)
				return err
			})
			return nil
		})
	}
	run()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("off-screen call did not start")
	}
	// The single SQLite connection stays available while waiting on the model.
	read, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err = f.st.World(read, id)
	must(t, err)
	must(t, f.chat.queue.run(ctx, id, func(context.Context) error { return nil }))
	got, at, err := f.st.MeanwhileMark(ctx, id)
	must(t, err)
	who, err := f.st.Character(ctx, mira.ID)
	must(t, err)
	events, err := f.st.Events(ctx, id)
	must(t, err)
	threads, err := f.st.Threads(ctx, id)
	must(t, err)
	log, err := f.chat.Activity(ctx, id)
	must(t, err)
	if got != mark || at != clock || who.LocationID != ids["Market"] || len(events)+len(threads) != 0 ||
		len(log.Entries) != 1 || log.Entries[0].Status != "stopped" {
		t.Fatalf("preempted pass changed state or reported success: mark=%s/%d events=%d threads=%d log=%+v", got, at, len(events), len(threads), log.Entries)
	}
	run()
	f.chat.queue.idle()
	got, at, err = f.st.MeanwhileMark(ctx, id)
	must(t, err)
	events, err = f.st.Events(ctx, id)
	must(t, err)
	if got != v.SceneID || at != v.Clock.Minutes || calls.Load() != 2 || len(events) != 2 {
		t.Fatalf("retry mark=%s/%d calls=%d events=%d", got, at, calls.Load(), len(events))
	}
}

func TestMeanwhileCancelDuringSave(t *testing.T) {
	f, ids, mira, _ := meanwhileFixture(t)
	id := f.world.ID
	sc, err := f.chat.load(f.ctx, id)
	must(t, err)
	mark, clock, err := f.st.MeanwhileMark(f.ctx, id)
	must(t, err)
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	saved, err := f.chat.commitMeanwhile(ctx, sc, mark, func(local *ChatService) error {
		if _, err := local.st.AddEvent(ctx, id, store.NewEvent{Text: "Transient", Witnesses: []string{mira.ID}}); err != nil {
			return err
		}
		if err := local.st.SetCharacterLocation(ctx, mira.ID, ids["Tower"]); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if saved || apperr.CodeOf(err) != apperr.CodeLLMAborted {
		t.Fatalf("cancelled save=%t err=%v", saved, err)
	}
	got, at, err := f.st.MeanwhileMark(f.ctx, id)
	must(t, err)
	events, err := f.st.Events(f.ctx, id)
	must(t, err)
	who, err := f.st.Character(f.ctx, mira.ID)
	must(t, err)
	if got != mark || at != clock || len(events) != 0 || who.LocationID != ids["Market"] {
		t.Fatalf("cancelled save changed state: mark=%s/%d events=%d location=%s", got, at, len(events), who.LocationID)
	}
}

func TestMeanwhileLateAnswer(t *testing.T) {
	for _, changed := range []string{"scene ended", "scene already marked"} {
		t.Run(changed, func(t *testing.T) {
			f, ids, _, _ := meanwhileFixture(t)
			ctx, id := f.ctx, f.world.ID
			sc, err := f.chat.load(ctx, id)
			must(t, err)
			mark, _, err := f.st.MeanwhileMark(ctx, id)
			must(t, err)
			if changed == "scene ended" {
				_, err = f.chat.Travel(ctx, id, ids["Tavern"], nil)
			} else {
				err = f.st.SetMeanwhileMark(ctx, id, sc.sceneID, sc.world.Clock+1)
			}
			must(t, err)
			prev, clock, err := f.st.MeanwhileMark(ctx, id)
			must(t, err)
			saved, err := f.chat.commitMeanwhile(ctx, sc, mark, func(*ChatService) error {
				t.Error("late answer was applied")
				return nil
			})
			must(t, err)
			got, at, err := f.st.MeanwhileMark(ctx, id)
			must(t, err)
			if saved || got != prev || at != clock {
				t.Fatalf("late save=%t mark=%s/%d", saved, got, at)
			}
		})
	}
}

func TestMeanwhileUnreadableIsACompletedNoOp(t *testing.T) {
	f, _, _, v := meanwhileFixture(t)
	ctx, id := f.ctx, f.world.ID
	f.model.picks = []string{"no usable answer", meanwhileTrip}
	for i := range 2 {
		ran, err := f.chat.meanwhile(ctx, id)
		must(t, err)
		if ran != (i == 0) {
			t.Fatalf("attempt %d ran=%t", i, ran)
		}
	}
	mark, _, err := f.st.MeanwhileMark(ctx, id)
	must(t, err)
	evs, err := f.st.Events(ctx, id)
	must(t, err)
	if mark != v.SceneID || len(evs) != 0 || len(f.model.requests) != 1 {
		t.Fatalf("after no-op mark=%s events=%d requests=%d", mark, len(evs), len(f.model.requests))
	}
}
