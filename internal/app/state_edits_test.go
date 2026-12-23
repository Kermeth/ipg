package app

import (
	"slices"
	"strings"
	"testing"

	"ipg/internal/store"
)

func TestStateCorrectionSurvivesRegeneration(t *testing.T) {
	f, _ := trackedReply(t)
	ctx, world := f.ctx, f.world.ID
	v, err := f.chat.Trackers(ctx, world)
	must(t, err)
	mira := trackerByName(v, "Mira")
	// The panel submits a whole row. Only the inventory was corrected.
	_, err = f.chat.SaveState(ctx, world, mira.ID, StateInput{Inventory: []string{"brass compass"},
		Mood: mira.State.Mood, Relation: mira.State.Relation, Closeness: mira.State.Closeness})
	must(t, err)
	f.model.replies = []string{"The gate stays shut."}
	_, err = f.chat.Regenerate(ctx, world)
	must(t, err)
	if body := f.model.lastPrompt(); !strings.Contains(body, "brass compass") || strings.Contains(body, "reluctant ally") {
		t.Error("preview lost the hand edit or kept a superseded relationship")
	}
	v, err = f.chat.Trackers(ctx, world)
	must(t, err)
	st := trackerByName(v, "Mira").State
	if !slices.Equal(st.Inventory, []string{"brass compass"}) || st.Mood != "" || st.Relation != "" || st.Closeness != 0 {
		t.Fatalf("committed revision %+v", st)
	}
}

func TestThreadCorrectionAcrossUndo(t *testing.T) {
	f := newChatFixture(t)
	ctx, w := f.ctx, f.world.ID
	unreadLines(t, f, 1)
	const open = `{"minutes":1,"characters":[],"arrived":[],"left":[],"threads":{"opened":[{"text":"Find the ferryman","place":""}]}}`
	const advance = `{"minutes":1,"characters":[],"arrived":[],"left":[],"threads":{"advanced":[{"id":"T1","note":"probably at the inn"}]}}`
	f.model.picks = []string{open, advance, advance}
	v, err := f.chat.UpdateTrackers(ctx, w)
	must(t, err)
	if len(v.Threads) != 1 {
		t.Fatalf("open: %+v", v.Threads)
	}
	id := v.Threads[0].ID
	unreadLines(t, f, 1)
	_, err = f.chat.UpdateTrackers(ctx, w)
	must(t, err)
	_, err = f.chat.SaveThread(ctx, w, id, ThreadInput{Text: "Find the midnight ferry", Note: "Check pier six"})
	must(t, err)
	unreadLines(t, f, 1)
	v, err = f.chat.UpdateTrackers(ctx, w)
	must(t, err)
	if v.Threads[0].Note != "probably at the inn" {
		t.Fatal("later note blocked")
	}
	for range 3 {
		v, err = f.chat.UndoTrackers(ctx, w)
		must(t, err)
		if len(v.Threads) != 1 || v.Threads[0].Text != "Find the midnight ferry" || v.Threads[0].Note != "Check pier six" {
			t.Fatalf("undo lost journal edit: %+v", v.Threads)
		}
	}
	// The first two lines predate the correction, the third follows it.
	const duplicate = `{"minutes":1,"characters":[],"arrived":[],"left":[],"threads":{"opened":[{"text":"Find the midnight ferry","place":""}],"advanced":[{"id":"T1","note":"probably at the inn"}]}}`
	f.model.picks = []string{duplicate, advance}
	v, err = f.chat.UpdateTrackers(ctx, w)
	must(t, err)
	if v.Unread != 1 || len(v.Threads) != 1 || v.Threads[0].Note != "Check pier six" || strings.Contains(f.model.lastPrompt(), "Check pier six") {
		t.Fatalf("replay saw later edit: unread=%d threads=%+v", v.Unread, v.Threads)
	}
	v, err = f.chat.UpdateTrackers(ctx, w)
	must(t, err)
	if v.Unread != 0 || v.Threads[0].Note != "probably at the inn" {
		t.Fatal("fresh note blocked")
	}
	_, err = f.chat.SetThreadStatus(ctx, w, id, store.ThreadResolved)
	must(t, err)
	v, err = f.chat.UndoTrackers(ctx, w)
	must(t, err)
	if v.Threads[0].Status != store.ThreadResolved {
		t.Fatal("undo reopened a thread closed by hand")
	}
}

func TestStateCorrectionIsAtomic(t *testing.T) {
	f := newChatFixture(t)
	ctx, w := f.ctx, f.world.ID
	inn, err := f.st.CreateLocation(ctx, w, "Inn", "", 0, 0)
	must(t, err)
	view, err := f.chat.Travel(ctx, w, inn.ID, nil)
	must(t, err)
	unreadLines(t, f, 2)
	_, err = f.st.DB().Exec(`CREATE TRIGGER fail_edit BEFORE UPDATE OF edited_from ON character_state BEGIN SELECT RAISE(ABORT,'test'); END`)
	must(t, err)
	_, err = f.chat.SaveState(ctx, w, view.PlayerID, StateInput{Spot: "stairs", Inventory: []string{"jade"}})
	if err == nil {
		t.Fatal("edit unexpectedly succeeded")
	}
	states, err := f.st.States(ctx, w)
	must(t, err)
	loc, err := f.st.Location(ctx, inn.ID)
	must(t, err)
	if len(states[view.PlayerID].Inventory) > 0 || len(loc.Spots) > 0 {
		t.Errorf("partial edit left behind: %+v %+v", states, loc.Spots)
	}
}

func TestStateCorrectionWithGapAndClearedFields(t *testing.T) {
	f := newChatFixture(t)
	ctx, w := f.ctx, f.world.ID
	v, err := f.chat.View(ctx, w)
	must(t, err)
	_, err = f.chat.SaveState(ctx, w, v.PlayerID, StateInput{Inventory: []string{"penny"}, Mood: "tired"})
	must(t, err)
	old := unreadLines(t, f, 2)
	_, err = f.chat.SaveState(ctx, w, v.PlayerID, StateInput{})
	must(t, err)
	newer := unreadLines(t, f, 2)
	must(t, f.st.DeleteMessage(ctx, old[1].ID))
	must(t, f.st.DeleteMessage(ctx, newer[0].ID))
	const add = `{"minutes":1,"characters":[{"name":"You","gained":["penny"],"mood":"tired"}],"arrived":[],"left":[]}`
	f.model.picks = []string{add, add}
	x, err := f.chat.UpdateTrackers(ctx, w)
	must(t, err)
	st := trackerByName(x, "You").State
	if x.Unread != 1 || len(st.Inventory) > 0 || st.Mood != "" || len(x.Changes[0].Delta.Characters) > 0 {
		t.Fatal("older content revived a cleared field")
	}
	y, err := f.chat.UpdateTrackers(ctx, w)
	must(t, err)
	st = trackerByName(y, "You").State
	if y.Unread != 0 || len(st.Inventory) != 1 || st.Mood != "tired" {
		t.Fatal("newer action did not apply")
	}
}

func TestStateCorrectionAcrossPasses(t *testing.T) {
	f := newChatFixture(t)
	ctx, world := f.ctx, f.world.ID
	mira := f.npc(t, "Mira", "")
	_, err := f.chat.SetPresent(ctx, world, mira.ID, true)
	must(t, err)
	const add = `{"minutes":1,"characters":[{"name":"Mira","gained":["letter"],"closeness":1}],"arrived":[],"left":[]}`
	const remove = `{"minutes":1,"characters":[{"name":"Mira","lost":["letter"],"closeness":1}],"arrived":[],"left":[]}`
	pass := func(json string) {
		unreadLines(t, f, 1)
		f.model.picks = []string{json}
		_, err := f.chat.UpdateTrackers(ctx, world)
		must(t, err)
	}
	pass(add)
	pass(remove)
	// Intentionally matches the first pass. Comparing values on each
	// undo would silently lose the correction on the second older undo.
	_, err = f.chat.SaveState(ctx, world, mira.ID, StateInput{Inventory: []string{"letter"}, Closeness: 2})
	must(t, err)
	pass(remove)
	v, err := f.chat.Trackers(ctx, world)
	must(t, err)
	if len(trackerByName(v, "Mira").State.Inventory) != 0 {
		t.Fatal("a later story turn could not change a corrected field")
	}
	for i := range 3 {
		v, err := f.chat.UndoTrackers(ctx, world)
		must(t, err)
		st := trackerByName(v, "Mira").State
		if !slices.Equal(st.Inventory, []string{"letter"}) || st.Closeness != 2-i {
			t.Errorf("undo %d: %+v", i, st)
		}
	}
}

func TestStateCorrectionBeforeCatchUp(t *testing.T) {
	f := newChatFixture(t)
	ctx, world := f.ctx, f.world.ID
	v, err := f.chat.View(ctx, world)
	must(t, err)
	unreadLines(t, f, 2)
	_, err = f.chat.SaveState(ctx, world, v.PlayerID, StateInput{Inventory: []string{"mirror"}, Mood: "alert"})
	must(t, err)
	unreadLines(t, f, 2)
	f.model.picks = []string{
		`{"minutes":1,"characters":[{"name":"You","gained":["stale coin"],"mood":"tired","outfit":"blue cap"}],"arrived":[],"left":[]}`,
		`{"minutes":1,"characters":[{"name":"You","gained":["fresh coin"],"mood":"elated"}],"arrived":[],"left":[]}`,
	}
	first, err := f.chat.UpdateTrackers(ctx, world)
	must(t, err)
	st := trackerByName(first, "You").State
	if first.Unread != 2 || !slices.Equal(st.Inventory, []string{"mirror"}) || st.Mood != "alert" || st.Outfit != "blue cap" {
		t.Fatalf("older lines crossed an edit or changed its fields: unread=%d state=%+v", first.Unread, st)
	}
	if strings.Contains(f.model.lastPrompt(), "mirror") || strings.Contains(f.model.lastPrompt(), "alert") || len(first.Changes[0].Delta.Characters[0].Gained) != 0 {
		t.Error("earlier tracker saw the future or reported a rejected change")
	}
	second, err := f.chat.UpdateTrackers(ctx, world)
	must(t, err)
	st = trackerByName(second, "You").State
	if second.Unread != 0 || !slices.Equal(st.Inventory, []string{"mirror", "fresh coin"}) || st.Mood != "elated" {
		t.Errorf("later lines: %+v", st)
	}
}

func TestStateCorrectionKeepsSpotAndClothes(t *testing.T) {
	f := newChatFixture(t)
	ctx, world := f.ctx, f.world.ID
	must(t, saveTrackerOptions(ctx, f.st, TrackerOptions{Positions: true, Wardrobe: true}))
	inn, err := f.st.CreateLocation(ctx, world, "Inn", "", 0, 0)
	must(t, err)
	view, err := f.chat.Travel(ctx, world, inn.ID, nil)
	must(t, err)
	unreadLines(t, f, 1)
	f.model.picks = []string{`{"minutes":0,"characters":[{"name":"You","position":"sitting","spot":"bar","outfit":"blue cap"}],"arrived":[],"left":[]}`}
	pass, err := f.chat.UpdateTrackers(ctx, world)
	must(t, err)
	if len(pass.Spots) != 1 {
		t.Fatal(pass.Spots)
	}
	_, err = f.chat.SaveState(ctx, world, view.PlayerID, StateInput{Position: "standing", Spot: "hearth", Garments: []store.Garment{{Item: "green cloak", State: "worn"}}})
	must(t, err)
	undo, err := f.chat.UndoTrackers(ctx, world)
	must(t, err)
	st := trackerByName(undo, "You").State
	if st.Position != "standing" || st.Spot != "hearth" || !slices.Equal(undo.Spots, []string{"hearth"}) || st.Outfit != "green cloak" {
		t.Fatalf("undo lost correction: %+v spots=%v", st, undo.Spots)
	}
}
