package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"ipg/internal/store"
)

// fourExchanges sends four player lines with narrator replies: messages 0-7, one window.
// Mira is present throughout; Odo never is.
func fourExchanges(t *testing.T, f *chatFixture) (mira, odo string) {
	t.Helper()
	m := f.npc(t, "Mira", "")
	o := f.npc(t, "Odo", "")
	f.model.replies = []string{"The rain falls.", "A bell rings.", "Mira leans close.", "She slips away."}
	f.chat.SetPresent(f.ctx, f.world.ID, m.ID, true)
	f.chat.Send(f.ctx, f.world.ID, "I wait at the chapel.", NarratorID)
	f.chat.Send(f.ctx, f.world.ID, "I listen.", NarratorID)
	f.chat.Send(f.ctx, f.world.ID, "Hello Mira.", NarratorID)
	f.chat.Send(f.ctx, f.world.ID, "Tell me.", NarratorID)
	return m.ID, o.ID
}

const extraction = `{"events": [
	{"text": "You waited at the chapel in the rain.", "kind": "action", "importance": 2, "persist": false,
	 "characters": ["You"], "witnesses": [], "keywords": ["chapel", "rain"]},
	{"text": "Mira whispered to You that the smuggler's tunnel starts under the chapel altar.", "kind": "revelation",
	 "importance": 9, "persist": true, "characters": ["Mira", "You"], "witnesses": ["Mira", "You"], "keywords": ["tunnel", "smuggler", "altar"]}],
	"new_people": [{"name": "Father Aldric", "note": "the chapel's priest"}],
	"new_places": [{"name": "The Smuggler's Tunnel", "note": "under the altar"}]}`

func TestExtractionRecordsWitnessesAndSuggestions(t *testing.T) {
	f := newChatFixture(t)
	mira, odo := fourExchanges(t, f)
	ms := NewMemoryService(f.chat)

	f.model.picks = []string{extraction}
	v, err := ms.ExtractNow(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	req := f.model.lastRequest()
	if g, _ := req["grammar"].(string); !strings.Contains(g, `wname ::= "\"You\"" | "\"Mira\""`) {
		t.Errorf("witness names in grammar = %q", g)
	}
	if len(v.Events) != 2 || v.Status.Unread != 0 {
		t.Fatalf("events = %d unread = %d", len(v.Events), v.Status.Unread)
	}
	// Newest first; both span the window 0-7, so Mira (there throughout) witnessed both.
	tunnel := v.Events[0]
	if !strings.Contains(tunnel.Text, "tunnel") || tunnel.FromIdx != 0 || tunnel.ToIdx != 7 || !tunnel.Persist {
		t.Errorf("tunnel event = %+v", tunnel.Event)
	}
	if len(tunnel.WitnessNames) != 2 || containsID(tunnel.Witnesses, odo) || !containsID(tunnel.Witnesses, mira) {
		t.Errorf("witnesses = %v", tunnel.WitnessNames)
	}
	if !v.Status.Embeddings || v.Status.Embedded != 2 {
		t.Errorf("embedding status = %+v", v.Status)
	}
	if len(v.Suggestions) != 2 {
		t.Fatalf("suggestions = %+v", v.Suggestions)
	}
	for _, g := range v.Suggestions {
		if g.Kind == "place" {
			v, err = ms.AddSuggestedPlace(f.ctx, f.world.ID, g.ID)
		}
	}
	if err != nil || len(v.Suggestions) != 1 || v.Suggestions[0].Name != "Father Aldric" {
		t.Errorf("after adding the place: %v %+v", err, v.Suggestions)
	}
}

// A long series of manual rolls can fill a whole read without filling
// a story window. Neither the early story nor the following one may stall.
func TestExtractionAcrossSystemBacklog(t *testing.T) {
	for _, initial := range []bool{false, true} {
		t.Run(fmt.Sprintf("startsWithStory=%t", initial), func(t *testing.T) {
			f := newChatFixture(t)
			ctx, id := f.ctx, f.world.ID
			v, err := f.chat.View(ctx, id)
			must(t, err)
			add := func(role, line string) {
				_, err := f.st.AppendMessage(ctx, store.NewMessage{WorldID: id, SceneID: v.SceneID, Role: role, Swipes: []string{line}})
				must(t, err)
			}
			for i := range pendingRead {
				if initial && i == 0 {
					add(store.RoleNarrator, "The gate opens.")
				} else {
					add(store.RoleSystem, "A manual roll.")
				}
			}
			run := func(want bool, cursor, calls int) {
				t.Helper()
				did, err := f.chat.extractNext(ctx, id, false)
				must(t, err)
				got, err := f.st.ExtractedIdx(ctx, id)
				must(t, err)
				if did != want || got != cursor || len(f.model.requests) != calls {
					t.Fatalf("did=%t, cursor=%d, calls=%d, want %t/%d/%d", did, got, len(f.model.requests), want, cursor, calls)
				}
			}
			f.model.picks = []string{`{"events":[]}`, `{"events":[]}`}
			run(false, -1, 0) // The open tail still has room for story.
			for i := range windowSize {
				add(store.RoleNarrator, fmt.Sprintf("Rider %d arrives.", i))
			}
			calls := 0
			if initial {
				calls++
			}
			run(true, pendingRead-1, calls)
			if initial && (!strings.Contains(f.model.lastPrompt(), "The gate opens.") || strings.Contains(f.model.lastPrompt(), "Rider 0 arrives.")) {
				t.Fatal("first window lost a line or read ahead")
			}
			last := pendingRead + windowSize - 1
			run(true, last, calls+1)
			if p := f.model.lastPrompt(); !strings.Contains(p, "Rider 0 arrives.") || !strings.Contains(p, fmt.Sprintf("Rider %d arrives.", windowSize-1)) {
				t.Fatal("next story window incomplete")
			}
			run(false, last, calls+1)
		})
	}
}

// A window never spans a change of presence: Mira, arriving after message 3, witnesses
// nothing said before she came, and Odo, leaving after message 5, nothing said after.
func TestWindowsSplitAtPresenceChanges(t *testing.T) {
	f := newChatFixture(t)
	mira := f.npc(t, "Mira", "")
	odo := f.npc(t, "Odo", "")
	ms := NewMemoryService(f.chat)
	f.model.replies = []string{"The rain falls.", "A bell rings.", "Mira leans close.", "Odo goes.", "She whispers."}
	f.chat.SetPresent(f.ctx, f.world.ID, odo.ID, true)
	f.chat.Send(f.ctx, f.world.ID, "I wait at the chapel.", NarratorID) // 0-1
	f.chat.Send(f.ctx, f.world.ID, "I listen.", NarratorID)             // 2-3
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	f.chat.Send(f.ctx, f.world.ID, "Hello Mira.", NarratorID) // 4-5
	f.chat.SetPresent(f.ctx, f.world.ID, odo.ID, false)
	f.chat.Send(f.ctx, f.world.ID, "Tell me.", NarratorID) // 6-7

	one := func(text string) string {
		return `{"events": [{"text": "` + text + `", "kind": "other", "importance": 5, "persist": false,
			"characters": [], "witnesses": [], "keywords": []}], "new_people": [], "new_places": []}`
	}
	// The first two windows are complete as soon as the next message is written; the last
	// waits for more until flushed.
	f.model.picks = []string{one("Rain at the chapel."), one("Mira arrives."), one("Mira whispers a secret.")}
	if did, err := f.chat.extractNext(f.ctx, f.world.ID, false); !did || err != nil {
		t.Fatalf("first window: %v %v", did, err)
	}
	if did, err := f.chat.extractNext(f.ctx, f.world.ID, false); !did || err != nil {
		t.Fatalf("second window: %v %v", did, err)
	}
	if did, _ := f.chat.extractNext(f.ctx, f.world.ID, false); did {
		t.Fatal("the open window was extracted before it was full")
	}
	v, err := ms.ExtractNow(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		from, to int
		mira     bool
		odo      bool
	}{
		"Rain at the chapel.":     {0, 3, false, true},
		"Mira arrives.":           {4, 5, true, true},
		"Mira whispers a secret.": {6, 7, true, false},
	}
	if len(v.Events) != len(want) {
		t.Fatalf("events = %+v", v.Events)
	}
	for _, e := range v.Events {
		w, ok := want[e.Text]
		if !ok || e.FromIdx != w.from || e.ToIdx != w.to ||
			containsID(e.Witnesses, mira.ID) != w.mira || containsID(e.Witnesses, odo.ID) != w.odo {
			t.Errorf("%q: %d-%d witnesses %v", e.Text, e.FromIdx, e.ToIdx, e.WitnessNames)
		}
	}
}

func TestGhostFresh(t *testing.T) {
	// Scene a: 0-9, scene b: 10-15, open scene c: 16-21. Message 9 is a system line.
	var history []store.Message
	for i := range 22 {
		m := store.Message{Idx: i, SceneID: "a", Role: store.RoleNarrator}
		switch {
		case i >= 16:
			m.SceneID = "c"
		case i >= 10:
			m.SceneID = "b"
		}
		if i == 15 {
			m.Role = store.RoleSystem
		}
		history = append(history, m)
	}
	idxs := func(ms []store.Message) string {
		var out []string
		for _, m := range ms {
			out = append(out, fmt.Sprint(m.Idx))
		}
		return strings.Join(out, ",")
	}
	upTo := func(n int) func(int) bool { return func(i int) bool { return i <= n } }

	cases := []struct {
		name    string
		covered func(int) bool
		keep    int
		bridge  int
		want    string
	}{
		// Everything covered: earlier scenes leave but the bridge (the last story lines of b,
		// past the system line); the open scene keeps its latest keep.
		{"covered", upTo(21), 4, 2, "13,14,18,19,20,21"},
		// The ended scene is not remembered yet (a scene's opening, before the background run):
		// its uncovered messages stay, whatever the bridge.
		{"b not yet remembered", upTo(9), 4, 2, "10,11,12,13,14,15,16,17,18,19,20,21"},
		// No bridge at all.
		{"no bridge", upTo(21), 4, 0, "18,19,20,21"},
		// keep reaches back past the open scene: earlier scenes still leave.
		{"keep spans scenes", upTo(21), 10, 1, "14,16,17,18,19,20,21"},
	}
	for _, c := range cases {
		got, dropped := ghostFresh(history, c.covered, c.keep, "c", c.bridge)
		if idxs(got) != c.want || dropped != len(history)-len(got) {
			t.Errorf("%s: kept %s (dropped %d), want %s", c.name, idxs(got), dropped, c.want)
		}
	}
	// With no earlier scene it is ghost.
	open := history[16:]
	a, _ := ghostFresh(open, upTo(21), 2, "c", 4)
	b, _ := ghost(open, upTo(21), 2)
	if idxs(a) != idxs(b) {
		t.Errorf("one scene: %s, ghost gives %s", idxs(a), idxs(b))
	}
}

func containsID(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func TestEarlierHistoryRespectsPresenceAndPrivateEvents(t *testing.T) {
	checkWitnessHistory(t, true)
}

func TestOpenSceneRespectsPresenceAndPrivateEvents(t *testing.T) {
	checkWitnessHistory(t, false)
}

func checkWitnessHistory(t *testing.T, changeScene bool) {
	f := newChatFixture(t)
	ctx, id := f.ctx, f.world.ID
	mira := f.npc(t, "Mira", "")
	v, err := f.chat.View(ctx, id)
	must(t, err)
	line := func(text string) {
		t.Helper()
		_, err := f.st.AppendMessage(ctx, store.NewMessage{WorldID: id, SceneID: v.SceneID,
			Role: store.RoleNarrator, Swipes: []string{text}})
		must(t, err)
	}
	present := func(here bool) { must(t, f.st.SetPresence(ctx, id, v.SceneID, mira.ID, here)) }
	line("Before arrival.")
	present(true)
	line("Outside the bridge.")
	line("The tide rises.")
	present(false)
	line("The password is kingfisher.")
	present(true)
	line("The scouts whisper about a ruby.")
	line("The gates open.")
	if changeScene {
		_, err = f.st.StartScene(ctx, id, "")
		must(t, err)
	}
	ls := NewLoreService(f.chat)
	book, err := ls.CreateBook(ctx, id, "Secrets")
	must(t, err)
	_, err = ls.SaveEntry(ctx, id, store.LoreEntry{LorebookID: book.Books[0].Lorebook.ID, Enabled: true,
		Keys: []string{"kingfisher"}, Content: "Meet at the boathouse."})
	must(t, err)
	preview := func(speaker string) string {
		t.Helper()
		p, err := f.chat.Preview(ctx, id, speaker)
		must(t, err)
		msgs, err := json.Marshal(p.Messages)
		must(t, err)
		return string(msgs)
	}
	for _, extracted := range []bool{false, true} {
		if extracted {
			_, err = f.st.SaveWindow(ctx, id, "", v.SceneID, 0, 3, nil)
			must(t, err)
			_, err = f.st.SaveWindow(ctx, id, "", v.SceneID, 4, 5, []store.NewEvent{
				{SceneID: v.SceneID, FromIdx: 4, ToIdx: 5, Text: "A private ruby.", Witnesses: []string{v.PlayerID}},
				{SceneID: v.SceneID, FromIdx: 4, ToIdx: 5, Text: "The gates opened.", Witnesses: []string{v.PlayerID, mira.ID}},
			})
			must(t, err)
		}
		for _, fresh := range []bool{false, true} {
			o := defaultMemoryOptions()
			o.FreshScenes = fresh
			must(t, saveMemoryOptions(ctx, f.st, o))
			p := preview(mira.ID)
			d, err := NewMemoryService(f.chat).Debug(ctx, id, mira.ID, "")
			must(t, err)
			all := p + d.Query
			if strings.Contains(all, "Before arrival") || strings.Contains(all, "kingfisher") || strings.Contains(all, "boathouse") ||
				!strings.Contains(p, "tide rises") || !strings.Contains(p, "gates open") ||
				extracted && strings.Contains(all, "ruby") || changeScene && extracted && fresh && strings.Contains(p, "Outside the bridge") {
				t.Errorf("extracted=%t fresh=%t query=%q prompt=%s", extracted, fresh, d.Query, p)
			}
			if n := preview(NarratorID); !strings.Contains(n, "kingfisher") || !strings.Contains(n, "ruby") {
				t.Errorf("narrator lost the transition: %s", n)
			}
		}
	}
	if !changeScene {
		line("The guard tells Mira to say kingfisher.")
		p := preview(mira.ID)
		if !strings.Contains(p, "say kingfisher") || !strings.Contains(p, "boathouse") ||
			strings.Contains(p, "password is") || strings.Contains(p, "ruby") {
			t.Errorf("expected the retelling and its lore without the original private lines: %s", p)
		}
	}
}

func TestRecallIsWitnessScopedHybridAndGhosts(t *testing.T) {
	f := newChatFixture(t)
	mira, odo := fourExchanges(t, f)
	ms := NewMemoryService(f.chat)
	f.model.picks = []string{extraction}
	if _, err := ms.ExtractNow(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	mo := loadMemoryOptions(f.ctx, f.st)
	mo.KeepRecent = 4
	saveMemoryOptions(f.ctx, f.st, mo)

	// Mira saw the whisper; Odo was never there. Both events fit the recent block, so there is
	// nothing left over for the search to rank.
	d, err := ms.Debug(f.ctx, f.world.ID, mira, "Where does the tunnel start?")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Recent, "Mira whispered") || d.FTS == "" {
		t.Errorf("mira's recall: dense=%v fts=%q recent=%q recall=%q", d.Dense, d.FTS, d.Recent, d.Recall)
	}
	if d, _ := ms.Debug(f.ctx, f.world.ID, odo, "Where does the tunnel start?"); len(d.Hits) != 0 || d.Recent != "" || d.Recall != "" {
		t.Errorf("odo recalled what he never saw: %+v", d)
	}

	// Four more messages: the first eight are covered and beyond the four kept, so they leave
	// the prompt, and the memory blocks speak for them.
	f.model.replies = []string{"Odo arrives.", "Odo shrugs."}
	f.chat.SetPresent(f.ctx, f.world.ID, odo, true)
	f.chat.Send(f.ctx, f.world.ID, "Odo, hello.", NarratorID)
	f.chat.Send(f.ctx, f.world.ID, "Any news?", NarratorID)
	p, err := f.chat.Preview(f.ctx, f.world.ID, mira)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := json.Marshal(p.Messages)
	if p.Ghosted != 8 || strings.Contains(string(all), "I wait at the chapel.") {
		t.Errorf("ghosted = %d; prompt = %s", p.Ghosted, all)
	}
	if !strings.Contains(string(all), "What Mira saw happen recently") || !strings.Contains(string(all), "smuggler's tunnel") {
		t.Errorf("mira's prompt has no memory: %s", all)
	}
	// Odo joined after the window: his prompt carries none of it.
	p, _ = f.chat.Preview(f.ctx, f.world.ID, odo)
	all, _ = json.Marshal(p.Messages)
	if strings.Contains(string(all), "tunnel") {
		t.Errorf("odo's prompt leaked mira's secret: %s", all)
	}
	// Recall ranks the tunnel first for a query about it, past the recent block, when the
	// recent budget is too small to hold it.
	mo.RecentBudget = 0
	saveMemoryOptions(f.ctx, f.st, mo)
	d, _ = ms.Debug(f.ctx, f.world.ID, mira, "the tunnel under the altar")
	if len(d.Hits) == 0 || !strings.Contains(d.Hits[0].Event.Text, "tunnel") || d.Hits[0].Section != "recall" ||
		d.Hits[0].DenseRank != 1 || d.Hits[0].SparseRank != 1 || !strings.Contains(d.Recall, "Mira remembers") {
		t.Errorf("ranked = %+v recall = %q", d.Hits, d.Recall)
	}
}

func TestEditingARememberedMessageReextracts(t *testing.T) {
	f := newChatFixture(t)
	fourExchanges(t, f)
	ms := NewMemoryService(f.chat)
	f.model.picks = []string{extraction}
	ms.ExtractNow(f.ctx, f.world.ID)

	cv, _ := f.chat.View(f.ctx, f.world.ID)
	if _, err := f.chat.Edit(f.ctx, f.world.ID, cv.Messages[1].ID, "Thunder."); err != nil {
		t.Fatal(err)
	}
	v, _ := ms.View(f.ctx, f.world.ID)
	if v.Status.Unread != 8 {
		t.Errorf("dirty window should count as unread: %d", v.Status.Unread)
	}
	f.model.picks = []string{`{"events": [{"text": "Thunder rolled over the chapel.", "kind": "other", "importance": 3, "persist": false, "characters": [], "witnesses": [], "keywords": []}], "new_people": [], "new_places": []}`}
	v, err := ms.ExtractNow(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Events) != 1 || !strings.Contains(v.Events[0].Text, "Thunder") || v.Status.Unread != 0 {
		t.Errorf("after re-extraction: %+v", v.Events)
	}
}

func TestHandEditedEventsAndBackgroundExtraction(t *testing.T) {
	f := newChatFixture(t)
	mira, _ := fourExchanges(t, f)
	ms := NewMemoryService(f.chat)
	mo := loadMemoryOptions(f.ctx, f.st)
	mo.Auto = true
	saveMemoryOptions(f.ctx, f.st, mo)

	// The window is full after the fourth exchange: the next reply's background run extracts it.
	f.model.replies = []string{"Silence."}
	f.model.picks = []string{extraction}
	f.chat.Send(f.ctx, f.world.ID, "Go on.", NarratorID)
	f.chat.queue.idle()
	v, _ := ms.View(f.ctx, f.world.ID)
	if len(v.Events) != 2 || v.Status.Unread != 2 {
		t.Fatalf("background extraction: %d events, %d unread", len(v.Events), v.Status.Unread)
	}

	v, err := ms.AddEvent(f.ctx, f.world.ID, EventInput{Text: "  Mira owes You ten silver. ", Kind: "nonsense", Importance: 40, Pinned: true, Witnesses: []string{mira}})
	if err != nil {
		t.Fatal(err)
	}
	e := v.Events[0]
	if e.Text != "Mira owes You ten silver." || e.Kind != "other" || e.Importance != 10 || e.Origin != "manual" || strings.Join(e.WitnessNames, ",") != "Mira" {
		t.Errorf("manual event = %+v", e)
	}
	d, _ := ms.Debug(f.ctx, f.world.ID, mira, "weather")
	pinned := false
	for _, h := range d.Hits {
		pinned = pinned || (h.ID == e.ID && (h.Section == "pinned" || h.Section == "recent"))
	}
	if !pinned {
		t.Errorf("a pinned hand-written event was not recalled: %+v", d.Hits)
	}
	v, _ = ms.UpdateEvent(f.ctx, f.world.ID, e.ID, EventInput{Text: "Mira owes You twenty silver.", Kind: "decision", Importance: 6, Pinned: true, Witnesses: []string{mira}})
	if v.Events[0].Text != "Mira owes You twenty silver." {
		t.Errorf("updated = %+v", v.Events[0])
	}
	if v, _ = ms.DeleteEvent(f.ctx, f.world.ID, e.ID); len(v.Events) != 2 {
		t.Errorf("after delete: %d events", len(v.Events))
	}
}

func TestLongChats(t *testing.T) {
	f := newChatFixture(t)
	cv, _ := f.chat.View(f.ctx, f.world.ID)
	for i := range 450 {
		role, who, id := store.RolePlayer, "You", cv.PlayerID
		if i%2 == 1 {
			role, who, id = store.RoleNarrator, "Narrator", ""
		}
		f.st.AppendMessage(f.ctx, store.NewMessage{WorldID: f.world.ID, SceneID: cv.SceneID, Role: role,
			SpeakerID: id, SpeakerName: who, Swipes: []string{fmt.Sprintf("line %d", i)}})
	}
	v, _ := f.chat.View(f.ctx, f.world.ID)
	if len(v.Messages) != viewWindow || !v.HasOlder || v.Messages[0].Idx != 450-viewWindow {
		t.Fatalf("view: %d messages from %d, hasOlder %v", len(v.Messages), v.Messages[0].Idx, v.HasOlder)
	}
	// Paging back reaches the very first message, and says when there is nothing older.
	before, pages := v.Messages[0].Idx, 0
	for {
		page, err := f.chat.Older(f.ctx, f.world.ID, "", before, 100)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		before = page.Messages[0].Idx
		if !page.HasOlder {
			break
		}
	}
	if before != 0 || pages != 3 {
		t.Errorf("paging ended at %d after %d pages", before, pages)
	}

	// Memory 450 messages behind still starts at message 0, beyond what a turn loads.
	mv, _ := NewMemoryService(f.chat).View(f.ctx, f.world.ID)
	if mv.Status.Unread != 450 {
		t.Errorf("unread = %d", mv.Status.Unread)
	}
	f.model.picks = []string{`{"events":[{"text":"It began.","kind":"other","importance":2,"persist":false,"characters":[],"witnesses":[],"keywords":[]}],"new_people":[],"new_places":[]}`}
	if did, err := f.chat.extractNext(f.ctx, f.world.ID, false); err != nil || !did {
		t.Fatalf("extract: %v %v", did, err)
	}
	ws, _ := f.st.Windows(f.ctx, f.world.ID)
	if len(ws) != 1 || ws[0].FromIdx != 0 || ws[0].ToIdx != 7 {
		t.Errorf("first window = %+v", ws)
	}
	msgs, _ := json.Marshal(f.model.lastRequest()["messages"])
	if !strings.Contains(string(msgs), "line 0") || strings.Contains(string(msgs), "line 8") {
		t.Errorf("extraction read the wrong lines: %s", msgs)
	}
	if tv, _ := f.chat.Trackers(f.ctx, f.world.ID); tv.Unread != 450 {
		t.Errorf("tracker unread = %d", tv.Unread)
	}
}

func TestEmbedNowAndReembed(t *testing.T) {
	f := newChatFixture(t)
	fourExchanges(t, f)
	ms := NewMemoryService(f.chat)
	f.model.picks = []string{extraction}
	ms.ExtractNow(f.ctx, f.world.ID)
	ls := NewLoreService(f.chat)
	bv, _ := ls.CreateBook(f.ctx, f.world.ID, "Lore")
	ls.SaveEntry(f.ctx, f.world.ID, store.LoreEntry{LorebookID: bv.Books[0].ID, Content: "The chapel hides a tunnel.", Enabled: true, Semantic: true})

	v, _ := ms.View(f.ctx, f.world.ID)
	if v.Status.Embedded != 2 || v.Status.LoreEmbedded != 1 || v.Status.LoreSemantic != 1 {
		t.Fatalf("status = %+v", v.Status)
	}
	calls := f.model.embedCalls
	v, err := ms.Embed(f.ctx, f.world.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if v.Status.Embedded != 2 || v.Status.LoreEmbedded != 1 || f.model.embedCalls-calls != 2 {
		t.Errorf("after re-embedding: %+v, %d calls", v.Status, f.model.embedCalls-calls)
	}
	var last EmbedProgress
	for _, e := range f.events {
		if p, ok := e.(EmbedProgress); ok {
			last = p
		}
	}
	if last.Done != 3 || last.Total != 3 {
		t.Errorf("progress = %+v", last)
	}
	// Nothing missing: no calls at all.
	calls = f.model.embedCalls
	ms.Embed(f.ctx, f.world.ID, false)
	if f.model.embedCalls != calls {
		t.Error("embedding with nothing missing still called the server")
	}
}
