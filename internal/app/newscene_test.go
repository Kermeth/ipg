package app

import (
	"strings"
	"testing"

	"ipg/internal/apperr"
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
	if _, err := f.chat.SuggestScenes(f.ctx, f.world.ID, ""); apperr.CodeOf(err) != apperr.CodeInvalidInput {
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
	cards, err := f.chat.SuggestScenes(f.ctx, f.world.ID, "a quiet night")
	if err != nil || len(cards) != 3 || cards[1].Place != "Tower" || cards[1].Direction != "character" {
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
	n := len(v.Messages)
	if n < 3 || v.Messages[n-2].Role != store.RoleSystem || !strings.Contains(v.Messages[n-2].Content, "A new scene begins: The Tower. 9 hours 30 minutes later, at Tower.") ||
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
