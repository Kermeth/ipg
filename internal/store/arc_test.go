package store

import (
	"context"
	"database/sql"
	"path/filepath"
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

func TestArcDecisionUpgrade(t *testing.T) {
	// Build a temporary campaign with the schema from before decision_basis.
	path := filepath.Join(t.TempDir(), "upgrade.db")
	db := must(sql.Open("sqlite", path))
	defer db.Close()
	db.SetMaxOpenConns(1)
	must(db.Exec(`PRAGMA foreign_keys = ON;
		CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`))
	old := &Store{pool: db, db: db}
	for _, m := range must(loadMigrations()) {
		if m.version < 33 {
			if err := old.apply(m); err != nil {
				t.Fatal(err)
			}
		}
	}
	must(db.Exec(`INSERT INTO worlds (id, name, seed, created_at, updated_at) VALUES ('w', 'Port', 1, 0, 0);
		INSERT INTO characters (id, world_id, name, is_player, created_at, updated_at)
		 VALUES ('a', 'w', 'Aria', 1, 0, 0), ('m', 'w', 'Mira', 0, 0, 0);
		INSERT INTO character_arc (id, world_id, character_id, about_id, kind, text, pinned, created_at)
		 VALUES ('old', 'w', 'm', 'a', 'change', 'Requires collateral.', 1, 0)`))
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	st := must(Open(path))
	defer st.Close()
	rows := must(st.ArcRows(t.Context(), "w"))
	if len(rows) != 1 || rows[0].Text != "Requires collateral." || !rows[0].Pinned ||
		rows[0].AboutID != "a" || rows[0].DecisionBasis != "" {
		t.Fatalf("migration changed an existing view: %+v", rows)
	}
}

func TestArcDecisionSurvivesImportAndPinning(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	w := newWorld(t, st)
	aria := must(st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Aria"}, ""))
	mira := must(st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Mira"}, ""))
	if err := st.SetPlayer(ctx, w.ID, aria.ID); err != nil {
		t.Fatal(err)
	}
	sc := must(st.OpenScene(ctx, w.ID))
	const refusal = "Refuses to leave Aria in charge."
	must(st.SaveArcPass(ctx, w.ID, ArcPassWrite{SceneID: sc.ID, Rows: []NewArcRow{
		{CharacterID: mira.ID, Kind: ArcChange, AboutID: aria.ID, DecisionBasis: "breach", Text: refusal},
	}}))
	exported := must(st.ExportWorld(ctx, w.ID))
	a := must(ParseArchive(must(MarshalArchive(exported))))
	copyID := must(st.ImportWorld(ctx, a))
	rows := must(st.ArcRows(ctx, copyID))
	if len(rows) != 1 || rows[0].DecisionBasis != "breach" || rows[0].AboutID != must(st.Player(ctx, copyID)).ID {
		t.Fatalf("lost the decision or its subject: %+v", rows)
	}
	id := rows[0].ID
	if err := st.EditArcRow(ctx, id, refusal, 0, true); err != nil {
		t.Fatal(err)
	}
	if got := must(st.ArcRows(ctx, copyID))[0]; got.DecisionBasis != "breach" || !got.Pinned {
		t.Fatalf("pinning erased the basis: %+v", got)
	}
	if err := st.EditArcRow(ctx, id, "Lets Aria run the shop alone.", 0, true); err != nil {
		t.Fatal(err)
	}
	if got := must(st.ArcRows(ctx, copyID))[0]; got.DecisionBasis != "" || got.AboutID != rows[0].AboutID {
		t.Fatalf("manual correction retained conflicting guidance or lost its subject: %+v", got)
	}
	// Older archives have the view but no basis column.
	delete(a.Tables["character_arc"][0], "decision_basis")
	old := must(st.ImportWorld(ctx, a))
	if got := must(st.ArcRows(ctx, old))[0]; got.DecisionBasis != "" || got.Text != refusal {
		t.Fatalf("old archive: %+v", got)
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

// Goal A gives way to B, and B ends later: dropping B's pass must not bring A back.
func TestArcCorrectingAnIntermediateGoal(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	w := newWorld(t, st)
	mira := must(st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Mira"}, ""))
	first := must(st.OpenScene(ctx, w.ID))
	second := must(st.StartScene(ctx, w.ID, ""))
	a := must(st.AddArcRow(ctx, w.ID, NewArcRow{CharacterID: mira.ID, Kind: ArcWant, Text: "goal A"}))
	must(st.SaveArcPass(ctx, w.ID, ArcPassWrite{SceneID: first.ID, Replaces: []string{a},
		Rows: []NewArcRow{{CharacterID: mira.ID, Kind: ArcWant, Text: "goal B"}}}))
	var b string
	for _, r := range must(st.ArcRows(ctx, w.ID)) {
		if r.Text == "goal B" {
			b = r.ID
		}
	}
	must(st.SaveArcPass(ctx, w.ID, ArcPassWrite{SceneID: second.ID, Replaces: []string{b},
		Rows: []NewArcRow{{CharacterID: mira.ID, Kind: ArcLost, Text: "goal B"}}}))
	if err := st.DeleteArcPass(ctx, w.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if got := must(st.LiveWants(ctx, w.ID)); len(got) != 0 {
		t.Errorf("an old goal came back: %v", got)
	}
	if err := st.DeleteArcPass(ctx, w.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	if got := must(st.LiveWants(ctx, w.ID)); got[mira.ID] != "goal A" {
		t.Errorf("with both gone = %v", got)
	}
}
