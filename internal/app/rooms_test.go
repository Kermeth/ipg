package app

import (
	"slices"
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

// dungeon is a village an hour from a dungeon of rooms in a row, the first by the entrance.
func dungeon(t *testing.T, f *chatFixture, rooms int) map[string]string {
	t.Helper()
	ids := map[string]string{}
	add := func(name, in string) {
		l, err := f.st.CreateLocationIn(f.ctx, f.world.ID, ids[in], name, "", 0, 0, "", "")
		must(t, err)
		ids[name] = l.ID
	}
	way := func(a, b string, m int) { must(t, f.st.Connect(f.ctx, f.world.ID, ids[a], ids[b], m)) }
	add("Village", "")
	add("Dungeon", "")
	way("Village", "Dungeon", 60)
	last := "Dungeon"
	for i := range rooms {
		name := "Room " + string(rune('1'+i))
		add(name, "Dungeon")
		way(last, name, 1)
		last = name
	}
	return ids
}

func TestRoomToRoomIsAScene(t *testing.T) {
	f := newChatFixture(t)
	ids := dungeon(t, f, 3)
	mira, bran := f.npc(t, "Mira", ""), f.npc(t, "Bran", "")
	id := f.world.ID
	_, err := f.chat.Travel(f.ctx, id, ids["Room 1"], nil)
	must(t, err)
	for _, c := range []store.Character{mira, bran} {
		_, err = f.chat.SetPresent(f.ctx, id, c.ID, true)
		must(t, err)
	}
	before, err := f.st.OpenScene(f.ctx, id)
	must(t, err)

	f.events = nil
	v, err := f.chat.SendAndTravel(f.ctx, id, "I walk on into Room 2.", ids["Room 2"], []string{mira.ID})
	must(t, err)
	if v.SceneID == before.ID || v.Location.Name != "Room 2" {
		t.Fatalf("still at %+v", v.Location)
	}
	msgs, err := f.st.WorldMessages(f.ctx, id)
	must(t, err)
	line, journey := msgs[len(msgs)-2], msgs[len(msgs)-1]
	if line.Content != "I walk on into Room 2." || line.SceneID != before.ID || line.Role != store.RolePlayer {
		t.Errorf("the line = %+v", line)
	}
	if !strings.HasPrefix(journey.Content, "You went to Room 2 with Mira") || journey.SceneID != v.SceneID {
		t.Errorf("the journey = %+v", journey)
	}
	// Bran heard the line and stayed behind.
	seen, err := f.st.LineWitnesses(f.ctx, line)
	must(t, err)
	if !seen[bran.ID] || !seen[mira.ID] {
		t.Errorf("who heard it: %v", seen)
	}
	if c, _ := f.st.Character(f.ctx, bran.ID); c.LocationID != ids["Room 1"] {
		t.Error("Bran did not stay in Room 1")
	}
	started := 0
	for _, e := range f.events {
		if s, ok := e.(SceneStarted); ok {
			started++
			if s.Kind != SceneKindRoom {
				t.Error("a step between rooms is a title card")
			}
		}
	}
	if started != 1 {
		t.Errorf("%d scenes announced", started)
	}
	near := map[string]bool{}
	for _, d := range v.Destinations {
		near[d.Name] = d.Near
	}
	if !near["Room 1"] || !near["Room 3"] || !near["Dungeon"] || near["Village"] {
		t.Errorf("near = %v", near)
	}

	// Refused, it leaves nothing behind.
	n := len(msgs)
	if _, err := f.chat.SendAndTravel(f.ctx, id, "I stay.", ids["Room 2"], nil); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("travel to here: %v", err)
	}
	if _, err := f.chat.SendAndTravel(f.ctx, id, "I go.", "loc_gone", nil); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("travel to nowhere: %v", err)
	}
	if msgs, err = f.st.WorldMessages(f.ctx, id); err != nil || len(msgs) != n {
		t.Errorf("a refused move left %d messages for %d (%v)", len(msgs), n, err)
	}
	v, err = f.chat.Travel(f.ctx, id, ids["Village"], nil)
	must(t, err)
	if last := v.Messages[len(v.Messages)-1].Content; !strings.HasPrefix(last, "You travelled to Village") {
		t.Errorf("leaving the dungeon: %q", last)
	}
}

func TestMeanwhileWaitsWhileOnlyRoomsPass(t *testing.T) {
	f := newChatFixture(t)
	ids := dungeon(t, f, 5)
	id := f.world.ID
	odo := f.npc(t, "Odo", "")
	_, err := NewMapService(f.st, f.chat.queue).PlaceCharacter(f.ctx, id, odo.ID, ids["Village"])
	must(t, err)
	_, err = f.chat.Travel(f.ctx, id, ids["Room 1"], nil)
	must(t, err)
	_, err = f.chat.meanwhile(f.ctx, id) // the first run only marks
	must(t, err)
	called := func() bool {
		t.Helper()
		f.model.picks = []string{`{"events":[],"moves":[]}`}
		did, err := f.chat.meanwhile(f.ctx, id)
		must(t, err)
		return did
	}
	for _, r := range []string{"Room 2", "Room 3", "Room 4", "Room 5"} {
		_, err = f.chat.Travel(f.ctx, id, ids[r], nil)
		must(t, err)
		if called() {
			t.Fatalf("%s cost a generation", r)
		}
	}
	// The time adds up: half an hour in, the same room gets the update, once.
	must(t, f.st.AdvanceClock(f.ctx, id, 30))
	if !called() {
		t.Error("a long crawl never gets an update")
	}
	if called() {
		t.Error("the same scene got two")
	}
	// Leaving the dungeon is an ordinary new scene, however soon.
	_, err = f.chat.Travel(f.ctx, id, ids["Dungeon"], nil)
	must(t, err)
	if called() {
		t.Error("the entrance is still the dungeon")
	}
	_, err = f.chat.Travel(f.ctx, id, ids["Room 1"], nil)
	must(t, err)
	must(t, f.st.Connect(f.ctx, id, ids["Room 1"], ids["Village"], 1))
	_, err = f.chat.SetPresent(f.ctx, id, odo.ID, false)
	must(t, err)
	far := f.npc(t, "Una", "")
	_ = far
	_, err = f.chat.Travel(f.ctx, id, ids["Village"], nil)
	must(t, err)
	if !called() {
		t.Error("leaving the dungeon brought no update")
	}
}

func TestGoToNewPlace(t *testing.T) {
	f := newChatFixture(t)
	ids := dungeon(t, f, 2)
	mira := f.npc(t, "Mira", "")
	id := f.world.ID
	must(t, f.st.AddSuggestion(f.ctx, id, "person", "Harlan", "", ""))
	if _, err := f.chat.GoToNewPlace(f.ctx, id, "I go.", NewPlace{Name: "Mill"}, nil); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("from nowhere: %v", err)
	}
	v, err := f.chat.Travel(f.ctx, id, ids["Room 1"], nil)
	must(t, err)
	if len(v.NewPlaceOn) != 3 || v.NewPlaceOn[0].ID != ids["Room 1"] || v.NewPlaceOn[1].ID != ids["Dungeon"] || v.NewPlaceOn[2].ID != "" {
		t.Fatalf("levels = %+v", v.NewPlaceOn)
	}
	_, err = f.chat.SetPresent(f.ctx, id, mira.ID, true)
	must(t, err)
	count := func() int {
		locs, err := f.st.Locations(f.ctx, id)
		must(t, err)
		return len(locs)
	}
	had := count()
	if !slices.Equal(v.Mentioned, []string{"Harlan"}) {
		t.Errorf("mentioned = %v", v.Mentioned)
	}

	// Refused, it leaves no place behind.
	for _, in := range []NewPlace{{Name: "  "}, {Name: "Mill", ParentID: ids["Village"]}, {Name: "Mill", ParentID: "loc_gone"}, {Name: "room 1", ParentID: ids["Dungeon"]}} {
		if _, err := f.chat.GoToNewPlace(f.ctx, id, "I go.", in, nil); apperr.CodeOf(err) != apperr.CodeInvalidInput {
			t.Errorf("%+v: %v", in, err)
		}
	}
	if count() != had {
		t.Fatal("a refused move left a place")
	}

	// Outside: joined to the dungeon, which holds the room on the world's map.
	v, err = f.chat.GoToNewPlace(f.ctx, id, "I go to the train station.", NewPlace{Name: " Train  Station "}, []string{mira.ID})
	must(t, err)
	if v.Location == nil || v.Location.Name != "Train Station" || v.Location.ParentID != "" {
		t.Fatalf("at %+v", v.Location)
	}
	station := v.Location.ID
	conns, err := f.st.Connections(f.ctx, id)
	must(t, err)
	joined := false
	for _, c := range conns {
		joined = joined || (c.Minutes == newWayMinutes && (c.A == station && c.B == ids["Dungeon"] || c.B == station && c.A == ids["Dungeon"]))
	}
	if !joined {
		t.Errorf("ways = %+v", conns)
	}
	msgs, err := f.st.WorldMessages(f.ctx, id)
	must(t, err)
	if line := msgs[len(msgs)-2]; line.Content != "I go to the train station." || line.Role != store.RolePlayer {
		t.Errorf("the line = %+v", line)
	}
	if !strings.Contains(msgs[len(msgs)-1].Content, "Train Station with Mira") {
		t.Errorf("the journey = %q", msgs[len(msgs)-1].Content)
	}

	// Inside where they are, and a name the map has is gone to rather than made again.
	v, err = f.chat.GoToNewPlace(f.ctx, id, "", NewPlace{Name: "Platform", ParentID: station}, nil)
	must(t, err)
	if v.Location.ParentID != station {
		t.Errorf("platform on %q", v.Location.ParentID)
	}
	had = count()
	v, err = f.chat.GoToNewPlace(f.ctx, id, "", NewPlace{Name: "village"}, nil)
	must(t, err)
	if v.Location.ID != ids["Village"] || count() != had {
		t.Errorf("at %+v of %d places", v.Location, count())
	}
}
