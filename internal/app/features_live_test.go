package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ipg/internal/llm"
	"ipg/internal/store"
)

// Live tests for the features the other live tests leave out: the turn operations, the
// tracker pass and its undo, lore and the place pass, character drafting, and a whole session
// with every background step on. They fail on broken invariants, not on the model's taste.

type liveRig struct {
	ctx      context.Context
	st       *store.Store
	chat     *ChatService
	w        store.World
	aria     store.Character
	odo      store.Character
	mira     store.Character
	scene    store.Scene
	tavern   store.Location
	settings *SettingsService
}

func newLiveRig(t *testing.T, trackers TrackerOptions, memoryAuto bool) *liveRig {
	t.Helper()
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	settings := NewSettingsService(st)
	if key := os.Getenv("IPG_LLM_KEY"); key != "" {
		// A hosted endpoint. The key goes to the client only, never into a database.
		c, err := llm.New(llm.Config{BaseURL: url, APIKey: key, ChatModel: os.Getenv("IPG_LLM_MODEL")})
		if err != nil {
			t.Fatal("the hosted endpoint is not usable")
		}
		settings.client = c
		if s, err := settings.CheckConnection(ctx); err != nil || !s.Connected {
			t.Fatalf("connection refused: %s", s.ErrorCode)
		}
	} else if s, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url}); err != nil || !s.Connected {
		t.Fatalf("connection: %+v %v", s, err)
	}
	saveTrackerOptions(ctx, st, trackers)
	mo := defaultMemoryOptions()
	mo.Auto = memoryAuto
	saveMemoryOptions(ctx, st, mo)
	r := &liveRig{ctx: ctx, st: st, settings: settings, chat: NewChatService(st, settings, NewModelQueue())}
	r.w, _ = st.CreateWorld(ctx, "Varra", "A trade kingdom of caravans, lakes and old relics.")
	r.aria, _ = st.CreateCharacter(ctx, r.w.ID, store.CharacterFields{Name: "Aria", Description: "A sellsword looking for work, in a travel-stained grey cloak, carrying a longsword."}, "")
	st.SetPlayer(ctx, r.w.ID, r.aria.ID)
	r.odo, _ = st.CreateCharacter(ctx, r.w.ID, store.CharacterFields{Name: "Odo", Description: "The barkeep of the Gilded Eel: friendly, nosy, round-faced.", Personality: "chatty, warm, gossip"}, "")
	r.mira, _ = st.CreateCharacter(ctx, r.w.ID, store.CharacterFields{Name: "Mira", Description: "A hooded informant with sharp eyes and many secrets.", Personality: "terse, cynical"}, "")
	r.tavern, _ = st.CreateLocation(ctx, r.w.ID, "Gilded Eel", "A smoky harbour tavern with a long oak bar.", 0, 0)
	r.scene, _ = st.OpenScene(ctx, r.w.ID)
	st.SetSceneLocation(ctx, r.scene.ID, r.tavern.ID)
	r.scene, _ = st.OpenScene(ctx, r.w.ID)
	joinScene(ctx, st, r.w.ID, r.scene, r.aria.ID)
	joinScene(ctx, st, r.w.ID, r.scene, r.odo.ID)
	return r
}

func (r *liveRig) say(t *testing.T, role, name, id, text string) {
	t.Helper()
	sc, _ := r.st.OpenScene(r.ctx, r.w.ID)
	if _, err := r.st.AppendMessage(r.ctx, store.NewMessage{WorldID: r.w.ID, SceneID: sc.ID, Role: role, SpeakerID: id, SpeakerName: name, Swipes: []string{text}}); err != nil {
		t.Fatal(err)
	}
}

func lastMsg(v ChatView) store.Message { return v.Messages[len(v.Messages)-1] }

// checkReply fails on what a reply must never be, whatever the model wrote.
func checkReply(t *testing.T, label string, m store.Message, others ...string) {
	t.Helper()
	c := m.Content
	if strings.TrimSpace(c) == "" {
		t.Errorf("%s: empty reply", label)
	}
	low := strings.ToLower(c)
	for _, tag := range []string{"<think", "</think", "<|channel", "<start_of_turn", "<end_of_turn", "<|im_", "[[roll"} {
		if strings.Contains(low, tag) {
			t.Errorf("%s: reply carries %q: %q", label, tag, c)
		}
	}
	if m.SpeakerName != "" && m.SpeakerName != "Narrator" && strings.HasPrefix(strings.TrimSpace(c), m.SpeakerName+":") {
		t.Errorf("%s: reply starts with its own name: %q", label, c)
	}
	for _, line := range strings.Split(c, "\n") {
		line = strings.TrimLeft(strings.TrimSpace(line), "*_\"")
		for _, o := range others {
			if strings.HasPrefix(line, o+":") {
				t.Errorf("%s: reply speaks for %s: %q", label, o, line)
			}
		}
	}
}

// TestLiveTurnOps runs every way of making or changing a reply: the pick, regenerate, swipe,
// continue, impersonate, preview, and an @-addressed absent character.
func TestLiveTurnOps(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	ctx, c, wid := r.ctx, r.chat, r.w.ID

	p, err := c.Preview(ctx, wid, r.odo.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("preview: %d tokens of %d (max reply %d), %d messages, history %d", p.Tokens, p.ContextSize, p.MaxTokens, len(p.Messages), p.HistoryUsed)
	if p.Tokens+p.MaxTokens > p.ContextSize {
		t.Errorf("preview overflows the context: %d + %d > %d", p.Tokens, p.MaxTokens, p.ContextSize)
	}
	for _, b := range p.Blocks {
		t.Logf("  block %-20s %d", b.Name, b.Tokens)
	}

	start := time.Now()
	v, err := c.Send(ctx, wid, "*I shake the rain off and lean on the bar.* Evening. What's good tonight?", "")
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	m := lastMsg(v)
	t.Logf("[pick → %s, %s] %s", m.SpeakerName, time.Since(start).Round(time.Millisecond), m.Content)
	if m.Reasoning != "" {
		t.Logf("  reasoning (%d chars) kept apart", len(m.Reasoning))
	}
	checkReply(t, "send", m, "Aria", "Mira")
	if m.Role == store.RolePlayer {
		t.Fatalf("no reply was written")
	}

	v, err = c.Regenerate(ctx, wid)
	if err != nil {
		t.Fatalf("regenerate: %v", err)
	}
	m2 := lastMsg(v)
	t.Logf("[regenerate] swipes=%d active=%d: %s", len(m2.Swipes), m2.ActiveSwipe, m2.Content)
	checkReply(t, "regenerate", m2, "Aria", "Mira")
	if m2.ID != m.ID || len(m2.Swipes) != 2 || m2.ActiveSwipe != 1 {
		t.Errorf("regenerate did not add a swipe: id same=%v swipes=%d active=%d", m2.ID == m.ID, len(m2.Swipes), m2.ActiveSwipe)
	}
	if m2.Content == m.Content {
		t.Logf("  note: the regenerated swipe is identical to the first")
	}

	v, err = c.Swipe(ctx, wid, m2.ID, 0)
	if err != nil {
		t.Fatalf("swipe: %v", err)
	}
	if lastMsg(v).Content != m.Content {
		t.Errorf("swiping back did not restore the first reply")
	}
	v, _ = c.Swipe(ctx, wid, m2.ID, 1)

	before := lastMsg(v).Content
	v, err = c.Continue(ctx, wid)
	if err != nil {
		t.Fatalf("continue: %v", err)
	}
	after := lastMsg(v)
	t.Logf("[continue] +%d chars: %s", len(after.Content)-len(before), strings.TrimPrefix(after.Content, before))
	if !strings.HasPrefix(after.Content, strings.TrimRight(before, " \n")) {
		t.Errorf("continue rewrote the start of the reply:\nbefore %q\nafter  %q", before, after.Content)
	}
	if len(after.Content) <= len(before) {
		t.Logf("  note: continue added nothing")
	}
	checkReply(t, "continue", after, "Aria", "Mira")

	imp, err := c.Impersonate(ctx, wid)
	if err != nil {
		t.Fatalf("impersonate: %v", err)
	}
	t.Logf("[impersonate] %s", imp)
	if strings.TrimSpace(imp) == "" {
		t.Errorf("impersonation is empty")
	}
	for _, o := range []string{"Odo:", "Mira:"} {
		if strings.Contains(imp, "\n"+o) || strings.HasPrefix(imp, o) {
			t.Errorf("impersonation speaks for %s: %q", o, imp)
		}
	}
	if strings.HasPrefix(strings.TrimSpace(imp), "Aria:") {
		t.Errorf("impersonation keeps the player's name: %q", imp)
	}
	cv, _ := c.View(ctx, wid)
	if len(cv.Messages) != len(v.Messages) {
		t.Errorf("impersonation wrote to the transcript")
	}

	// Addressing an absent character brings her in.
	v, err = c.Send(ctx, wid, "*A hooded figure sits in the corner.* Mira? Is that you? Come, sit with us.", r.mira.ID)
	if err != nil {
		t.Fatalf("send to Mira: %v", err)
	}
	m = lastMsg(v)
	t.Logf("[@Mira] %s", m.Content)
	checkReply(t, "@Mira", m, "Aria", "Odo")
	present := false
	for _, ce := range v.Cast {
		if ce.ID == r.mira.ID {
			present = ce.Present
		}
	}
	if !present || m.SpeakerID != r.mira.ID {
		t.Errorf("addressing Mira: present=%v speaker=%s", present, m.SpeakerName)
	}

	// Narrator with carded characters present: its rule forbids their lines.
	v, err = c.Send(ctx, wid, "*I look around the room. What else is going on in here tonight?*", NarratorID)
	if err != nil {
		t.Fatalf("narrator: %v", err)
	}
	m = lastMsg(v)
	t.Logf("[narrator] %s", m.Content)
	checkReply(t, "narrator", m, "Aria", "Odo", "Mira")

	// Delete the last reply and check the transcript and the next view agree.
	v, err = c.Delete(ctx, wid, m.ID)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if lastMsg(v).ID == m.ID {
		t.Errorf("delete left the message")
	}
}

// TestLiveTrackers runs the tracker pass over a scripted exchange with clear changes, then
// undoes it, then runs it after a real reply.
func TestLiveTrackers(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{Time: true, Wardrobe: true, Relations: true, Presence: true}, false)
	ctx, c, wid := r.ctx, r.chat, r.w.ID
	clock0 := func() int { w, _ := r.st.World(ctx, wid); return w.Clock }

	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "I hang my soaked grey cloak on a peg by the fire and change into the dry linen shirt from my pack. \"Odo, I'll take that room for the night.\"")
	r.say(t, store.RoleCharacter, "Odo", r.odo.ID, "Odo beams and hands her a heavy iron key on a red ribbon. \"Second door upstairs. You saved my cellar from those rats last spring, Aria. You're a friend of this house now.\"")
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "I pocket the key and grin. \"Wake me in three hours, will you? I need sleep before the caravan.\"")
	r.say(t, store.RoleNarrator, "Narrator", "", "Three hours pass. The door bangs open and Mira strides in out of the rain, scowling, and drops onto the stool beside Aria.")
	r.say(t, store.RoleCharacter, "Mira", r.mira.ID, "\"You. The temple wants a word, sellsword. And I'm in a foul mood, so don't test me.\"")

	before, _ := c.Trackers(ctx, wid)
	start := time.Now()
	v, err := c.UpdateTrackers(ctx, wid)
	if err != nil {
		t.Fatalf("update trackers: %v", err)
	}
	t.Logf("pass took %s, clock %d → %d", time.Since(start).Round(time.Millisecond), r.w.Clock, clock0())
	if len(v.Changes) > 0 {
		d, _ := json.MarshalIndent(v.Changes[0].Delta, "", " ")
		t.Logf("delta: %s", d)
	} else {
		t.Errorf("the pass changed nothing over an exchange full of changes")
	}
	for _, tc := range v.Characters {
		t.Logf("  %-5s present=%-5v outfit=%q inv=%v mood=%q relation=%q close=%d", tc.Name, tc.Present, tc.State.Outfit, tc.State.Inventory, tc.State.Mood, tc.State.Relation, tc.State.Closeness)
	}
	if v.Unread != 0 {
		t.Errorf("unread after a pass = %d", v.Unread)
	}
	if clock0() <= r.w.Clock {
		t.Logf("  note: the three hours did not advance the clock")
	}
	miraIn := false
	for _, tc := range v.Characters {
		if tc.ID == r.mira.ID {
			miraIn = tc.Present
		}
	}
	t.Logf("Mira brought in by the pass: %v", miraIn)

	// Undo restores everything.
	u, err := c.UndoTrackers(ctx, wid)
	if err != nil {
		t.Fatalf("undo: %v", err)
	}
	if clock0() != r.w.Clock {
		t.Errorf("undo left the clock at %d, want %d", clock0(), r.w.Clock)
	}
	for i, tc := range u.Characters {
		var was TrackedCharacter
		for _, b := range before.Characters {
			if b.ID == tc.ID {
				was = b
			}
		}
		a, _ := json.Marshal(tc.State)
		b, _ := json.Marshal(was.State)
		if string(a) != string(b) || tc.Present != was.Present {
			t.Errorf("undo: %s is %s present=%v, was %s present=%v", tc.Name, a, tc.Present, b, was.Present)
		}
		_ = i
	}
	if u.Unread == 0 {
		t.Errorf("undo did not put the messages back as unread")
	}

	// Automatic pass after a real reply, then regenerate: the pass is undone and redone.
	saveTrackerOptions(ctx, r.st, TrackerOptions{Auto: true, Time: true, Wardrobe: true, Relations: true, Presence: true})
	if _, err := c.Send(ctx, wid, "*I stand, buckle on my longsword and toss Odo a silver coin.* Keep the room for me. Mira, lead the way.", r.mira.ID); err != nil {
		t.Fatalf("send: %v", err)
	}
	c.queue.idle()
	v1, _ := c.Trackers(ctx, wid)
	t.Logf("after reply: unread=%d changes=%d", v1.Unread, len(v1.Changes))
	if v1.Unread != 0 {
		t.Errorf("automatic pass left %d unread", v1.Unread)
	}
	if _, err := c.Regenerate(ctx, wid); err != nil {
		t.Fatalf("regenerate: %v", err)
	}
	c.queue.idle()
	v2, _ := c.Trackers(ctx, wid)
	t.Logf("after regenerate: unread=%d changes=%d", v2.Unread, len(v2.Changes))
	if v2.Unread != 0 {
		t.Errorf("pass after regenerate left %d unread", v2.Unread)
	}
	a, _ := c.Activity(ctx, wid)
	for _, e := range a.Entries {
		t.Logf("  activity %s %s %s n=%d err=%s %dms", e.Kind, e.Status, e.Code, e.N, e.ErrorCode, e.Ms)
		if e.Status == "failed" {
			t.Errorf("background step failed: %+v", e)
		}
	}
}

// TestLiveLoreAndPlaces reads a small lorebook for places with the real model, checks the
// map it draws, and checks keyword and semantic lore reach the prompt.
func TestLiveLoreAndPlaces(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	ctx, c, wid := r.ctx, r.chat, r.w.ID
	ls := NewLoreService(c)
	ms := NewMapService(r.st, c.queue)
	lv, err := ls.CreateBook(ctx, wid, "Varra")
	if err != nil {
		t.Fatal(err)
	}
	book := lv.Books[0].ID
	entries := []store.LoreEntry{
		{Title: "Ashford", Keys: []string{"Ashford"}, Content: "Ashford is a walled river town a day's ride north of the harbour, known for its stone bridge."},
		{Title: "Ashford Bridge", Keys: []string{"Ashford bridge", "stone bridge"}, Content: "The old stone bridge at Ashford, where smugglers meet at midnight. It lies just outside Ashford's south gate."},
		{Title: "Mirror Lake", Keys: []string{"Mirror Lake"}, Content: "A cold lake an hour's walk north of the Gilded Eel, ringed by reeds. Fishermen say something lives in it."},
		{Title: "Kingdom of Varra", Keys: []string{"Varra"}, Content: "The trade kingdom of Varra, ruled from the harbour city by a merchant council."},
		{Title: "The Sunstone", Keys: []string{"Sunstone"}, Content: "The Sunstone of Varra is a relic that glows at dawn. It was stolen from the temple vault."},
		{Title: "Temple vows", Keys: []string{"zzzunused"}, Semantic: true, Content: "Priests of the Temple of Varra are sworn to silence about the relics hidden under the altar."},
	}
	for _, e := range entries {
		e.LorebookID, e.Enabled, e.WholeWords = book, true, true
		if _, err := ls.SaveEntry(ctx, wid, e); err != nil {
			t.Fatal(err)
		}
	}

	start := time.Now()
	ps, err := ls.ReadPlaces(ctx, wid)
	if err != nil {
		t.Fatalf("read places: %v", err)
	}
	t.Logf("read places in %s: %+v", time.Since(start).Round(time.Millisecond), ps)
	got, _ := ls.Entries(ctx, wid, book)
	for _, e := range got {
		t.Logf("  %-18s place=%-3s name=%q", e.Title, e.Place, e.PlaceName)
		if e.Place == "" {
			t.Errorf("%s was not read", e.Title)
		}
		if (e.Title == "Kingdom of Varra" || e.Title == "The Sunstone" || e.Title == "Temple vows") && e.Place == "yes" {
			t.Errorf("%s read as a travelable place", e.Title)
		}
		if (e.Title == "Ashford" || e.Title == "Mirror Lake") && e.Place != "yes" {
			t.Errorf("%s not read as a place", e.Title)
		}
	}
	mv, _ := ms.View(ctx, wid)
	names := map[string]string{}
	for _, l := range mv.Locations {
		names[l.ID] = l.Name
		t.Logf("  map: %s (%.0f,%.0f)", l.Name, l.X, l.Y)
	}
	for _, cn := range mv.Connections {
		t.Logf("  way: %s — %s %d min", names[cn.A], names[cn.B], cn.Minutes)
	}

	// Keyword lore and semantic lore in the real prompt.
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "Odo, what do you know about the Sunstone? And is the road to Ashford safe?")
	p, err := c.Preview(ctx, wid, r.odo.ID)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := json.Marshal(p.Messages)
	s := string(all)
	if !strings.Contains(s, "glows at dawn") {
		t.Errorf("Sunstone lore is not in the prompt")
	}
	if !strings.Contains(s, "stone bridge") {
		t.Errorf("Ashford lore is not in the prompt")
	}
	if strings.Contains(s, "Fishermen say something lives") {
		t.Errorf("Mirror Lake lore activated with no key")
	}
	r.say(t, store.RoleCharacter, "Odo", r.odo.ID, "\"The priests keep something hidden beneath the altar, and they never speak of it to anyone.\"")
	p, _ = c.Preview(ctx, wid, r.odo.ID)
	all, _ = json.Marshal(p.Messages)
	t.Logf("semantic entry active after a related line: %v", strings.Contains(string(all), "sworn to silence"))
	lt, err := ls.Test(ctx, wid, "The priests keep something hidden beneath the altar, and they never speak of it.")
	if err == nil {
		b, _ := json.Marshal(lt)
		t.Logf("lore test: %s", b)
	}

	// A real reply naming a place grows it on the map (it is already drawn, so nothing new).
	v, err := c.Send(ctx, wid, "Then I'll ride for Ashford at first light.", r.odo.ID)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	t.Logf("Odo: %s", lastMsg(v).Content)
	checkReply(t, "lore reply", lastMsg(v), "Aria", "Mira")
	c.queue.idle()
	mv2, _ := ms.View(ctx, wid)
	if len(mv2.Locations) < len(mv.Locations) {
		t.Errorf("places vanished after a reply: %d → %d", len(mv.Locations), len(mv2.Locations))
	}

	// Travel to a drawn place.
	var ashford string
	for _, l := range mv2.Locations {
		if strings.EqualFold(l.Name, "Ashford") {
			ashford = l.ID
		}
	}
	if ashford != "" {
		v, err = c.Travel(ctx, wid, ashford, nil)
		if err != nil {
			t.Fatalf("travel: %v", err)
		}
		t.Logf("travel: %s; now at %v, clock %+v", lastMsg(v).Content, v.Location != nil && v.Location.ID == ashford, v.Clock)
	}
}

// TestLiveDraft drafts a card for somebody the story introduced without one.
func TestLiveDraft(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "I walk down to the docks.")
	r.say(t, store.RoleNarrator, "Narrator", "", "An old ferryman with one milky eye and a tattooed scalp leans on his pole, humming a sea shanty. He calls himself Grell and charges double after dark.")
	cv, _ := r.chat.View(r.ctx, r.w.ID)
	start := time.Now()
	d, err := r.chat.DraftCharacter(r.ctx, r.w.ID, lastMsg(cv).ID, "the ferryman")
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	b, _ := json.MarshalIndent(d, "", " ")
	t.Logf("draft in %s: %s", time.Since(start).Round(time.Millisecond), b)
	if d.Name == "" || d.Description == "" {
		t.Errorf("draft is missing a name or description")
	}
	if !strings.Contains(strings.ToLower(d.Name), "grell") {
		t.Logf("  note: the draft did not use the name the story gave (Grell)")
	}
}

// TestLiveSession plays a short session with every background step on, as the user would,
// and fails if any background step fails.
func TestLiveSession(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{Auto: true, Time: true, Wardrobe: true, Relations: true, Presence: true, Threads: true, Seeds: true}, true)
	ctx, c, wid := r.ctx, r.chat, r.w.ID
	road, _ := r.st.CreateLocation(ctx, wid, "North Road", "The caravan road north, muddy and rutted.", 0, 0)
	r.st.Connect(ctx, wid, r.tavern.ID, road.ID, 240)
	r.st.SetCharacterLocation(ctx, r.mira.ID, r.tavern.ID)

	lines := []struct{ text, to string }{
		{"*I push in out of the rain and drop onto a stool.* Evening, Odo. Anything warm?", ""},
		{"Any work going? I'm short on coin.", r.odo.ID},
		{"A caravan? Who do I ask for?", r.odo.ID},
		{"*I notice the hooded woman in the corner watching me.* Something you want, friend?", r.mira.ID},
		{"Why should I trust you?", r.mira.ID},
		{"*I finish my drink and look out at the storm.*", NarratorID},
		{"Fine. Odo, a room for the night. I leave at dawn.", r.odo.ID},
		{"*I head upstairs and sleep until dawn.*", NarratorID},
		{"*At dawn I come down, shoulder my pack and say goodbye.* Thanks for everything, Odo.", r.odo.ID},
	}
	for i, l := range lines {
		start := time.Now()
		v, err := c.Send(ctx, wid, l.text, l.to)
		if err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
		m := lastMsg(v)
		t.Logf("[%d %s %s] %s", i, m.SpeakerName, time.Since(start).Round(time.Millisecond), m.Content)
		checkReply(t, "turn", m, "Aria")
		if v.Pending != nil {
			t.Logf("  roll asked: %+v", *v.Pending)
			if _, err := c.ResolveRoll(ctx, wid, true); err != nil {
				t.Fatalf("resolve roll: %v", err)
			}
		}
		c.queue.idle()
	}
	v, err := c.Travel(ctx, wid, road.ID, nil)
	if err != nil {
		t.Fatalf("travel: %v", err)
	}
	t.Logf("travel: %s", lastMsg(v).Content)
	v, err = c.Send(ctx, wid, "*I walk north along the muddy road, keeping an eye on the treeline.*", NarratorID)
	if err != nil {
		t.Fatalf("on the road: %v", err)
	}
	t.Logf("[road] %s", lastMsg(v).Content)
	c.queue.idle()

	ms := NewMemoryService(c)
	mv, err := ms.View(ctx, wid)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("memory: %d events, embedded=%d unread=%d model=%s", len(mv.Events), mv.Status.Embedded, mv.Status.Unread, mv.Status.EmbedModel)
	for _, e := range mv.Events {
		t.Logf("  %-9s imp=%d [%d-%d] %v :: %s", e.Origin, e.Importance, e.FromIdx, e.ToIdx, e.WitnessNames, e.Text)
	}
	tv, _ := c.Trackers(ctx, wid)
	for _, tc := range tv.Characters {
		t.Logf("  %-5s present=%-5v outfit=%q inv=%v mood=%q relation=%q close=%d", tc.Name, tc.Present, tc.State.Outfit, tc.State.Inventory, tc.State.Mood, tc.State.Relation, tc.State.Closeness)
	}
	for _, th := range tv.Threads {
		t.Logf("  thread %-6s %q", th.Status, th.Text)
	}
	a, _ := c.Activity(ctx, wid)
	for _, e := range a.Entries {
		t.Logf("  activity %-9s %-7s %-12s n=%d m=%d err=%s %dms", e.Kind, e.Status, e.Code, e.N, e.M, e.ErrorCode, e.Ms)
		if e.Status == "failed" {
			t.Errorf("background step failed: %+v", e)
		}
	}
	p, _ := c.Preview(ctx, wid, NarratorID)
	t.Logf("final prompt: %d tokens of %d, ghosted %d, history used %d dropped %d", p.Tokens, p.ContextSize, p.Ghosted, p.HistoryUsed, p.HistoryDropped)
	for _, b := range p.Blocks {
		t.Logf("  block %-20s %d", b.Name, b.Tokens)
	}
	if p.Tokens+p.MaxTokens > p.ContextSize {
		t.Errorf("prompt overflows: %d + %d > %d", p.Tokens, p.MaxTokens, p.ContextSize)
	}
}
