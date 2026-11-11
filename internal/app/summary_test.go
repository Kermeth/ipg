package app

import (
	"slices"
	"strings"
	"testing"

	"ipg/internal/store"
)

// summaryWorld is one ended scene of six messages, remembered as five events, then an open
// scene of two. Mira saw everything the player saw; Odo missed a whisper; Lark came in late;
// one quiet exchange was Mira's and Odo's alone.
func summaryWorld(t *testing.T, f *chatFixture) (player, mira, odo, lark string, ended store.Scene) {
	t.Helper()
	sc, err := f.chat.load(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	player = sc.player.ID
	mira, odo, lark = f.npc(t, "Mira", "").ID, f.npc(t, "Odo", "").ID, f.npc(t, "Lark", "").ID
	f.npc(t, "Torvin", "")
	ended, _ = f.st.OpenScene(f.ctx, f.world.ID)
	say := func(sceneID, text string) {
		if _, err := f.st.AppendMessage(f.ctx, store.NewMessage{WorldID: f.world.ID, SceneID: sceneID, Role: store.RoleNarrator, Swipes: []string{text}}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 6 {
		say(ended.ID, "Line "+string(rune('A'+i)))
	}
	ev := func(text string, w ...string) store.NewEvent {
		return store.NewEvent{SceneID: ended.ID, FromIdx: 0, ToIdx: 5, Clock: 600, Kind: "other", Importance: 5, Text: text, Witnesses: w}
	}
	if _, err := f.st.SaveWindow(f.ctx, f.world.ID, "", ended.ID, 0, 5, []store.NewEvent{
		ev("You asked Odo about the ledger.", player, mira, odo),
		ev("Odo admitted the ledger was forged.", player, mira, odo),
		ev("Mira whispered that the harbourmaster forged it.", player, mira),
		ev("Lark burst in with the guard behind her.", player, mira, odo, lark),
		ev("Odo told Mira he would burn the ledger.", mira, odo),
	}); err != nil {
		t.Fatal(err)
	}
	next, err := f.st.StartScene(f.ctx, f.world.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	say(next.ID, "Line G")
	say(next.ID, "Line H")
	mo := loadMemoryOptions(f.ctx, f.st)
	mo.KeepRecent = 4
	saveMemoryOptions(f.ctx, f.st, mo)
	return player, mira, odo, lark, ended
}

const summaryAnswer = `{"summary": "You learned from Odo that the ledger was forged. Torvin nodded from the stairs. Mira named the harbourmaster before Lark brought the guard in.", "keywords": ["ledger", "forgery"]}`

func summaryOf(t *testing.T, f *chatFixture, sceneID string) *store.Event {
	t.Helper()
	evs, err := f.st.Events(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		if e.SceneID == sceneID && store.IsSummary(e.Origin) {
			return &e
		}
	}
	return nil
}

func TestSceneSummaryIsWitnessScopedAndStandsForItsScene(t *testing.T) {
	f := newChatFixture(t)
	player, mira, odo, lark, ended := summaryWorld(t, f)

	f.model.picks = []string{summaryAnswer}
	did, err := f.chat.summariseNext(f.ctx, f.world.ID, false, nil)
	if err != nil || !did {
		t.Fatalf("summarise: %v %v", did, err)
	}
	sum := summaryOf(t, f, ended.ID)
	if sum == nil {
		t.Fatal("no summary written")
	}
	// Only who saw the whole scene as the player did: not Odo (missed the whisper), not Lark
	// (came late). The stranger's sentence is gone; the quiet exchange was never an input.
	slices.Sort(sum.Witnesses)
	want := []string{player, mira}
	slices.Sort(want)
	if !slices.Equal(sum.Witnesses, want) {
		t.Errorf("witnesses = %v, want player and Mira", sum.Witnesses)
	}
	if strings.Contains(sum.Text, "Torvin") || !strings.Contains(sum.Text, "harbourmaster") || !sum.Persist {
		t.Errorf("summary = %+v", sum)
	}
	prompt, _ := f.model.lastRequest()["messages"].([]any)
	if req := strings.ToLower(strings.Join(func() []string {
		var out []string
		for _, m := range prompt {
			out = append(out, m.(map[string]any)["content"].(string))
		}
		return out
	}(), "\n")); strings.Contains(req, "burn the ledger") || !strings.Contains(req, "harbourmaster forged") {
		t.Errorf("inputs: %s", req)
	}
	if did, _ := f.chat.summariseNext(f.ctx, f.world.ID, false, nil); did {
		t.Error("summarised the same scene twice")
	}

	// Mira's recent block leads with the chapter and drops the scene's events it stands for;
	// Odo, who has no summary, still gets the events.
	ms := NewMemoryService(f.chat)
	d, err := ms.Debug(f.ctx, f.world.ID, mira, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Recent, "What Mira saw in earlier scenes") || !strings.Contains(d.Recent, "harbourmaster") ||
		strings.Contains(d.Recent, "Odo admitted") {
		t.Errorf("mira's recent = %q", d.Recent)
	}
	d, _ = ms.Debug(f.ctx, f.world.ID, odo, "")
	if strings.Contains(d.Recent, "earlier scenes") || !strings.Contains(d.Recent, "Odo admitted") {
		t.Errorf("odo's recent = %q", d.Recent)
	}
	d, _ = ms.Debug(f.ctx, f.world.ID, lark, "")
	if strings.Contains(d.Recent, "harbourmaster") {
		t.Errorf("lark learned what she never saw: %q", d.Recent)
	}

	// With chapters off, the events come back.
	mo := loadMemoryOptions(f.ctx, f.st)
	mo.ChapterBudget = 0
	saveMemoryOptions(f.ctx, f.st, mo)
	if d, _ = ms.Debug(f.ctx, f.world.ID, mira, ""); strings.Contains(d.Recent, "earlier scenes") || !strings.Contains(d.Recent, "Odo admitted") {
		t.Errorf("chapters off: %q", d.Recent)
	}
}

func TestSceneSummaryGoesStaleUnlessEditedByHand(t *testing.T) {
	f := newChatFixture(t)
	_, _, _, _, ended := summaryWorld(t, f)
	ms := NewMemoryService(f.chat)
	write := func() *store.Event {
		t.Helper()
		f.model.picks = []string{summaryAnswer}
		if _, err := f.chat.summariseNext(f.ctx, f.world.ID, false, nil); err != nil {
			t.Fatal(err)
		}
		return summaryOf(t, f, ended.ID)
	}
	if write() == nil {
		t.Fatal("no summary")
	}
	// An edited message dirties its window: the summary goes, and none is written while the
	// window waits for re-extraction.
	if err := f.st.MarkWindowsDirty(f.ctx, f.world.ID, 2); err != nil {
		t.Fatal(err)
	}
	if summaryOf(t, f, ended.ID) != nil {
		t.Error("stale summary kept")
	}
	if did, _ := f.chat.summariseNext(f.ctx, f.world.ID, false, nil); did {
		t.Error("summarised a scene with a dirty window")
	}
	windows, _ := f.st.Windows(f.ctx, f.world.ID)
	evs, _ := f.st.Events(f.ctx, f.world.ID)
	var keep []store.NewEvent
	for _, e := range evs {
		if e.Origin == store.OriginChat {
			keep = append(keep, store.NewEvent{SceneID: e.SceneID, FromIdx: e.FromIdx, ToIdx: e.ToIdx, Clock: e.Clock, Kind: e.Kind, Importance: e.Importance, Text: e.Text, Witnesses: e.Witnesses})
		}
	}
	if _, err := f.st.SaveWindow(f.ctx, f.world.ID, windows[0].ID, ended.ID, 0, 5, keep); err != nil {
		t.Fatal(err)
	}
	sum := write()
	if sum == nil {
		t.Fatal("not written again after re-extraction")
	}

	// A hand edit makes it the user's: it survives its scene changing.
	if _, err := ms.UpdateEvent(f.ctx, f.world.ID, sum.ID, EventInput{Text: "My own summary.", Kind: "other", Importance: 7, Witnesses: sum.Witnesses}); err != nil {
		t.Fatal(err)
	}
	f.st.MarkWindowsDirty(f.ctx, f.world.ID, 2)
	if s := summaryOf(t, f, ended.ID); s == nil || s.Origin != store.OriginSummaryEdited || s.Text != "My own summary." {
		t.Errorf("edited summary = %+v", s)
	}
	// Deleting it keeps the background from writing another.
	s := summaryOf(t, f, ended.ID)
	if _, err := ms.DeleteEvent(f.ctx, f.world.ID, s.ID); err != nil {
		t.Fatal(err)
	}
	if !f.chat.skippedScenes(f.ctx, f.world.ID)[ended.ID] {
		t.Error("deleted summary's scene not skipped")
	}
}

func TestUnusableSummaryIsNotRetriedUntilAskedOnce(t *testing.T) {
	f := newChatFixture(t)
	_, _, _, _, ended := summaryWorld(t, f)
	ms := NewMemoryService(f.chat)
	f.model.picks = []string{`{"summary": "", "keywords": []}`}
	if did, err := f.chat.summariseNext(f.ctx, f.world.ID, false, nil); err != nil || !did {
		t.Fatal(did, err)
	}
	if did, _ := f.chat.summariseNext(f.ctx, f.world.ID, false, nil); did {
		t.Error("retried an unusable scene in the background")
	}
	// "Summarise scenes now" retries it, once, even when the answer is unusable again.
	f.model.picks = []string{`{"summary": "", "keywords": []}`, summaryAnswer}
	if _, err := ms.SummariseNow(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	if summaryOf(t, f, ended.ID) != nil || len(f.model.picks) != 1 {
		t.Errorf("summarise now: %d answers left", len(f.model.picks))
	}
	if _, err := ms.SummariseNow(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	if summaryOf(t, f, ended.ID) == nil {
		t.Error("not written on the second try")
	}
}
