package app

import (
	"slices"
	"strings"
	"testing"

	"ipg/internal/memory"
	"ipg/internal/store"
)

func TestRevisionsArePersonalAndReversible(t *testing.T) {
	f := newChatFixture(t)
	ctx, id := f.ctx, f.world.ID
	v, err := f.chat.View(ctx, id)
	must(t, err)
	mira := f.npc(t, "Mira", "")
	both := []string{v.PlayerID, mira.ID}
	const old = "Luis's outstanding debt to the tailor was eleven florins."
	const paid = "Luis paid the tailor in full."
	window := func(idx int, text string, witnesses []string) {
		t.Helper()
		_, err := f.st.SaveWindow(ctx, id, "", v.SceneID, idx, idx, []store.NewEvent{{
			SceneID: v.SceneID, FromIdx: idx, ToIdx: idx, Text: text, Importance: 5, Witnesses: witnesses,
		}})
		must(t, err)
	}
	window(0, old, both)
	window(1, paid, []string{v.PlayerID})
	o := benchOptions()
	o.RecentBudget = 0 // Force keyword search using only the old wording.
	must(t, saveMemoryOptions(ctx, f.st, o))
	ms := NewMemoryService(f.chat)
	recall := func(who, query string) string {
		t.Helper()
		d, err := ms.Debug(ctx, id, who, query)
		must(t, err)
		return d.Recall
	}
	if got := recall(v.PlayerID, "florins"); strings.Contains(got, old) || !strings.Contains(got, paid) {
		t.Errorf("the matching old amount should lead to the settlement: %s", got)
	}
	if got := recall(mira.ID, "tailor"); !strings.Contains(got, old) || strings.Contains(got, paid) {
		t.Errorf("Mira never saw the payment: %s", got)
	}
	for _, q := range []string{"What was the original debt?", "¿Cuántos florins debía antes?"} {
		if got := recall(v.PlayerID, q); !strings.Contains(got, old) {
			t.Errorf("past account missing for %q: %s", q, got)
		}
	}
	events, err := f.st.Events(ctx, id)
	must(t, err)
	if len(events) != 2 || events[0].Text != old || events[1].Text != paid {
		t.Fatalf("stored history changed: %+v", events)
	}
	must(t, f.st.UpdateEvent(ctx, events[0].ID, store.EventEdit{Text: old, Importance: 6, Witnesses: both}))
	if got := recall(v.PlayerID, "florins"); !strings.Contains(got, old) {
		t.Errorf("hand edit lost: %s", got)
	}
}

func TestRevisionsLeaveIndependentAccountsAlone(t *testing.T) {
	old := store.Event{ID: "old", Origin: store.OriginChat, Text: "Raj's debt to the smith was five crowns."}
	paid := store.Event{ID: "new", FromIdx: 8, ToIdx: 15, Origin: store.OriginChat, Text: "Raj paid the smith in full."}
	for _, change := range []func(*store.Event, *store.Event){
		func(a, b *store.Event) { a.Pinned = true },
		func(a, b *store.Event) { a.Origin = store.OriginManual },
		func(a, b *store.Event) { a.ToIdx = b.FromIdx },
		func(a, b *store.Event) { b.Text = "Raja paid the smith in full." },
		func(a, b *store.Event) { b.Text = "Raj paid the tailor in full." },
		func(a, b *store.Event) { a.Text = b.Text },
	} {
		a, b := old, paid
		change(&a, &b)
		if got := revisions([]store.Event{a, b}, "balance"); len(got) != 0 {
			t.Errorf("incorrectly combined %+v and %+v", a, b)
		}
	}
	if got := redirectHits([]string{"old", "new", "other"}, revisions([]store.Event{old, paid}, "balance")); !slices.Equal(got, []string{"new", "other"}) {
		t.Errorf("expected the payment only once: %v", got)
	}
}

func TestRevisedMeetingPreservesWarning(t *testing.T) {
	fx, fz := loadRecallFixture(t, "caravan")
	ctx := t.Context()
	chat, _ := benchChat(t, ctx, "")
	rw := newRecallWorld(t, ctx, chat, fx)
	checked := false
	rw.play(rw.frozenCatchUp(fz), func(id string) {
		if id != "c5" {
			return
		}
		checked = true
		sc, err := chat.load(ctx, rw.world.ID)
		must(t, err)
		scope, err := chat.scopeFor(ctx, sc, speaker{}, genReply)
		must(t, err)
		query := queryText(sc.msgs)
		for _, variant := range baseVariants() {
			blocks := func(q string) string {
				r := chat.memoryFor(ctx, sc, scope, sc.msgs, q, noEmbed(q), variant.o).res
				return r.recent + "\n" + r.recall
			}
			current := blocks(query)
			if !strings.Contains(current, "watching the Ashford bridge") || !strings.Contains(current, "Hobb's Mill") ||
				strings.Contains(current, "bridge at moonrise") {
				t.Errorf("%s lost a warning or confused the meeting: %s", variant.name, current)
			}
			if !strings.Contains(blocks("Where was the original meeting at moonrise?"), "bridge at moonrise") {
				t.Errorf("%s lost the original plan", variant.name)
			}
		}
	})
	if !checked {
		t.Fatal("meeting case missing")
	}
}

func TestIncludeContextRespectsScopeAndLimit(t *testing.T) {
	related := store.Event{ID: "cause", WindowID: "w", Kind: "revelation", Characters: []string{"Ray", "Ana"}, Persist: true}
	match := store.Event{ID: "effect", WindowID: "w", Kind: "revelation", Characters: []string{"Ana"}, Persist: true}
	ranked := []memory.Scored{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}, {ID: "effect", SparseRank: 1}}
	allowed := map[string]memory.Candidate{"effect": {}}
	selected := func() []string {
		top := includeContext(slices.Clone(ranked), []store.Event{related, match}, allowed, "Ray", 4)
		return []string{top[0].ID, top[1].ID, top[2].ID, top[3].ID}
	}
	if got := selected(); !slices.Equal(got, []string{"a", "b", "c", "effect"}) {
		t.Errorf("a hidden or already used event should not follow the match: %v", got)
	}
	allowed["cause"] = memory.Candidate{}
	if got := selected(); !slices.Equal(got, []string{"a", "b", "effect", "cause"}) {
		t.Errorf("both the match and its cause should fit inside top K: %v", got)
	}
	related.Characters = []string{"Ray"}
	if got := selected(); slices.Contains(got, "cause") {
		t.Errorf("the player alone is not enough to link events: %v", got)
	}
}
