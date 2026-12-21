package store

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStateEditArchiveCompatibility(t *testing.T) {
	ctx, st := t.Context(), openTest(t)
	w := newWorld(t, st)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	c, err := st.CreateCharacter(ctx, w.ID, CharacterFields{Name: "Mira"}, "")
	check(err)
	sc, err := st.OpenScene(ctx, w.ID)
	check(err)
	_, err = st.AppendMessage(ctx, NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: RoleNarrator, Swipes: []string{"The boat arrives."}})
	check(err)
	state := CharacterState{CharacterID: c.ID, Inventory: []string{"knife"}, EditedFrom: StateEdits{Inventory: 1}}
	check(st.SetEditedState(ctx, state))
	// The snapshot has no metadata and cannot erase a boundary.
	state.EditedFrom = StateEdits{}
	check(st.SetState(ctx, state))
	_, err = st.AddThread(ctx, Thread{WorldID: w.ID, Text: "Check the tide", Origin: ThreadByHand})
	check(err)
	check(st.SetClock(ctx, w.ID, 660, "2026-03-15"))
	check(st.AdvanceClock(ctx, w.ID, 30))
	a, err := st.ExportWorld(ctx, w.ID)
	check(err)
	for _, legacy := range []bool{false, true} {
		want := 1
		if legacy {
			want = 0
			delete(a.Tables["worlds"][0], "clock_set_from")
			for _, table := range []string{"character_state", "threads"} {
				for _, row := range a.Tables[table] {
					delete(row, "edited_from")
				}
			}
		}
		wid, err := st.ImportWorld(ctx, a)
		check(err)
		clockFrom, err := st.ClockSetFrom(ctx, wid)
		check(err)
		world, err := st.World(ctx, wid)
		check(err)
		if clockFrom != want || world.Clock != 690 || world.CalendarStart != "2026-03-15" {
			t.Fatalf("legacy=%t clock from %d, world=%+v", legacy, clockFrom, world)
		}
		states, err := st.States(ctx, wid)
		check(err)
		threads, err := st.Threads(ctx, wid)
		check(err)
		if len(states) != 1 || len(threads) != 1 || threads[0].EditedFrom != want {
			t.Fatalf("legacy=%t states=%+v threads=%+v", legacy, states, threads)
		}
		for _, s := range states {
			if s.EditedFrom != (StateEdits{Inventory: want}) || s.Inventory[0] != "knife" {
				t.Fatalf("legacy=%t state=%+v", legacy, s)
			}
		}
		for _, data := range []any{states, threads} {
			raw, err := json.Marshal(data)
			check(err)
			if strings.Contains(strings.ToLower(string(raw)), "edited") {
				t.Fatalf("internal boundary appeared on wire: %s", raw)
			}
		}
	}
}
