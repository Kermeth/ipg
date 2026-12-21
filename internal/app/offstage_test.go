package app

import (
	"slices"
	"strings"
	"testing"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

func offstagePlan(t *testing.T, f *chatFixture) prompt.MeanwhileInput {
	t.Helper()
	ctx, id := f.ctx, f.world.ID
	sc, err := f.chat.load(ctx, id)
	must(t, err)
	_, last, err := f.st.MeanwhileMark(ctx, id)
	must(t, err)
	p, err := f.chat.planMeanwhile(ctx, sc, last)
	must(t, err)
	return p.input
}

func offstageWant(t *testing.T, f *chatFixture, who, text string) string {
	t.Helper()
	v, err := NewArcService(f.chat).Add(f.ctx, f.world.ID, who, ArcRowInput{Kind: store.ArcWant, Text: text})
	must(t, err)
	for _, r := range v.Live {
		if r.Kind == store.ArcWant && r.Text == text {
			return r.ID
		}
	}
	t.Fatalf("no current want %q", text)
	return ""
}

func TestOffstageGoalIsPrivate(t *testing.T) {
	f, ids, mira, v := meanwhileFixture(t)
	ctx, id := f.ctx, f.world.ID
	odo := f.npc(t, "Odo", "")
	bea := f.npc(t, "Bea", "")
	_, err := f.chat.SetPresent(ctx, id, bea.ID, true)
	must(t, err)
	const want = "prepare a secret gift before the fair"
	offstageWant(t, f, mira.ID, want)
	offstageWant(t, f, odo.ID, "protect the tidewatcher")
	offstageWant(t, f, bea.ID, "help the innkeeper")
	_, err = f.chat.AddThread(ctx, id, ThreadInput{Text: "Find the missing seabird"})
	must(t, err)
	for _, e := range []store.NewEvent{
		{Text: "Mira found a scarlet ribbon.", Witnesses: []string{mira.ID}},
		{Text: "Odo overheard the password.", Witnesses: []string{odo.ID}, Characters: []string{"Mira"}},
	} {
		_, err := f.st.AddEvent(ctx, id, e)
		must(t, err)
	}
	f.model.picks = []string{`{"events":[
		{"text":"Odo took Mira's ribbon.","characters":["Odo"],"witnesses":["Mira"]},
		{"text":"Mira folded a paper crane.","characters":["Mira"],"witnesses":["Mira"],"importance":10,"persist":true},
		{"text":"Mira sold the crane.","characters":["Mira"]}],
		"moves":[{"name":"Mira","to":"Tower"}],"rumour":{"text":"The gift is ready."}}`}
	ran, err := f.chat.meanwhile(ctx, id)
	must(t, err)
	if !ran || len(f.model.requests) != 1 {
		t.Fatalf("first update calls=%d", len(f.model.requests))
	}
	body := f.model.lastPrompt()
	for _, word := range []string{"Odo", "Bea", "password", "tidewatcher", "innkeeper", "seabird", "Docks", "Tower"} {
		if strings.Contains(body, word) {
			t.Errorf("owner's prompt exposed %q", word)
		}
	}
	if !strings.Contains(body, "scarlet ribbon") || strings.Count(body, want) != 1 {
		t.Errorf("missing own context in %s", body)
	}
	events, err := f.st.Events(ctx, id)
	must(t, err)
	e := events[len(events)-1]
	if len(events) != 3 || e.Text != "Mira folded a paper crane." || !slices.Equal(e.Witnesses, []string{mira.ID}) ||
		e.Origin != store.OriginMeanwhile || e.LocationID != ids["Market"] || e.Persist || e.Importance != 5 {
		t.Fatalf("offstage events=%+v", events)
	}
	who, err := f.st.Character(ctx, mira.ID)
	must(t, err)
	threads, err := f.st.Threads(ctx, id)
	must(t, err)
	if who.LocationID != ids["Market"] || len(threads) != 1 || threads[0].Status != store.ThreadOpen {
		t.Fatalf("private action affected location or thread: %s %+v", who.LocationID, threads)
	}
	ran, err = f.chat.meanwhile(ctx, id)
	must(t, err)
	if ran || len(f.model.requests) != 1 {
		t.Fatal("second update for a completed scene")
	}
	// In the next ordinary pass neither a second writer nor a potential
	// rumour is entitled to Mira's memory or the player's journal.
	_, err = f.chat.Travel(ctx, id, ids["Tavern"], nil)
	must(t, err)
	in := offstagePlan(t, f)
	if in.Goal != "" || !in.Rumour {
		t.Fatalf("ordinary turn=%+v", in)
	}
	ordinary := joinMessages(meanwhileRequest(in).Messages)
	for _, word := range []string{"scarlet", "password", "paper crane", want, "seabird", "tidewatcher", "innkeeper"} {
		if strings.Contains(ordinary, word) {
			t.Errorf("ordinary request exposed %q", word)
		}
	}
	// The witness can recall the action on meeting the player. Presence
	// alone does not disclose it to the narrator or another writer.
	_, err = f.chat.Travel(ctx, id, ids["Market"], nil)
	must(t, err)
	_, err = f.chat.SetPresent(ctx, id, odo.ID, true)
	must(t, err)
	for _, writer := range []string{mira.ID, odo.ID, NarratorID} {
		p, err := f.chat.Preview(ctx, id, writer)
		must(t, err)
		body := joinMessages(p.Messages)
		if strings.Contains(body, "paper crane") != (writer == mira.ID) || strings.Contains(body, want) != (writer == mira.ID) {
			t.Errorf("wrong scope for %s: action=%t goal=%t", writer, strings.Contains(body, "paper crane"), strings.Contains(body, want))
		}
	}
	d, err := NewMemoryService(f.chat).Debug(ctx, id, v.PlayerID, "paper crane")
	must(t, err)
	for _, hit := range d.Hits {
		if hit.Event.ID == e.ID {
			t.Fatal("the player recalled an unwitnessed action")
		}
	}
}

func TestOffstageGoalSelection(t *testing.T) {
	f, ids, mira, _ := meanwhileFixture(t)
	ctx, id := f.ctx, f.world.ID
	odo := f.npc(t, "Odo", "")
	g := NewArcService(f.chat)
	row := offstageWant(t, f, mira.ID, "first")
	offstageWant(t, f, odo.ID, "other")
	want := func(goal string) {
		t.Helper()
		for range 2 {
			in := offstagePlan(t, f)
			if in.Goal != goal || (goal != "" && (in.Rumour || len(in.Characters) != 1 || len(in.Places) != 0 || len(in.Threads) != 0)) {
				t.Fatalf("wanted %q, got %+v", goal, in)
			}
		}
	}
	want("first")
	_, err := g.Save(ctx, id, row, ArcRowInput{Kind: store.ArcWant, Text: "amended"})
	must(t, err)
	want("amended")
	opts := defaultGrowthOptions()
	opts.On = false
	must(t, saveGrowthOptions(ctx, f.st, opts))
	want("")
	opts.On, opts.Wants = true, false
	must(t, saveGrowthOptions(ctx, f.st, opts))
	want("")
	must(t, saveGrowthOptions(ctx, f.st, defaultGrowthOptions()))
	// The scene ordinal stays stable across retries and no-action answers.
	for i, goal := range []string{"", "other", "", "amended"} {
		f.model.picks = []string{`{"events":[],"moves":[]}`}
		_, err := f.chat.meanwhile(ctx, id)
		must(t, err)
		_, err = f.chat.Travel(ctx, id, ids[[]string{"Tavern", "Docks"}[i%2]], nil)
		must(t, err)
		want(goal)
	}
	_, err = g.Delete(ctx, id, row)
	must(t, err)
	want("other")
	_, err = f.chat.SetPresent(ctx, id, odo.ID, true)
	must(t, err)
	want("")
}

func TestOffstageRequiresCommonCleanEvidence(t *testing.T) {
	f, _, mira, v := meanwhileFixture(t)
	ctx, id := f.ctx, f.world.ID
	odo := f.npc(t, "Odo", "")
	_, err := f.st.SaveWindow(ctx, id, "", v.SceneID, 0, 0, []store.NewEvent{
		{Text: "This line was edited.", Witnesses: []string{mira.ID, odo.ID, v.PlayerID}},
	})
	must(t, err)
	must(t, f.st.MarkWindowsDirty(ctx, id, 0))
	for _, e := range []store.NewEvent{
		{Text: "Both were alone.", Witnesses: []string{mira.ID, odo.ID}},
		{Text: "Only Mira knows.", Witnesses: []string{mira.ID}},
		{Text: "Everyone knows.", Witnesses: []string{mira.ID, odo.ID, v.PlayerID}},
	} {
		_, err := f.st.AddEvent(ctx, id, e)
		must(t, err)
	}
	in := offstagePlan(t, f)
	if !in.Rumour || !slices.Equal(in.Shared, []string{"Everyone knows."}) {
		t.Fatal(in)
	}
	must(t, saveTrackerOptions(ctx, f.st, TrackerOptions{}))
	in = offstagePlan(t, f)
	if in.Rumour || !slices.Equal(in.Shared, []string{"Both were alone.", "Everyone knows."}) {
		t.Fatal(in)
	}
	offstageWant(t, f, mira.ID, "write a song")
	if body := joinMessages(meanwhileRequest(offstagePlan(t, f)).Messages); strings.Contains(body, "edited") || !strings.Contains(body, "Only Mira") {
		t.Errorf("wrong private history: %s", body)
	}
}

func TestOffstageEditsOvertakeAnswer(t *testing.T) {
	for _, change := range []string{"player", "goal", "witness", "text", "location", "growth"} {
		t.Run(change, func(t *testing.T) {
			f, ids, mira, v := meanwhileFixture(t)
			ctx, id := f.ctx, f.world.ID
			const fact = "Mira inspected her medicine box."
			ev, err := f.st.AddEvent(ctx, id, store.NewEvent{Text: fact, Witnesses: []string{mira.ID}, Origin: store.OriginManual})
			must(t, err)
			goal := ""
			if change != "player" && change != "location" {
				goal = offstageWant(t, f, mira.ID, "buy more medicine")
			}
			// Inject the edit after planning and immediately before the HTTP
			// request. This uses the real save path without a timing race.
			changed := false
			f.chat.queue.setEmitter(func(name string, data any) {
				state, ok := data.(ChatState)
				if !ok || state.Stage != StageMeanwhile || changed {
					return
				}
				changed = true
				switch change {
				case "player":
					must(t, f.chars.SetPlayer(ctx, id, mira.ID))
				case "goal":
					must(t, f.st.EditArcRow(ctx, goal, "work on the kite", 0, false))
				case "witness":
					must(t, f.st.UpdateEvent(ctx, ev, store.EventEdit{Text: fact, Witnesses: []string{v.PlayerID}}))
				case "text":
					must(t, f.st.UpdateEvent(ctx, ev, store.EventEdit{Text: "Mira lost the box.", Witnesses: []string{mira.ID}}))
				case "location":
					must(t, f.st.SetCharacterLocation(ctx, mira.ID, ids["Tavern"]))
				case "growth":
					must(t, saveGrowthOptions(ctx, f.st, GrowthOptions{}))
				}
			})
			f.model.picks = []string{meanwhileTrip}
			ran, err := f.chat.meanwhile(ctx, id)
			must(t, err)
			if !changed || !ran {
				t.Fatal("edit missed the request")
			}
			events, err := f.st.Events(ctx, id)
			must(t, err)
			who, err := f.st.Character(ctx, mira.ID)
			must(t, err)
			threads, err := f.st.Threads(ctx, id)
			must(t, err)
			mark, _, err := f.st.MeanwhileMark(ctx, id)
			must(t, err)
			if len(events) != 1 || events[0].ID != ev || who.LocationID == ids["Tower"] ||
				len(threads) != 0 || mark != v.SceneID {
				t.Fatalf("stale answer committed: events=%+v where=%s seeds=%d mark=%s", events, who.LocationID, len(threads), mark)
			}
		})
	}
}

func TestOffstageWaitsForNewEvidence(t *testing.T) {
	f, ids, mira, v := meanwhileFixture(t)
	ctx, id := f.ctx, f.world.ID
	const goal = "mend the kite"
	offstageWant(t, f, mira.ID, goal)
	f.model.picks = []string{
		`{"events":[{"text":"Mira stitched the torn silk.","characters":["Mira"],"witnesses":["Mira"]}],"moves":[]}`,
		`{"events":[{"text":"Mira swept the floor.","characters":["Mira"]}],"moves":[]}`,
	}
	for i, place := range []string{"Tavern", "Docks"} {
		ran, err := f.chat.meanwhile(ctx, id)
		must(t, err)
		if !ran || strings.Contains(f.model.lastPrompt(), goal) != (i == 0) {
			t.Fatalf("pass %d selected wrong goal", i)
		}
		_, err = f.chat.Travel(ctx, id, ids[place], nil)
		must(t, err)
	}
	events, err := f.st.Events(ctx, id)
	must(t, err)
	if len(events) != 2 || events[0].Kind != "action" || events[1].Kind != "other" {
		t.Fatalf("sources=%+v", events)
	}
	for _, test := range []struct{ source, who, goal string }{
		{store.OriginSummary, mira.ID, ""},
		{store.OriginChat, v.PlayerID, ""},
		{store.OriginManual, mira.ID, goal},
	} {
		_, err = f.st.AddEvent(ctx, id, store.NewEvent{Origin: test.source, Text: "The festival postponed the contest.", FromIdx: 3, ToIdx: 3, Witnesses: []string{test.who}})
		must(t, err)
		if in := offstagePlan(t, f); in.Goal != test.goal {
			t.Fatalf("after %s by %s, goal=%q", test.source, test.who, in.Goal)
		}
	}
}

func TestOffstageAmbiguousNames(t *testing.T) {
	f, ids, mira, v := meanwhileFixture(t)
	ctx, id := f.ctx, f.world.ID
	offstageWant(t, f, mira.ID, "get to safety")
	// No time to work on a private intention.
	prev, _, err := f.st.MeanwhileMark(ctx, id)
	must(t, err)
	must(t, f.st.SetMeanwhileMark(ctx, id, prev, v.Clock.Minutes))
	if in := offstagePlan(t, f); in.Goal != "" {
		t.Fatal("no time passed")
	}
	_, err = f.st.CreateLocation(ctx, id, "DOCKS", "another place", 0, 0)
	must(t, err)
	f.model.picks = []string{`{"events":[],"moves":[{"name":"Mira","to":"Docks"}]}`}
	_, err = f.chat.meanwhile(ctx, id)
	must(t, err)
	who, err := f.st.Character(ctx, mira.ID)
	must(t, err)
	if who.LocationID != ids["Market"] {
		t.Fatal("ambiguous destination accepted")
	}
	_, err = f.chat.Travel(ctx, id, ids["Tavern"], nil)
	must(t, err)
	f.npc(t, "MIRA", "")
	if in := offstagePlan(t, f); len(in.Characters) != 0 || in.Goal != "" {
		t.Fatalf("duplicate actor resolved: %+v", in)
	}
}
