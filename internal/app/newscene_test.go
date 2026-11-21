package app

import (
	"slices"
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

func TestEndingASceneProposesAndBeginsTheNext(t *testing.T) {
	f := newChatFixture(t)
	harbour, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Harbour", "Black water and gulls.", 100, 100)
	tower, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Tower", "A dead lamp.", 300, 100)
	if _, err := NewMapService(f.st, f.chat.queue).Connect(f.ctx, f.world.ID, harbour.ID, tower.ID, 30); err != nil {
		t.Fatal(err)
	}
	niko, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Niko", Description: "A sorceress.", Core: "loud sorceress"})
	rin, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Rin", Description: "A mage.", Core: "sharp mage"})
	keeper, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Keeper", Description: "Keeps the tower."})
	if err := f.st.SetCharacterLocation(f.ctx, keeper.ID, tower.ID); err != nil {
		t.Fatal(err)
	}

	// Nothing to end before the story begins.
	if _, err := f.chat.SuggestScenes(f.ctx, f.world.ID, SceneRequest{}); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("suggest before the story: %v", err)
	}

	f.model.picks = []string{`{"place": "Harbour", "with": ["Niko", "Rin"]}`}
	f.model.replies = []string{"Fog rolls over the harbour."}
	if _, err := f.chat.Begin(f.ctx, f.world.ID, ""); err != nil {
		t.Fatal(err)
	}
	clock0, _ := f.st.World(f.ctx, f.world.ID)

	f.model.picks = []string{`{"cards": [
	 {"emoji": "🌅", "title": "Morning", "pitch": "Dawn at the harbour.", "place": "Harbour", "hours": 8, "with": ["Niko", "Rin"]},
	 {"emoji": "🕯", "title": "The Tower", "pitch": "Niko climbs the dead lighthouse.", "place": "Tower", "hours": 9, "with": ["Niko"]},
	 {"emoji": "🔥", "title": "Fire", "pitch": "The harbour burns.", "place": "Harbour", "hours": 0, "with": []}]}`}
	cards, err := f.chat.SuggestScenes(f.ctx, f.world.ID, SceneRequest{Hint: "a quiet night"})
	// The hooks' order is partly chance (freshen); the keeper, never met, is one of them.
	meet := slices.ContainsFunc(cards, func(c prompt.SceneCard) bool { return c.Direction == "meet" && c.Hook.Label == "Keeper" })
	if err != nil || len(cards) != 3 || cards[1].Place != "Tower" || !meet {
		t.Fatalf("cards = %+v, %v", cards, err)
	}
	p := f.model.lastPrompt()
	for _, want := range []string{"a quiet night", "Harbour (here)", "Tower (30 minutes away)", "Niko (loud sorceress), here now",
		"Keeper", "Fog rolls over the harbour."} {
		if !strings.Contains(p, want) {
			t.Errorf("cards prompt lacks %q", want)
		}
	}

	// The tower card: the scene moves there with Niko; Rin stays behind at the harbour, and the
	// keeper, who lives at the tower, is there to meet them.
	f.model.replies = []string{"The lamp room is cold."}
	c := cards[1]
	v, err := f.chat.NewScene(f.ctx, f.world.ID, SceneChoice{Title: c.Title, Pitch: c.Pitch, Place: c.Place, Hours: c.Hours, With: c.With})
	if err != nil {
		t.Fatal(err)
	}
	// Each new scene was announced for its title card, before the narrator wrote.
	if ev := f.scenesStarted(); len(ev) != 2 || ev[0].Kind != SceneKindOpening || ev[0].Place != "Harbour" ||
		ev[1].Kind != SceneKindScene || ev[1].Title != "The Tower" || ev[1].Place != "Tower" || ev[1].Elapsed != 9*60+30 ||
		ev[1].SceneID != v.SceneID || ev[1].World != "Saltmarsh" {
		t.Errorf("scene events = %+v", ev)
	}
	open, _ := f.st.OpenScene(f.ctx, f.world.ID)
	ids, _ := f.st.PresentIDs(f.ctx, open.ID)
	if open.LocationID != tower.ID || strings.Join(ids, ",") != niko.ID+","+keeper.ID && strings.Join(ids, ",") != keeper.ID+","+niko.ID {
		t.Errorf("scene at %q with %v", open.LocationID, ids)
	}
	w, _ := f.st.World(f.ctx, f.world.ID)
	if w.Clock-clock0.Clock != 9*60+30 {
		t.Errorf("clock moved %d minutes", w.Clock-clock0.Clock)
	}
	for _, ch := range v.Cast {
		if ch.ID == rin.ID && ch.LocationID != harbour.ID {
			t.Errorf("Rin went to %q", ch.LocationID)
		}
	}
	// The screen shows the new scene alone, with the one before it as "Previously"; the
	// opening's prompt below still reads the harbour scene.
	n := len(v.Messages)
	if v.Messages[0].SceneID != open.ID || v.Previous == nil || v.Previous.ID == open.ID || !v.Started {
		t.Errorf("view: first message in %q, previous %+v", v.Messages[0].SceneID, v.Previous)
	}
	if trail, err := f.chat.Scenes(f.ctx, f.world.ID); err != nil || len(trail) != 2 ||
		trail[1].ID != open.ID || trail[1].Title != "The Tower" || !trail[1].Open || trail[0].Open {
		t.Errorf("trail = %+v, %v", trail, err)
	}
	if n != 2 || v.Messages[n-2].Role != store.RoleSystem || !strings.Contains(v.Messages[n-2].Content, "A new scene begins: The Tower. 9 hours 30 minutes later, at Tower.") ||
		!strings.Contains(v.Messages[n-1].Content, "The lamp room is cold.") {
		t.Fatalf("messages = %+v", v.Messages[max(0, n-3):])
	}
	p = f.model.lastPrompt()
	for _, want := range []string{"A new scene begins", "at Tower", "Niko climbs the dead lighthouse.", "Fog rolls over the harbour."} {
		if !strings.Contains(p, want) {
			t.Errorf("opening prompt lacks %q", want)
		}
	}

	// Regenerating the opening writes it again from the same pitch.
	f.model.replies = []string{"Wind howls through the lamp room."}
	if _, err := f.chat.Regenerate(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	if p := f.model.lastPrompt(); !strings.Contains(p, "Niko climbs the dead lighthouse.") {
		t.Errorf("regenerated opening lost its pitch")
	}

	// The player's own wish, staying here: whoever is not named leaves, offstage.
	f.model.replies = []string{"Morning light."}
	if _, err := f.chat.NewScene(f.ctx, f.world.ID, SceneChoice{Pitch: "we wake up", Hours: 8, With: []string{"Keeper"}}); err != nil {
		t.Fatal(err)
	}
	open, _ = f.st.OpenScene(f.ctx, f.world.ID)
	ids, _ = f.st.PresentIDs(f.ctx, open.ID)
	if open.LocationID != tower.ID || strings.Join(ids, ",") != keeper.ID {
		t.Errorf("staying: scene at %q with %v", open.LocationID, ids)
	}
	if n, _ := f.st.Character(f.ctx, niko.ID); n.LocationID != "" {
		t.Errorf("Niko is still at %q", n.LocationID)
	}
	if _, err := f.chat.NewScene(f.ctx, f.world.ID, SceneChoice{Place: "Atlantis"}); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("unknown place: %v", err)
	}
}

// scenesStarted are the scene announcements so far, in order.
func (f *chatFixture) scenesStarted() []SceneStarted {
	var out []SceneStarted
	for _, e := range f.events {
		if s, ok := e.(SceneStarted); ok {
			out = append(out, s)
		}
	}
	return out
}

// "Just begin" with a wish: the wish is read into place and company, a place the map lacks is
// drawn beside the one it is near, and somebody with no card is invented and joins the scene.
func TestJustBeginReadsTheWishAndGrowsTheWorld(t *testing.T) {
	f := newChatFixture(t)
	harbour, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Harbour", "Black water and gulls.", 100, 100)
	niko, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Niko", Description: "A sorceress.", Core: "loud sorceress"})
	rin, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Rin", Description: "A mage.", Core: "sharp mage"})
	f.model.picks = []string{`{"place": "Harbour", "with": ["Niko", "Rin"]}`}
	f.model.replies = []string{"Fog rolls over the harbour."}
	if _, err := f.chat.Begin(f.ctx, f.world.ID, ""); err != nil {
		t.Fatal(err)
	}

	f.model.picks = []string{
		`{"place": "Harbour", "newPlace": {"name": "Drowned Chapel", "about": "Half under the lake.", "near": "Harbour", "minutes": 45},
		  "with": ["Niko"], "newcomers": [{"name": "Ysolde", "idea": "a pilgrim nun"}, {"name": "Rin", "idea": "already here"}]}`,
		conceivedAnswer,
	}
	f.model.replies = []string{"Candles gutter in the flooded nave."}
	wish := "we row to the Drowned Chapel, Niko and Rin come, and a pilgrim nun waits there"
	v, err := f.chat.NewScene(f.ctx, f.world.ID, SceneChoice{Pitch: wish, Hours: 2, With: []string{"Niko", "Rin"}, ReadWish: true})
	if err != nil {
		t.Fatal(err)
	}
	if p := f.model.requestPrompt(len(f.model.requests) - 3); !strings.Contains(p, wish) || !strings.Contains(p, "Harbour (here)") {
		t.Errorf("the wish call lacks the wish or the places:\n%s", p)
	}

	locs, _ := f.st.Locations(f.ctx, f.world.ID)
	var chapel store.Location
	for _, l := range locs {
		if l.Name == "Drowned Chapel" {
			chapel = l
		}
	}
	if chapel.ID == "" || chapel.Description != "Half under the lake." {
		t.Fatalf("places = %+v", locs)
	}
	conns, _ := f.st.Connections(f.ctx, f.world.ID)
	if len(conns) != 1 || conns[0].Minutes != 45 || (conns[0].A != chapel.ID && conns[0].B != chapel.ID) || (conns[0].A != harbour.ID && conns[0].B != harbour.ID) {
		t.Errorf("ways = %+v", conns)
	}

	var ysolde store.Character
	for _, c := range v.Cast {
		if c.Name == "Ysolde" {
			ysolde = c.Character
		}
	}
	if ysolde.ID == "" || !strings.Contains(ysolde.Description, "retired knight") {
		t.Fatalf("no newcomer in %+v", v.Cast)
	}
	open, _ := f.st.OpenScene(f.ctx, f.world.ID)
	ids, _ := f.st.PresentIDs(f.ctx, open.ID)
	if open.LocationID != chapel.ID || !slices.Contains(ids, niko.ID) || !slices.Contains(ids, rin.ID) || !slices.Contains(ids, ysolde.ID) || len(ids) != 3 {
		t.Errorf("scene at %q with %v", open.LocationID, ids)
	}
	n := len(v.Messages)
	if !strings.Contains(v.Messages[n-2].Content, "at Drowned Chapel") || !strings.Contains(v.Messages[n-2].Content, "Ysolde") {
		t.Errorf("scene line = %q", v.Messages[n-2].Content)
	}
	if p := f.model.lastPrompt(); !strings.Contains(p, "Ysolde") || !strings.Contains(p, "at Drowned Chapel") {
		t.Errorf("the opening does not know the newcomer or the place:\n%s", p)
	}
	if got := len(f.model.lookRequests); got != 1 {
		t.Errorf("%d appearance calls, want 1", got)
	}
	if !slices.ContainsFunc(f.events, func(e any) bool { m, ok := e.(MapUpdated); return ok && slices.Contains(m.Added, "Drowned Chapel") }) {
		t.Error("the map was not told")
	}
}

// An unusable reading of the wish keeps "Just begin" as it was: here, with everyone present.
func TestJustBeginKeepsTheSceneWhenTheWishIsUnreadable(t *testing.T) {
	f := newChatFixture(t)
	harbour, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Harbour", "Black water.", 100, 100)
	niko, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Niko", Description: "A sorceress."})
	f.model.picks = []string{`{"place": "Harbour", "with": ["Niko"]}`}
	f.model.replies = []string{"Fog."}
	if _, err := f.chat.Begin(f.ctx, f.world.ID, ""); err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{"no idea"}
	f.model.replies = []string{"Morning."}
	if _, err := f.chat.NewScene(f.ctx, f.world.ID, SceneChoice{Pitch: "we wake", Hours: 8, With: []string{"Niko"}, ReadWish: true}); err != nil {
		t.Fatal(err)
	}
	open, _ := f.st.OpenScene(f.ctx, f.world.ID)
	ids, _ := f.st.PresentIDs(f.ctx, open.ID)
	if open.LocationID != harbour.ID || strings.Join(ids, ",") != niko.ID {
		t.Errorf("scene at %q with %v", open.LocationID, ids)
	}
}

// "Just begin" opens with the cast the player picked plus anyone the wish names, whatever the
// model's reading says: the model once dropped a named person, and a present one the player
// unticked stays out.
func TestJustBeginKeepsThePickAndWhoTheWishNames(t *testing.T) {
	f := newChatFixture(t)
	harbour, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Harbour", "Black water.", 100, 100)
	niko, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Niko", Description: "A sorceress."})
	rin, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Rin Asa", Description: "A mage."})
	odo, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Odo", Description: "A sailor."})
	f.model.picks = []string{`{"place": "Harbour", "with": ["Niko", "Odo"]}`}
	f.model.replies = []string{"Fog."}
	if _, err := f.chat.Begin(f.ctx, f.world.ID, ""); err != nil {
		t.Fatal(err)
	}
	// Odo is present but not picked; Rin is away and only named (by first name) in the wish.
	f.model.picks = []string{`{"where": "", "about": "", "near": "Harbour", "dir": "", "minutes": 0, "with": ["Odo"], "newcomers": []}`}
	f.model.replies = []string{"Morning."}
	if _, err := f.chat.NewScene(f.ctx, f.world.ID, SceneChoice{Pitch: "breakfast with Rin", Hours: 8, With: []string{"Niko"}, ReadWish: true}); err != nil {
		t.Fatal(err)
	}
	open, _ := f.st.OpenScene(f.ctx, f.world.ID)
	ids, _ := f.st.PresentIDs(f.ctx, open.ID)
	if open.LocationID != harbour.ID || len(ids) != 2 || !slices.Contains(ids, niko.ID) || !slices.Contains(ids, rin.ID) || slices.Contains(ids, odo.ID) {
		t.Errorf("scene at %q with %v (niko %s, rin %s, odo %s)", open.LocationID, ids, niko.ID, rin.ID, odo.ID)
	}
}

// requestPrompt joins every message of the i-th recorded request.
func (f *fakeModel) requestPrompt(i int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var b strings.Builder
	if i < 0 || i >= len(f.requests) {
		return ""
	}
	for _, m := range f.requests[i]["messages"].([]any) {
		b.WriteString(m.(map[string]any)["content"].(string))
		b.WriteString("\n")
	}
	return b.String()
}

// A new scene moves the clock itself, so the tracker pass that reads its opening ("four hours
// later, the morning sun...") must not count the skip again; the next pass counts time as
// usual, and every line takes at least a minute even when the pass answers 0.
func TestTrackerDoesNotCountASceneSkipTwice(t *testing.T) {
	f := newChatFixture(t)
	f.st.CreateLocation(f.ctx, f.world.ID, "Harbour", "Black water.", 100, 100)
	f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Niko", Description: "A sorceress."})
	f.model.picks = []string{`{"place": "Harbour", "with": ["Niko"]}`}
	f.model.replies = []string{"Fog."}
	if _, err := f.chat.Begin(f.ctx, f.world.ID, ""); err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{`{"minutes": 20, "characters": [], "arrived": [], "left": []}`}
	if _, err := f.chat.UpdateTrackers(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	clock := func() int { v, _ := f.chat.View(f.ctx, f.world.ID); return v.Clock.Minutes }
	if got := clock(); got != 480+20 {
		t.Fatalf("after the story's opening: clock %d", got)
	}

	f.model.replies = []string{"Four hours later, the evening tide comes in."}
	if _, err := f.chat.NewScene(f.ctx, f.world.ID, SceneChoice{Hours: 4, With: []string{"Niko"}}); err != nil {
		t.Fatal(err)
	}
	if p := f.model.lastPrompt(); !strings.Contains(p, "It is now Day 1, 12:20 (midday)") {
		t.Errorf("the scene opening is not told the time:\n%s", p)
	}
	f.model.picks = []string{`{"minutes": 240, "characters": [], "arrived": [], "left": []}`}
	if _, err := f.chat.UpdateTrackers(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	if got := clock(); got != 500+240 {
		t.Errorf("the skip was counted again: clock %d, want %d", got, 500+240)
	}

	f.model.replies = []string{"Niko shrugs."}
	if _, err := f.chat.Send(f.ctx, f.world.ID, "We talk a while.", NarratorID); err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{`{"minutes": 0, "characters": [], "arrived": [], "left": []}`}
	if _, err := f.chat.UpdateTrackers(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	if got := clock(); got != 740+2 {
		t.Errorf("two new lines took no time: clock %d, want %d", got, 742)
	}
}
