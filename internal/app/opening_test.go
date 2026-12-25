package app

import (
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

// lastPrompt joins every message of the latest request, for checking what the model saw.
func (f *fakeModel) lastPrompt() string {
	var b strings.Builder
	for _, m := range f.lastRequest()["messages"].([]any) {
		b.WriteString(m.(map[string]any)["content"].(string))
		b.WriteString("\n")
	}
	return b.String()
}

func TestBeginWritesTheOpening(t *testing.T) {
	f := newChatFixture(t)
	niko, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{
		Name: "Niko", Description: "A sorceress.", Core: "F-rank sorceress; loud", FirstMes: "Hey, you didn't pass either?",
	})
	book, err := f.st.CreateLorebook(f.ctx, store.Lorebook{WorldID: f.world.ID, Name: "Lore", Enabled: true, ScanDepth: 4, Budget: 600, Threshold: 0.55})
	if err != nil {
		t.Fatal(err)
	}
	// Keyed on words of the world's description: with no messages, the opening looks lore up
	// from the world, the place and the cast.
	if _, err := f.st.SaveLoreEntry(f.ctx, store.LoreEntry{
		LorebookID: book.ID, Title: "Port", Keys: []string{"drowned port"}, Content: "The bells ring under the water.",
		Enabled: true, Position: "before", Logic: "and_any",
	}); err != nil {
		t.Fatal(err)
	}

	harbour, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Harbour", "Black water and gulls.", 100, 100)
	f.st.CreateLocation(f.ctx, f.world.ID, "Lighthouse", "A dead lamp.", 300, 100)

	// The setup call puts the story at the harbour with Niko; then the narrator writes.
	f.model.picks = []string{`{"place": "harbour", "with": ["Niko", "Nobody"]}`}
	f.model.replies = []string{"Fog rolls over the drowned port."}
	v, err := f.chat.Begin(f.ctx, f.world.ID, "start at the harbour")
	if err != nil {
		t.Fatal(err)
	}
	open, _ := f.st.OpenScene(f.ctx, f.world.ID)
	ids, _ := f.st.PresentIDs(f.ctx, open.ID)
	if open.LocationID != harbour.ID || len(ids) != 1 || ids[0] != niko.ID {
		t.Fatalf("scene at %q with %v", open.LocationID, ids)
	}
	for _, c := range v.Cast {
		if c.LocationID != harbour.ID {
			t.Errorf("%s is at %q, not the harbour", c.Name, c.LocationID)
		}
	}
	if len(v.Messages) != 1 || v.Messages[0].Role != store.RoleNarrator || v.Messages[0].Content != "*Fog rolls over the drowned port.*" &&
		v.Messages[0].Content != "Fog rolls over the drowned port." {
		t.Fatalf("messages = %+v", v.Messages)
	}
	p := f.model.lastPrompt()
	for _, want := range []string{"Begin the story", "Already here: Niko (F-rank sorceress; loud)", "start at the harbour", "The bells ring under the water.", "Black water and gulls."} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q:\n%s", want, p)
		}
	}
	if strings.Contains(p, "didn't pass either") {
		t.Error("the card greeting reached the prompt")
	}

	// Regenerating the opening writes another opening, with the same wish.
	f.model.replies = []string{"Rain on the slate roofs."}
	if v, err = f.chat.Regenerate(f.ctx, f.world.ID); err != nil || len(v.Messages[0].Swipes) != 2 {
		t.Fatalf("regenerate: %v %+v", err, v.Messages)
	}
	if p := f.model.lastPrompt(); !strings.Contains(p, "Begin the story") || !strings.Contains(p, "start at the harbour") {
		t.Errorf("regenerated opening lost its instruction:\n%s", p)
	}

	// A story under way is not begun again.
	if _, err := f.chat.Begin(f.ctx, f.world.ID, ""); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("second begin: %v", err)
	}
}

func TestBeginFallsBackToWherePeopleAre(t *testing.T) {
	f := newChatFixture(t)
	docks, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Docks", "Wet planks.", 100, 100)
	f.st.CreateLocation(f.ctx, f.world.ID, "Hill", "Wind.", 300, 100)
	mira, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Mira", Description: "A fisher."})
	if err := f.st.SetCharacterLocation(f.ctx, mira.ID, docks.ID); err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{"I think somewhere nice."}
	f.model.replies = []string{"Nets dry in the wind."}
	if _, err := f.chat.Begin(f.ctx, f.world.ID, ""); err != nil {
		t.Fatal(err)
	}
	open, _ := f.st.OpenScene(f.ctx, f.world.ID)
	ids, _ := f.st.PresentIDs(f.ctx, open.ID)
	if open.LocationID != docks.ID || len(ids) != 1 || ids[0] != mira.ID {
		t.Fatalf("scene at %q with %v", open.LocationID, ids)
	}
}

// With nobody to write it the opening fails before anything is placed, so beginning again
// once a model answers starts from the same clean world.
func TestBeginWithNoServerPlacesNobody(t *testing.T) {
	f := newChatFixture(t)
	docks, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Docks", "Wet planks.", 100, 100)
	mira, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Mira", Description: "A fisher."})
	if err := f.st.SetCharacterLocation(f.ctx, mira.ID, docks.ID); err != nil {
		t.Fatal(err)
	}
	var auth string
	srv := fakeEndpoint(t, &auth)
	gone := srv.URL
	srv.Close()
	for _, c := range []struct{ url, code string }{{gone, apperr.CodeLLMUnreachable}, {"", apperr.CodeNoModel}} {
		if c.url == "" {
			if _, err := f.chat.settings.SwitchProfile(f.ctx, ProfileCustom); err != nil {
				t.Fatal(err)
			}
		} else if _, err := f.chat.settings.SaveConnection(f.ctx, ConnectionInput{Profile: ProfileLocal, BaseURL: c.url}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.chat.Begin(f.ctx, f.world.ID, ""); apperr.CodeOf(err) != c.code {
			t.Fatalf("begin: %v, want %s", err, c.code)
		}
		open, _ := f.st.OpenScene(f.ctx, f.world.ID)
		ids, _ := f.st.PresentIDs(f.ctx, open.ID)
		if open.LocationID != "" || len(ids) != 0 {
			t.Fatalf("%s left the scene at %q with %v", c.code, open.LocationID, ids)
		}
	}
}
