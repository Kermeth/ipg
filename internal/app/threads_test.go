package app

import (
	"encoding/json"
	"strings"
	"testing"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

func threadsWith(v TrackerView, status string) []store.Thread {
	var out []store.Thread
	for _, t := range v.Threads {
		if t.Status == status {
			out = append(out, t)
		}
	}
	return out
}

func TestTrackerPassOpensMovesAndUndoesThreads(t *testing.T) {
	f := newChatFixture(t)
	f.model.replies = []string{"The fisherman whispers that something lives in the lake."}
	f.chat.Send(f.ctx, f.world.ID, "I ask about the lake.", NarratorID)

	f.model.picks = []string{`{"minutes": 2, "characters": [], "arrived": [], "left": [],
		"threads": {"opened": [{"text": "Rumour: something lives in the lake", "place": ""}], "advanced": [], "closed": [], "heard": []}}`}
	v, err := f.chat.UpdateTrackers(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	open := threadsWith(v, store.ThreadOpen)
	if len(open) != 1 || open[0].Text != "Rumour: something lives in the lake" || open[0].Origin != store.ThreadFromStory {
		t.Fatalf("threads = %+v", v.Threads)
	}

	// The next reply's prompt carries it, and the next pass is shown it as T1.
	f.model.replies = []string{"He shrugs: the boat came back empty."}
	f.chat.Send(f.ctx, f.world.ID, "What happened?", NarratorID)
	msgs, _ := json.Marshal(f.model.lastRequest()["messages"])
	if !strings.Contains(string(msgs), "- Rumour: something lives in the lake") || !strings.Contains(string(msgs), "Open threads (hooks") {
		t.Errorf("prompt lacks the thread: %s", msgs)
	}
	f.model.picks = []string{`{"minutes": 1, "characters": [], "arrived": [], "left": [],
		"threads": {"opened": [{"text": "Find out who owned the empty boat", "place": ""}],
		"advanced": [{"id": "T1", "note": "a boat came back empty"}], "closed": [], "heard": []}}`}
	v, err = f.chat.UpdateTrackers(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := json.Marshal(f.model.lastRequest()["messages"])
	if !strings.Contains(string(req), "- T1: Rumour: something lives in the lake") {
		t.Errorf("pass not shown the thread: %s", req)
	}
	if open = threadsWith(v, store.ThreadOpen); len(open) != 2 {
		t.Fatalf("after second pass: %+v", v.Threads)
	}
	var lake store.Thread
	for _, th := range open {
		if strings.Contains(th.Text, "lake") {
			lake = th
		}
	}
	if lake.Note != "a boat came back empty" {
		t.Errorf("lake thread = %+v", lake)
	}
	if len(v.Changes) == 0 || len(v.Changes[0].Delta.Threads.Opened) != 1 {
		t.Errorf("changes = %+v", v.Changes)
	}

	// Undo takes back exactly that pass: the new thread goes, the note returns.
	v, err = f.chat.UndoTrackers(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	open = threadsWith(v, store.ThreadOpen)
	if len(open) != 1 || open[0].Note != "" {
		t.Errorf("after undo: %+v", v.Threads)
	}

	// Closing it, then regenerating the reply the pass read, reopens it.
	f.model.picks = []string{`{"minutes": 0, "characters": [], "arrived": [], "left": [],
		"threads": {"opened": [], "advanced": [], "closed": [{"id": "T1", "outcome": "faded"}], "heard": []}}`}
	if v, _ = f.chat.UpdateTrackers(f.ctx, f.world.ID); len(threadsWith(v, store.ThreadFaded)) != 1 {
		t.Fatalf("not faded: %+v", v.Threads)
	}
	f.model.replies = []string{"He says nothing."}
	if _, err := f.chat.Regenerate(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	v, _ = f.chat.Trackers(f.ctx, f.world.ID)
	if len(threadsWith(v, store.ThreadOpen)) != 1 {
		t.Errorf("regenerating did not undo the closing pass: %+v", v.Threads)
	}
}

func TestThreadsCapFadesTheOldest(t *testing.T) {
	f := newChatFixture(t)
	for i := range prompt.MaxOpenThreads {
		if _, err := f.chat.AddThread(f.ctx, f.world.ID, ThreadInput{Text: "Thread number " + string(rune('A'+i)) + " about " + strings.Repeat("x", i+4)}); err != nil {
			t.Fatal(err)
		}
	}
	f.model.replies = []string{"A stranger mentions a dragon."}
	f.chat.Send(f.ctx, f.world.ID, "Hello.", NarratorID)
	f.model.picks = []string{`{"minutes": 0, "characters": [], "arrived": [], "left": [],
		"threads": {"opened": [{"text": "Rumour: a dragon nests in the hills", "place": ""}], "advanced": [], "closed": [], "heard": []}}`}
	v, err := f.chat.UpdateTrackers(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(threadsWith(v, store.ThreadOpen)); n != prompt.MaxOpenThreads {
		t.Errorf("open = %d", n)
	}
	if faded := threadsWith(v, store.ThreadFaded); len(faded) != 1 {
		t.Errorf("faded = %+v", faded)
	}
	v, _ = f.chat.UndoTrackers(f.ctx, f.world.ID)
	if len(threadsWith(v, store.ThreadOpen)) != prompt.MaxOpenThreads || len(threadsWith(v, store.ThreadFaded)) != 0 {
		t.Errorf("undo did not restore the faded thread: %+v", v.Threads)
	}
}

func TestThreadHandEdits(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	ids := threePlaces(t, f, m)
	v, err := f.chat.AddThread(f.ctx, f.world.ID, ThreadInput{Text: "  Find   the shrine ", LocationID: ids["Tower"]})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Threads) != 1 || v.Threads[0].Text != "Find the shrine" || v.Threads[0].Origin != store.ThreadByHand ||
		v.Threads[0].LocationID != ids["Tower"] || len(v.Places) != 4 {
		t.Fatalf("view = %+v", v)
	}
	id := v.Threads[0].ID
	if _, err := f.chat.AddThread(f.ctx, f.world.ID, ThreadInput{Text: "  "}); err == nil {
		t.Error("empty thread accepted")
	}
	v, _ = f.chat.SaveThread(f.ctx, f.world.ID, id, ThreadInput{Text: "Find the old shrine", Note: "north of town"})
	if v.Threads[0].Text != "Find the old shrine" || v.Threads[0].Note != "north of town" || v.Threads[0].LocationID != "" {
		t.Errorf("saved = %+v", v.Threads[0])
	}
	v, _ = f.chat.SetThreadStatus(f.ctx, f.world.ID, id, store.ThreadResolved)
	if v.Threads[0].Status != store.ThreadResolved {
		t.Errorf("status = %s", v.Threads[0].Status)
	}
	if _, err := f.chat.SetThreadStatus(f.ctx, f.world.ID, id, "seed"); err == nil {
		t.Error("made a thread a seed by hand")
	}
	v, _ = f.chat.SetThreadStatus(f.ctx, f.world.ID, id, store.ThreadOpen)
	if v.Threads[0].Status != store.ThreadOpen || v.Threads[0].ClosedIdx != -1 {
		t.Errorf("reopened = %+v", v.Threads[0])
	}
	if v, _ = f.chat.DeleteThread(f.ctx, f.world.ID, id); len(v.Threads) != 0 {
		t.Errorf("not deleted: %+v", v.Threads)
	}
}

func TestMeanwhilePlantsARumourThatBecomesAThread(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	ids := threePlaces(t, f, m)
	f.chat.Travel(f.ctx, f.world.ID, ids["Tavern"], nil)
	mo := loadMemoryOptions(f.ctx, f.st)
	mo.Auto = true
	saveMemoryOptions(f.ctx, f.st, mo)

	// The first run only marks the scene.
	f.model.replies = []string{"The tavern is quiet."}
	f.chat.Send(f.ctx, f.world.ID, "I sit down.", NarratorID)
	f.chat.queue.idle()

	// Nobody is away, but no threads are open, so the scene change asks for a rumour.
	f.model.picks = []string{
		`{"events":[],"new_people":[],"new_places":[]}`,
		`{"events":[],"moves":[],"rumour":{"text":"Rumour: smugglers meet at the docks after dark","place":"docks"}}`,
	}
	f.chat.Travel(f.ctx, f.world.ID, ids["Docks"], nil)
	f.chat.queue.idle()
	if g, _ := f.model.lastRequest()["grammar"].(string); !strings.Contains(g, `"\"rumour\":" ws rumour`) {
		t.Fatalf("meanwhile grammar = %s", g)
	}
	v, _ := f.chat.Trackers(f.ctx, f.world.ID)
	seeds := threadsWith(v, store.ThreadSeed)
	if len(seeds) != 1 || seeds[0].LocationID != ids["Docks"] || seeds[0].Origin != store.ThreadFromSeed {
		t.Fatalf("seeds = %+v", v.Threads)
	}
	if acts, _ := f.chat.Activity(f.ctx, f.world.ID); len(acts.Entries) == 0 || !hasCode(acts.Entries, "meanwhileRumour") {
		t.Errorf("activity = %+v", acts.Entries)
	}

	// The narrator is offered it; once the story brings it up, it is a thread.
	f.model.replies = []string{"A sailor leans in: smugglers meet here after dark."}
	f.chat.Send(f.ctx, f.world.ID, "I listen.", NarratorID)
	msgs, _ := json.Marshal(f.model.lastRequest()["messages"])
	if !strings.Contains(string(msgs), "A rumour that could reach You, only if it fits naturally: Rumour: smugglers meet at the docks after dark") {
		t.Errorf("prompt lacks the rumour: %s", msgs)
	}
	// Manual tracking still has the tavern to read. A seed planted on the
	// subsequent journey must not be visible to that pass, even by id.
	f.model.picks = []string{`{"minutes":0,"characters":[],"arrived":[],"left":[],
		"threads":{"heard":[{"id":"S1","note":"too early"}]}}`}
	v, err := f.chat.UpdateTrackers(f.ctx, f.world.ID)
	must(t, err)
	if v.Unread != 2 || len(threadsWith(v, store.ThreadSeed)) != 1 || strings.Contains(f.model.lastPrompt(), "smugglers") {
		t.Fatal("tavern pass reached a future rumour")
	}
	f.model.picks = []string{`{"minutes": 1, "characters": [], "arrived": [], "left": [],
		"threads": {"opened": [{"text": "Smugglers meet at the docks after dark", "place": "Docks"}], "advanced": [], "closed": [],
		"heard": [{"id": "S1", "note": "a sailor told you"}]}}`}
	v, err = f.chat.UpdateTrackers(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	open := threadsWith(v, store.ThreadOpen)
	if len(open) != 1 || open[0].Origin != store.ThreadFromSeed || open[0].Note != "a sailor told you" || len(threadsWith(v, store.ThreadSeed)) != 0 {
		t.Errorf("after hearing: %+v", v.Threads)
	}
	// Undo makes it a rumour again.
	v, _ = f.chat.UndoTrackers(f.ctx, f.world.ID)
	if len(threadsWith(v, store.ThreadSeed)) != 1 || len(threadsWith(v, store.ThreadOpen)) != 0 {
		t.Errorf("after undo: %+v", v.Threads)
	}

	// With seeds off, a scene change plants nothing and, with nobody away, calls no model.
	o := loadTrackerOptions(f.ctx, f.st)
	o.Seeds = false
	saveTrackerOptions(f.ctx, f.st, o)
	f.model.picks = []string{`{"events":[],"new_people":[],"new_places":[]}`}
	before := len(f.model.requests)
	f.chat.Travel(f.ctx, f.world.ID, ids["Tavern"], nil)
	f.chat.queue.idle()
	if n := len(f.model.requests) - before; n > 1 {
		t.Errorf("seeds off still made %d calls", n)
	}
}

func hasCode(es []ActivityEntry, code string) bool {
	for _, e := range es {
		if e.Code == code {
			return true
		}
	}
	return false
}
