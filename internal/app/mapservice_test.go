package app

import (
	"encoding/json"
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

// threePlaces builds Tavern -10- Market -15- Docks, plus an unconnected Tower.
func threePlaces(t *testing.T, f *chatFixture, m *MapService) map[string]string {
	t.Helper()
	ids := map[string]string{}
	for _, name := range []string{"Tavern", "Market", "Docks", "Tower"} {
		v, err := m.CreateLocation(f.ctx, f.world.ID, LocationInput{Name: name, Description: "The " + name + "."})
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range v.Locations {
			if l.Name == name {
				ids[name] = l.ID
			}
		}
	}
	if _, err := m.Connect(f.ctx, f.world.ID, ids["Tavern"], ids["Market"], 10); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Connect(f.ctx, f.world.ID, ids["Docks"], ids["Market"], 15); err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestTravelMovesTheSceneTimeAndCompanions(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	ids := threePlaces(t, f, m)
	mira := f.npc(t, "Mira", "")
	bran := f.npc(t, "Bran", "")
	odo := f.npc(t, "Odo", "")
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	f.chat.SetPresent(f.ctx, f.world.ID, bran.ID, true)
	if _, err := m.PlaceCharacter(f.ctx, f.world.ID, odo.ID, ids["Docks"]); err != nil {
		t.Fatal(err)
	}
	f.model.replies = []string{"The tavern is warm."}
	f.chat.Send(f.ctx, f.world.ID, "Hello.", NarratorID)

	// The chat started off the map: travelling first only says where it is.
	v, err := f.chat.Travel(f.ctx, f.world.ID, ids["Tavern"], nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.Location == nil || v.Location.Name != "Tavern" || len(v.Messages) != 2 || v.Clock.Minutes != 480 {
		t.Fatalf("placing the scene: loc=%v msgs=%d clock=%d", v.Location, len(v.Messages), v.Clock.Minutes)
	}
	if d := v.Destinations; len(d) != 3 || d[0].Name != "Market" || d[1].Name != "Docks" || d[1].Minutes != 25 || d[2].Reachable {
		t.Errorf("destinations = %+v", d)
	}

	// Mira comes along, Bran stays, Odo is waiting at the docks.
	v, err = f.chat.Travel(f.ctx, f.world.ID, ids["Docks"], []string{mira.ID, odo.ID})
	if err != nil {
		t.Fatal(err)
	}
	if v.Location.Name != "Docks" || v.Clock.Minutes != 480+25 {
		t.Errorf("after travel: loc=%s clock=%d", v.Location.Name, v.Clock.Minutes)
	}
	last := v.Messages[len(v.Messages)-1]
	if last.Role != store.RoleSystem || last.Content != "You travelled to Docks with Mira, taking 25 minutes. Odo is here." {
		t.Errorf("travel line = %q", last.Content)
	}
	where := map[string]CastEntry{}
	for _, c := range v.Cast {
		where[c.Name] = c
	}
	if !where["Mira"].Present || !where["Odo"].Present || where["Bran"].Present {
		t.Errorf("presence: %+v", where)
	}
	if where["Bran"].LocationName != "Tavern" || where["Mira"].LocationName != "Docks" || where["You"].LocationName != "Docks" {
		t.Errorf("positions: bran=%q mira=%q player=%q", where["Bran"].LocationName, where["Mira"].LocationName, where["You"].LocationName)
	}

	// The whole transcript survives the scene change, and the prompt knows the place and time.
	f.model.replies = []string{"Gulls cry."}
	v, _ = f.chat.Send(f.ctx, f.world.ID, "Look around.", NarratorID)
	msgs, _ := json.Marshal(f.model.lastRequest()["messages"])
	for _, want := range []string{"Current location: Docks", "Ways on from here: Market (15 minutes)", "Time: Day 1, 08:25 (morning)", "Here: You, Mira, Odo", "The tavern is warm."} {
		if !strings.Contains(string(msgs), want) {
			t.Errorf("prompt missing %q: %s", want, msgs)
		}
	}
	if v.Messages[len(v.Messages)-1].Clock != 480+25 {
		t.Errorf("message clock = %d", v.Messages[len(v.Messages)-1].Clock)
	}

	// An unconnected place can still be reached; it just costs no time.
	if v, err = f.chat.Travel(f.ctx, f.world.ID, ids["Tower"], nil); err != nil || v.Clock.Minutes != 505 {
		t.Errorf("tower: %v clock=%d", err, v.Clock.Minutes)
	}
	if _, err := f.chat.Travel(f.ctx, f.world.ID, ids["Tower"], nil); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("travelling to where you are: %v", err)
	}
}

func TestPresenceFollowsPlacement(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	ids := threePlaces(t, f, m)
	mira := f.npc(t, "Mira", "Hello, traveller.")
	f.chat.Travel(f.ctx, f.world.ID, ids["Market"], nil)

	// Placing someone where the scene is brings them in; elsewhere takes them out.
	v, err := m.PlaceCharacter(f.ctx, f.world.ID, mira.ID, ids["Market"])
	if err != nil {
		t.Fatal(err)
	}
	if !entry(v.Characters, "Mira").Present || v.HereID != ids["Market"] {
		t.Errorf("placed here: %+v", entry(v.Characters, "Mira"))
	}
	v, _ = m.PlaceCharacter(f.ctx, f.world.ID, mira.ID, ids["Docks"])
	if e := entry(v.Characters, "Mira"); e.Present || e.LocationName != "Docks" {
		t.Errorf("placed away: %+v", e)
	}
	// Bringing her in from the chat moves her here; sending her out puts her offstage.
	cv, _ := f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	if e := entry(cv.Cast, "Mira"); !e.Present || e.LocationName != "Market" {
		t.Errorf("brought in: %+v", e)
	}
	if len(cv.Messages) != 0 {
		t.Errorf("arriving posted %d messages", len(cv.Messages))
	}
	cv, _ = f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, false)
	if e := entry(cv.Cast, "Mira"); e.Present || e.LocationName != "" {
		t.Errorf("sent out: %+v", e)
	}
	// Travelling writes its one line; arriving in the new scene adds nothing.
	f.chat.Travel(f.ctx, f.world.ID, ids["Tavern"], nil)
	cv, _ = f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	if len(cv.Messages) != 1 {
		t.Errorf("after travel: %d messages", len(cv.Messages))
	}

	if _, err := m.PlaceCharacter(f.ctx, f.world.ID, cv.PlayerID, ids["Docks"]); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("placing the player: %v", err)
	}
	// Deleting the scene's location leaves the scene nowhere and her offstage.
	mv, err := m.DeleteLocation(f.ctx, f.world.ID, ids["Tavern"])
	if err != nil || mv.HereID != "" || entry(mv.Characters, "Mira").LocationID != "" || len(mv.Connections) != 1 {
		t.Errorf("delete: %v here=%q conns=%d", err, mv.HereID, len(mv.Connections))
	}
}

func TestClock(t *testing.T) {
	f := newChatFixture(t)
	v, err := f.chat.SetClock(f.ctx, f.world.ID, ClockInput{Day: 3, Hour: 21, Minute: 5, CalendarStart: "1892-03-13"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Clock.Day != 3 || v.Clock.Date != "1892-03-15" || v.Clock.Part != "evening" {
		t.Errorf("clock = %+v", v.Clock)
	}
	if v, _ = f.chat.AdvanceClock(f.ctx, f.world.ID, 4*60); v.Clock.Day != 4 || v.Clock.Hour != 1 {
		t.Errorf("advanced = %+v", v.Clock)
	}
	if _, err := f.chat.SetClock(f.ctx, f.world.ID, ClockInput{Day: 1, Hour: 24}); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("hour 24: %v", err)
	}
	if _, err := f.chat.SetClock(f.ctx, f.world.ID, ClockInput{Day: 1, CalendarStart: "March"}); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("bad date: %v", err)
	}
}

func entry(cast []CastEntry, name string) CastEntry {
	for _, c := range cast {
		if c.Name == name {
			return c
		}
	}
	return CastEntry{}
}

func TestTidyMovesEveryPlaceAndUndoes(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	threePlaces(t, f, m)
	// Everything on one spot.
	v, _ := m.View(f.ctx, f.world.ID)
	pile := make([]store.LocationPoint, 0, len(v.Locations))
	for _, l := range v.Locations {
		pile = append(pile, store.LocationPoint{ID: l.ID, X: 500, Y: 300})
	}
	if _, err := m.MoveLocations(f.ctx, f.world.ID, pile); err != nil {
		t.Fatal(err)
	}
	res, err := m.Tidy(f.ctx, f.world.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[[2]float64]bool{}
	for _, l := range res.View.Locations {
		seen[[2]float64{l.X, l.Y}] = true
	}
	if len(seen) != 4 || len(res.Before) != 4 || res.Before[0].X != 500 {
		t.Fatalf("tidy: %d distinct spots, before=%+v", len(seen), res.Before)
	}
	back, err := m.MoveLocations(f.ctx, f.world.ID, res.Before)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range back.Locations {
		if l.X != 500 || l.Y != 300 {
			t.Errorf("undo left %s at %v,%v", l.Name, l.X, l.Y)
		}
	}
}

func TestPlacesCanBeIndoors(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	ids := threePlaces(t, f, m)
	v, err := m.SetIndoors(f.ctx, f.world.ID, ids["Tavern"], true)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range v.Locations {
		if l.Indoors != (l.Name == "Tavern") {
			t.Errorf("%s indoors = %v", l.Name, l.Indoors)
		}
	}
	v, _ = m.SetIndoors(f.ctx, f.world.ID, ids["Tavern"], false)
	for _, l := range v.Locations {
		if l.Indoors {
			t.Errorf("%s still indoors", l.Name)
		}
	}
	other, _ := f.st.CreateWorld(f.ctx, "Elsewhere", "")
	if _, err := m.SetIndoors(f.ctx, other.ID, ids["Tavern"], true); err == nil {
		t.Error("set from another world")
	}
}

// "Narrate the arrival" sends the narrator nothing; asked for a plain reply over a history
// that ended at the old place, a local model kept describing the marsh at the tavern. The
// narrator's first words after a journey open the new scene instead, and regenerating them
// does again.
func TestArrivalOpensTheNewScene(t *testing.T) {
	f := newChatFixture(t)
	m := NewMapService(f.st, f.chat.queue)
	ids := threePlaces(t, f, m)
	mira := f.npc(t, "Mira", "")
	odo := f.npc(t, "Odo", "")
	if _, err := m.PlaceCharacter(f.ctx, f.world.ID, odo.ID, ids["Docks"]); err != nil {
		t.Fatal(err)
	}
	f.chat.Travel(f.ctx, f.world.ID, ids["Tavern"], nil)
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	f.model.replies = []string{"Mira wipes the bar."}
	f.chat.Send(f.ctx, f.world.ID, "Evening.", NarratorID)

	if _, err := f.chat.Travel(f.ctx, f.world.ID, ids["Docks"], []string{mira.ID}); err != nil {
		t.Fatal(err)
	}
	f.model.replies = []string{"Gulls wheel over the docks."}
	v, err := f.chat.Send(f.ctx, f.world.ID, "", NarratorID)
	if err != nil {
		t.Fatal(err)
	}
	p := f.model.lastPrompt()
	for _, want := range []string{"A new scene begins, 25 minutes after the last one, at Docks",
		"You and Mira have just arrived at Docks, leaving Tavern behind. Odo is already here."} {
		if !strings.Contains(p, want) {
			t.Errorf("arrival prompt missing %q:\n%s", want, p)
		}
	}
	if last := v.Messages[len(v.Messages)-1]; !strings.Contains(last.Content, "Gulls wheel over the docks.") {
		t.Errorf("arrival = %q", last.Content)
	}

	f.model.replies = []string{"Rope creaks on the pilings."}
	if _, err := f.chat.Regenerate(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	if p := f.model.lastPrompt(); !strings.Contains(p, "have just arrived at Docks") {
		t.Errorf("regenerated arrival lost its pitch:\n%s", p)
	}

	// Once the scene has begun, the narrator answers as usual.
	f.model.replies = []string{"Odo nods."}
	f.chat.Send(f.ctx, f.world.ID, "Hello, Odo.", NarratorID)
	if p := f.model.lastPrompt(); strings.Contains(p, "A new scene begins") {
		t.Errorf("a later reply was told a scene begins:\n%s", p)
	}
}
