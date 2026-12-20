package store

import (
	"context"
	"testing"
)

func TestArcPassesReplaceAndUndo(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	w := newWorld(t, st)
	aria := must(st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Aria"}, ""))
	odo := must(st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Odo"}, ""))
	sc1 := must(st.OpenScene(ctx, w.ID))
	st.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc1.ID, Role: RolePlayer, Swipes: []string{"x"}})
	win := must(st.SaveWindow(ctx, w.ID, "", sc1.ID, 0, 0, []NewEvent{
		{Text: "Aria was saved from the fire.", Importance: 8, Witnesses: []string{aria.ID, odo.ID}},
	}))
	evs := must(st.Events(ctx, w.ID))
	cause := evs[0].ID

	p1 := must(st.SaveArcPass(ctx, w.ID, ArcPassWrite{
		SceneID: sc1.ID,
		Rolls:   []ArcRoll{{CharacterID: aria.ID, Action: "climb", Band: "hit"}},
		Rows: []NewArcRow{
			{CharacterID: aria.ID, Kind: ArcChange, Text: "Distrusts everyone.", Causes: []string{cause}},
			{CharacterID: aria.ID, Kind: ArcOpinion, AboutID: odo.ID, Closeness: 2, Text: "Owes him.", Causes: []string{cause, "evt_gone"}},
		},
		Reflections: []NewEvent{{SceneID: sc1.ID, Text: "I was not alone.", Importance: 8, Witnesses: []string{aria.ID}}},
	}))
	rows := must(st.ArcRows(ctx, w.ID))
	if len(rows) != 2 || rows[0].PassID != p1 || len(rows[1].Causes) != 1 || rows[1].AboutID != odo.ID || !rows[0].Live() {
		t.Fatalf("rows = %+v", rows)
	}

	// A second scene's pass replaces the first line; deleting it brings the line back.
	sc2 := must(st.StartScene(ctx, w.ID, ""))
	must(st.SaveArcPass(ctx, w.ID, ArcPassWrite{
		SceneID:  sc2.ID,
		Rows:     []NewArcRow{{CharacterID: aria.ID, Kind: ArcChange, Text: "Trusts Odo.", Causes: []string{cause}}},
		Replaces: []string{rows[0].ID},
	}))
	rows = must(st.ArcRows(ctx, w.ID))
	if rows[0].Live() || !rows[2].Live() {
		t.Fatalf("after replace = %+v", rows)
	}
	if err := st.DeleteArcPass(ctx, w.ID, sc2.ID); err != nil {
		t.Fatal(err)
	}
	if rows = must(st.ArcRows(ctx, w.ID)); len(rows) != 2 || !rows[0].Live() {
		t.Fatalf("after undo = %+v", rows)
	}

	// Hand edits survive their pass; re-extraction deletes the pass and its reflection.
	if err := st.EditArcRow(ctx, rows[1].ID, "Owes him a life.", 3, true); err != nil {
		t.Fatal(err)
	}
	if got := must(st.ArcRolls(ctx, w.ID)); len(got) != 1 {
		t.Errorf("rolls = %+v", got)
	}
	if _, err := st.SaveWindow(ctx, w.ID, win, sc1.ID, 0, 0, nil); err != nil {
		t.Fatal(err)
	}
	rows = must(st.ArcRows(ctx, w.ID))
	if len(rows) != 1 || rows[0].Text != "Owes him a life." || rows[0].PassID != "" {
		t.Fatalf("after re-extraction = %+v", rows)
	}
	for _, e := range must(st.Events(ctx, w.ID)) {
		if e.Origin == OriginReflection {
			t.Errorf("reflection outlived its pass: %+v", e)
		}
	}
	if done := must(st.ArcPassScenes(ctx, w.ID)); len(done) != 0 {
		t.Errorf("passes = %v", done)
	}
	if got := must(st.ArcRolls(ctx, w.ID)); len(got) != 0 {
		t.Errorf("rolls after = %+v", got)
	}
}

func TestArcCorrectingAnIntermediateView(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	w := newWorld(t, st)
	aria := must(st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Aria"}, ""))
	mira := must(st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Mira"}, ""))
	var replaces []string
	var scenes []string
	for _, text := range []string{"Refuses any loan.", "Requires collateral.", "Lends freely again."} {
		sc := must(st.StartScene(ctx, w.ID, ""))
		scenes = append(scenes, sc.ID)
		must(st.SaveArcPass(ctx, w.ID, ArcPassWrite{
			SceneID: sc.ID, Replaces: replaces,
			Rows: []NewArcRow{{CharacterID: mira.ID, Kind: ArcChange, AboutID: aria.ID, Text: text}},
		}))
		rows := must(st.ArcRows(ctx, w.ID))
		replaces = []string{rows[len(rows)-1].ID}
	}
	if err := st.DeleteArcPass(ctx, w.ID, scenes[1]); err != nil {
		t.Fatal(err)
	}
	rows := must(st.ArcRows(ctx, w.ID))
	if len(rows) != 2 || rows[0].Live() || !rows[1].Live() {
		t.Fatalf("correcting an intermediate scene revived a superseded view: %+v", rows)
	}
	if err := st.DeleteArcPass(ctx, w.ID, scenes[2]); err != nil {
		t.Fatal(err)
	}
	if rows := must(st.ArcRows(ctx, w.ID)); len(rows) != 1 || !rows[0].Live() {
		t.Fatalf("expected the earliest surviving view after undo: %+v", rows)
	}
}

func TestArcOffersAndReset(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	w := newWorld(t, st)
	you := must(st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "You"}, ""))
	sc := must(st.OpenScene(ctx, w.ID))
	must(st.SaveArcPass(ctx, w.ID, ArcPassWrite{
		SceneID: sc.ID,
		Rows: []NewArcRow{
			{CharacterID: you.ID, Kind: ArcScar, Text: "old scar", Pinned: true},
			{CharacterID: you.ID, Kind: ArcScar, Text: "shaken by fire", Status: ArcOffered, Note: "the burning stair: failure"},
		},
	}))
	rows := must(st.ArcRows(ctx, w.ID))
	if rows[1].Live() || rows[1].Status != ArcOffered {
		t.Fatalf("offer = %+v", rows[1])
	}
	if err := st.SetArcStatus(ctx, rows[1].ID, ArcLive, []string{rows[0].ID}); err != nil {
		t.Fatal(err)
	}
	rows = must(st.ArcRows(ctx, w.ID))
	if !rows[1].Live() || rows[0].Live() {
		t.Fatalf("accepted = %+v", rows)
	}
	if err := st.ResetArc(ctx, you.ID, true); err != nil {
		t.Fatal(err)
	}
	if rows = must(st.ArcRows(ctx, w.ID)); len(rows) != 1 || rows[0].Text != "old scar" {
		t.Fatalf("reset keeping pinned = %+v", rows)
	}
}
