package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

const (
	socialBreach    = "Odo broke his promise to Mira."
	socialReconcile = "Odo apologised to Mira and repaid her."
	socialFollowUp  = "Mira lent Odo her ladder again."
	socialAnswer    = `{"cause":"Odo","trust":"grew","events":[
		{"text":"` + socialFollowUp + `","characters":["Mira","Odo"],"witnesses":["Mira","Odo"],"importance":9,"persist":true},
		{"text":"Odo thanked Mira twice.","characters":["Mira","Odo"],"witnesses":["Mira","Odo"],"importance":4,"persist":false}],
		"moves":[{"name":"Odo","to":"Tower"}],"rumour":{"text":"Rumour: Odo pays his debts.","place":"Market"}}`
	beaSecret   = "Bea saw Mira hide a key under the well."
	miraPrivate = "Mira counted her savings alone."
	playerNote  = "Find the missing seabird"
)

type socialWorld struct {
	*chatFixture
	ids            map[string]string
	mira, odo, bea store.Character
	v              ChatView
	reconcile      string
}

// Mira and Odo share the market and the player is at the docks. Bea, at
// the tower, holds a memory nobody else saw. The pair witnessed a breach
// and a newer reconciliation.
func newSocialWorld(t *testing.T) *socialWorld {
	t.Helper()
	f, ids, mira, v := meanwhileFixture(t)
	ctx, id := f.ctx, f.world.ID
	m := NewMapService(f.st, f.chat.queue)
	w := &socialWorld{chatFixture: f, ids: ids, mira: mira, v: v}
	w.odo = f.npc(t, "Odo", "")
	w.bea = f.npc(t, "Bea", "")
	for who, place := range map[string]string{w.odo.ID: "Market", w.bea.ID: "Tower"} {
		_, err := m.PlaceCharacter(ctx, id, who, ids[place])
		must(t, err)
	}
	var err error
	w.odo, err = f.st.Character(ctx, w.odo.ID)
	must(t, err)
	w.bea, err = f.st.Character(ctx, w.bea.ID)
	must(t, err)
	pair := []string{mira.ID, w.odo.ID, v.PlayerID}
	w.add(t, store.NewEvent{Text: socialBreach, Kind: "conflict", Importance: 7, Origin: store.OriginChat,
		Characters: []string{"Odo", "Mira"}, Witnesses: pair})
	w.reconcile = w.add(t, store.NewEvent{Text: socialReconcile, Kind: "relationship", Importance: 6, Origin: store.OriginChat,
		Characters: []string{"Odo", "Mira"}, Witnesses: pair})
	w.add(t, store.NewEvent{Text: beaSecret, Kind: "other", Importance: 8, Origin: store.OriginManual,
		Characters: []string{"Bea", "Mira"}, Witnesses: []string{w.bea.ID}})
	w.add(t, store.NewEvent{Text: miraPrivate, Kind: "other", Importance: 5, Origin: store.OriginManual,
		Characters: []string{"Mira"}, Witnesses: []string{mira.ID}})
	_, err = f.chat.AddThread(ctx, id, ThreadInput{Text: playerNote})
	must(t, err)
	return w
}

func (w *socialWorld) add(t *testing.T, e store.NewEvent) string {
	t.Helper()
	id, err := w.st.AddEvent(w.ctx, w.world.ID, e)
	must(t, err)
	return id
}

// travel ends the scene, which advances the transition count.
func (w *socialWorld) travel(t *testing.T, place string) {
	t.Helper()
	_, err := w.chat.Travel(w.ctx, w.world.ID, w.ids[place], nil)
	must(t, err)
}

// tableCounts counts the rows of every table. A social pass may only add
// memories and move the world's mark.
func (w *socialWorld) tableCounts(t *testing.T) map[string]int {
	t.Helper()
	rows, err := w.st.DB().Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	must(t, err)
	var names []string
	for rows.Next() {
		var n string
		must(t, rows.Scan(&n))
		names = append(names, n)
	}
	must(t, rows.Close())
	out := map[string]int{}
	for _, n := range names {
		var c int
		must(t, w.st.DB().QueryRow(`SELECT COUNT(*) FROM "`+n+`"`).Scan(&c))
		out[n] = c
	}
	return out
}

func (w *socialWorld) characters(t *testing.T) []store.Character {
	t.Helper()
	var out []store.Character
	for _, id := range []string{w.mira.ID, w.odo.ID, w.bea.ID, w.v.PlayerID} {
		c, err := w.st.Character(w.ctx, id)
		must(t, err)
		out = append(out, c)
	}
	return out
}

func (w *socialWorld) followUps(t *testing.T) []store.Event {
	t.Helper()
	events, err := w.st.Events(w.ctx, w.world.ID)
	must(t, err)
	return slices.DeleteFunc(events, func(e store.Event) bool { return e.Origin != store.OriginMeanwhile })
}

func TestSocialPassWritesOneSharedFollowUp(t *testing.T) {
	w := newSocialWorld(t)
	ctx, id := w.ctx, w.world.ID
	beforeRows, beforeCast := w.tableCounts(t), w.characters(t)
	wants, err := w.st.LiveWants(ctx, id)
	must(t, err)
	w.model.picks = []string{socialAnswer}
	ran, err := w.chat.meanwhile(ctx, id)
	must(t, err)
	if !ran || len(w.model.requests) != 1 {
		t.Fatalf("ran=%t calls=%d", ran, len(w.model.requests))
	}
	body := w.model.lastPrompt()
	if strings.Count(body, socialReconcile) != 1 || !strings.Contains(body, "between Odo and Mira") {
		t.Errorf("request lacks the one shared incident:\n%s", body)
	}
	for _, leak := range []string{socialBreach, "Bea", "under the well", "savings", "seabird", "Docks", "Tower", "Tavern", "rumour"} {
		if strings.Contains(body, leak) {
			t.Errorf("request exposed %q:\n%s", leak, body)
		}
	}
	if mt, _ := w.model.lastRequest()["max_tokens"].(float64); mt != 240 {
		t.Errorf("max_tokens = %v", w.model.lastRequest()["max_tokens"])
	}

	got := w.followUps(t)
	if len(got) != 1 {
		t.Fatalf("follow-ups = %+v", got)
	}
	e := got[0]
	wit := slices.Clone(e.Witnesses)
	slices.Sort(wit)
	pair := []string{w.mira.ID, w.odo.ID}
	slices.Sort(pair)
	if e.Text != socialFollowUp || e.Kind != "relationship" || !slices.Equal(wit, pair) ||
		e.LocationID != w.ids["Market"] || e.Importance != 5 || e.Persist ||
		!slices.Equal(e.Characters, []string{"Odo", "Mira"}) {
		t.Errorf("follow-up = %+v", e)
	}

	// Only memories and the mark changed: no move, rumour, thread, card,
	// tracker, relationship, inventory or goal.
	afterRows := w.tableCounts(t)
	for table, n := range afterRows {
		if n != beforeRows[table] && !strings.HasPrefix(table, "event") {
			t.Errorf("table %s changed from %d to %d rows", table, beforeRows[table], n)
		}
	}
	if !slices.EqualFunc(beforeCast, w.characters(t), func(a, b store.Character) bool { return fmt.Sprint(a) == fmt.Sprint(b) }) {
		t.Errorf("a character changed")
	}
	after, err := w.st.LiveWants(ctx, id)
	must(t, err)
	if fmt.Sprint(after) != fmt.Sprint(wants) {
		t.Errorf("wants changed: %v -> %v", wants, after)
	}
	mark, _, err := w.st.MeanwhileMark(ctx, id)
	must(t, err)
	if mark != w.v.SceneID {
		t.Errorf("mark = %s", mark)
	}

	// Re-entering the same scene spends nothing.
	ran, err = w.chat.meanwhile(ctx, id)
	must(t, err)
	if ran || len(w.model.requests) != 1 {
		t.Fatalf("second pass for one scene: ran=%t calls=%d", ran, len(w.model.requests))
	}

	// Only the pair recalls it. The player and Bea never saw it.
	for who, ok := range map[string]bool{w.mira.ID: true, w.odo.ID: true, w.bea.ID: false, w.v.PlayerID: false} {
		d, err := NewMemoryService(w.chat).Debug(ctx, id, who, "ladder")
		must(t, err)
		found := slices.ContainsFunc(d.Hits, func(h DebugHit) bool { return h.Event.ID == e.ID })
		if found != ok {
			t.Errorf("recall for %s = %t", who, found)
		}
	}

	// The follow-up cannot feed itself, and the older breach cannot come
	// back on the next social transition.
	w.travel(t, "Tavern")
	if in := offstagePlan(t, w.chatFixture); in.Social || in.Goal != "" {
		t.Errorf("odd transition was not ordinary: %+v", in)
	}
	w.travel(t, "Docks")
	if in := offstagePlan(t, w.chatFixture); in.Social {
		t.Errorf("incident reused: %+v", in)
	}
}

// The switch works both ways: without it the same world gets the ordinary pass.
func TestSocialFollowUpsSwitch(t *testing.T) {
	if !socialFollowUps {
		t.Fatal("social follow-ups are off by default")
	}
	w := newSocialWorld(t)
	t.Cleanup(func() { socialFollowUps = true })
	socialFollowUps = false
	in := offstagePlan(t, w.chatFixture)
	if in.Focused() || len(in.Characters) != 3 {
		t.Fatalf("plan = %+v", in)
	}
	body := joinMessages(meanwhileRequest(in).Messages)
	for _, leak := range []string{beaSecret, miraPrivate, playerNote} {
		if strings.Contains(body, leak) {
			t.Errorf("ordinary request exposed %q", leak)
		}
	}
}

// Edits made while the request is in flight discard the answer. The scene
// still counts as processed, as for any other stale answer.
func TestSocialEditsOvertakeAnswer(t *testing.T) {
	for _, change := range []string{"witness", "text", "deleted", "location", "present", "renamed"} {
		t.Run(change, func(t *testing.T) {
			w := newSocialWorld(t)
			ctx, id := w.ctx, w.world.ID
			changed := false
			w.chat.queue.setEmitter(func(name string, data any) {
				state, ok := data.(ChatState)
				if !ok || state.Stage != StageMeanwhile || changed {
					return
				}
				changed = true
				switch change {
				case "witness":
					must(t, w.st.UpdateEvent(ctx, w.reconcile, store.EventEdit{Text: socialReconcile, Witnesses: []string{w.mira.ID, w.v.PlayerID}}))
				case "text":
					must(t, w.st.UpdateEvent(ctx, w.reconcile, store.EventEdit{Text: "Odo ignored Mira.", Witnesses: []string{w.mira.ID, w.odo.ID}}))
				case "deleted":
					must(t, w.st.DeleteEvent(ctx, w.reconcile))
				case "location":
					must(t, w.st.SetCharacterLocation(ctx, w.odo.ID, w.ids["Tower"]))
				case "present":
					_, err := w.chat.SetPresent(ctx, id, w.odo.ID, true)
					must(t, err)
				case "renamed":
					_, err := w.st.DB().Exec(`UPDATE characters SET name = 'Oda' WHERE id = ?`, w.odo.ID)
					must(t, err)
				}
			})
			w.model.picks = []string{socialAnswer}
			ran, err := w.chat.meanwhile(ctx, id)
			must(t, err)
			if !changed || !ran || len(w.model.requests) != 1 {
				t.Fatalf("changed=%t ran=%t calls=%d", changed, ran, len(w.model.requests))
			}
			if got := w.followUps(t); len(got) != 0 {
				t.Fatalf("stale answer committed: %+v", got)
			}
			mark, _, err := w.st.MeanwhileMark(ctx, id)
			must(t, err)
			if mark != w.v.SceneID {
				t.Errorf("mark = %s", mark)
			}
		})
	}
}

// A failed write leaves nothing behind, and the same scene can retry.
func TestSocialRollbackAndRetry(t *testing.T) {
	w := newSocialWorld(t)
	ctx, id := w.ctx, w.world.ID
	prev, _, err := w.st.MeanwhileMark(ctx, id)
	must(t, err)
	_, err = w.st.DB().Exec(fmt.Sprintf(`CREATE TRIGGER interrupt_save BEFORE INSERT ON event_witnesses
		WHEN (SELECT clock FROM worlds) = %d AND NEW.character_id = '%s'
		BEGIN SELECT RAISE(ABORT,'synthetic write failure'); END`, w.v.Clock.Minutes, w.odo.ID))
	must(t, err)
	w.model.picks = []string{socialAnswer, socialAnswer}
	ran, err := w.chat.meanwhile(ctx, id)
	if !ran || apperr.CodeOf(err) != apperr.CodeStorage {
		t.Fatalf("ran=%t err=%v", ran, err)
	}
	mark, _, err := w.st.MeanwhileMark(ctx, id)
	must(t, err)
	if got := w.followUps(t); len(got) != 0 || mark != prev {
		t.Fatalf("partial write: %+v mark=%s", got, mark)
	}
	if hits, err := w.st.SearchEvents(ctx, id, "ladder", 10); err != nil || len(hits) != 0 {
		t.Fatalf("search index kept %d rows: %v", len(hits), err)
	}
	must(t, w.st.AdvanceClock(ctx, id, 1))
	ran, err = w.chat.meanwhile(ctx, id)
	must(t, err)
	if got := w.followUps(t); !ran || len(got) != 1 || len(got[0].Witnesses) != 2 || len(w.model.requests) != 2 {
		t.Fatalf("retry ran=%t follow-ups=%+v calls=%d", ran, got, len(w.model.requests))
	}
}

// A reconciliation in a window waiting for extraction again is not evidence,
// and the older breach must not stand in for it.
func TestSocialIgnoresDirtyWindows(t *testing.T) {
	w := newSocialWorld(t)
	ctx, id := w.ctx, w.world.ID
	must(t, w.st.DeleteEvent(ctx, w.reconcile))
	_, err := w.st.SaveWindow(ctx, id, "", w.v.SceneID, 0, 0, []store.NewEvent{{Text: socialReconcile, Kind: "relationship",
		Importance: 6, Origin: store.OriginChat, Characters: []string{"Odo", "Mira"}, Witnesses: []string{w.mira.ID, w.odo.ID}}})
	must(t, err)
	in := offstagePlan(t, w.chatFixture)
	if !in.Social || !slices.Equal(in.Shared, []string{socialReconcile}) {
		t.Fatalf("clean window: %+v", in)
	}
	must(t, w.st.MarkWindowsDirty(ctx, id, 0))
	in = offstagePlan(t, w.chatFixture)
	// A pending reconciliation still settles the older breach.
	if in.Social || slices.Contains(in.Shared, socialReconcile) || slices.Contains(in.Shared, socialBreach) {
		t.Fatalf("dirty window: %+v", in)
	}
}

// Two pairs at different places take turns and never see each other.
func TestSocialIndependentPairs(t *testing.T) {
	w := newSocialWorld(t)
	ctx, id := w.ctx, w.world.ID
	cal := w.npc(t, "Cal", "")
	_, err := NewMapService(w.st, w.chat.queue).PlaceCharacter(ctx, id, cal.ID, w.ids["Tower"])
	must(t, err)
	const theft = "Cal stole Bea's ledger."
	w.add(t, store.NewEvent{Text: theft, Kind: "conflict", Importance: 8, Origin: store.OriginChat,
		Characters: []string{"Cal", "Bea"}, Witnesses: []string{cal.ID, w.bea.ID}})
	// The newest incident goes first.
	w.model.picks = []string{`{"cause":"Cal","trust":"hurt","events":[{"text":"Bea locked her desk against Cal.","characters":["Bea","Cal"],"witnesses":["Bea","Cal"],"importance":3,"persist":false}],"moves":[]}`}
	ran, err := w.chat.meanwhile(ctx, id)
	must(t, err)
	body := w.model.lastPrompt()
	if !ran || !strings.Contains(body, theft) || strings.Contains(body, "Mira") || strings.Contains(body, "Odo") {
		t.Fatalf("first pair request:\n%s", body)
	}
	w.travel(t, "Tavern")
	w.travel(t, "Docks")
	in := offstagePlan(t, w.chatFixture)
	all := joinMessages(meanwhileRequest(in).Messages)
	if !in.Social || !slices.Equal(in.Shared, []string{socialReconcile}) || strings.Contains(all, "Bea") || strings.Contains(all, "desk") {
		t.Fatalf("second pair: %+v\n%s", in, all)
	}
}

// An empty answer leaves the incident open, and age alone never closes
// one. Both are current behaviour, recorded for the roadmap.
func TestSocialEmptyAndOldIncidents(t *testing.T) {
	w := newSocialWorld(t)
	ctx, id := w.ctx, w.world.ID
	for i := range 30 {
		w.add(t, store.NewEvent{Text: fmt.Sprintf("Mira and Odo served customer %d.", i), Kind: "other", Importance: 3,
			Origin: store.OriginChat, Characters: []string{"Mira", "Odo"}, Witnesses: []string{w.mira.ID, w.odo.ID}})
	}
	w.model.picks = []string{`{"events":[],"moves":[]}`}
	ran, err := w.chat.meanwhile(ctx, id)
	must(t, err)
	if !ran || len(w.followUps(t)) != 0 || !strings.Contains(w.model.lastPrompt(), socialReconcile) {
		t.Fatalf("old incident not offered or empty answer wrote something")
	}
	w.travel(t, "Tavern")
	w.travel(t, "Docks")
	if in := offstagePlan(t, w.chatFixture); !in.Social || !slices.Equal(in.Shared, []string{socialReconcile}) {
		t.Fatalf("after an empty answer: %+v", in)
	}
}

// A private goal and a social incident share the even transitions; odd
// ones stay ordinary. The social request never sees the goal.
func TestSocialSchedulingWithPrivateGoals(t *testing.T) {
	w := newSocialWorld(t)
	ctx, id := w.ctx, w.world.ID
	const goal = "save enough for a new forge"
	offstageWant(t, w.chatFixture, w.mira.ID, goal)
	var kinds []string
	answers := map[string]string{
		"goal":     `{"events":[{"text":"Mira sold her spare chisels.","characters":["Mira"],"witnesses":["Mira"]}],"moves":[]}`,
		"social":   socialAnswer,
		"ordinary": `{"events":[],"moves":[],"rumour":{"text":"Rumour: the forge is for sale."}}`,
	}
	for i, place := range []string{"Tavern", "Docks", "Tavern", "Docks", ""} {
		in := offstagePlan(t, w.chatFixture)
		kind := "ordinary"
		switch {
		case in.Goal != "":
			kind = "goal"
		case in.Social:
			kind = "social"
		}
		kinds = append(kinds, kind)
		w.model.picks = []string{answers[kind]}
		ran, err := w.chat.meanwhile(ctx, id)
		must(t, err)
		if !ran || len(w.model.requests) != i+1 {
			t.Fatalf("transition %d: ran=%t calls=%d", i, ran, len(w.model.requests))
		}
		if body := w.model.lastPrompt(); kind == "social" && (strings.Contains(body, goal) || strings.Contains(body, "chisels")) {
			t.Errorf("social request exposed private context:\n%s", body)
		}
		if place != "" {
			w.travel(t, place)
		}
	}
	// The goal takes the first even transition, the incident the second.
	// The goal then waits for new evidence, so nothing private follows.
	if want := "goal ordinary social ordinary ordinary"; strings.Join(kinds, " ") != want {
		t.Errorf("schedule = %v, want %s", kinds, want)
	}
}
