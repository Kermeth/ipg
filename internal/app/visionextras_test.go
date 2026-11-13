package app

import (
	"testing"

	"ipg/internal/apperr"
)

func TestSuggestExpressionOnlyWithVision(t *testing.T) {
	f := newChatFixture(t)
	c := mustCreate(t, f, "Mira")
	face := pngDataURL(t, 40, 80)
	if _, err := f.chat.SuggestExpression(f.ctx, c.ID, face); apperr.CodeOf(err) != apperr.CodeNoVision {
		t.Errorf("without vision: %v", err)
	}
	if n := len(f.model.requests); n != 0 {
		t.Fatalf("%d calls without vision", n)
	}
	f.model.setVision(true)
	f.model.picks = []string{`{"label": "Joy"}`}
	got, err := f.chat.SuggestExpression(f.ctx, c.ID, face)
	if err != nil || got != "joy" {
		t.Errorf("%q %v", got, err)
	}
	// The picture went with the call.
	msgs := f.model.lastRequest()["messages"].([]any)
	if parts, _ := msgs[1].(map[string]any)["content"].([]any); len(parts) != 2 {
		t.Errorf("no picture sent: %v", msgs[1])
	}
	f.model.picks = []string{`{"label": "exasperated wink"}`}
	if _, err := f.chat.SuggestExpression(f.ctx, c.ID, face); apperr.CodeOf(err) != apperr.CodeLLMBadResponse {
		t.Errorf("a label not offered: %v", err)
	}
}

func TestReadBackdropSuggestsAndStoresNothing(t *testing.T) {
	f := newChatFixture(t)
	inn, err := f.st.CreateLocation(f.ctx, f.world.ID, "The Gilded Eel", "", 10, 10)
	if err != nil {
		t.Fatal(err)
	}
	f.model.setVision(true)
	if _, err := f.chat.ReadBackdrop(f.ctx, inn.ID); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("no backdrop: %v", err)
	}
	if _, err := NewPortraitService(f.st).SetBackdrop(f.ctx, inn.ID, pngDataURL(t, 320, 180)); err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{`{"description": "A low room of smoke and lamplight.", "indoors": true, "spots": ["the bar", "the hearth"]}`}
	got, err := f.chat.ReadBackdrop(f.ctx, inn.ID)
	if err != nil || !got.Indoors || len(got.Spots) != 2 || got.Description == "" {
		t.Errorf("%+v %v", got, err)
	}
	after, _ := f.st.Location(f.ctx, inn.ID)
	if after.Description != "" || after.Indoors || len(after.Spots) != 0 {
		t.Errorf("a suggestion was stored: %+v", after)
	}
}

func TestReadPortraitOutfitSeedsOnlyAnEmptyTracker(t *testing.T) {
	f := newChatFixture(t)
	c := mustCreate(t, f, "Rhea")
	f.model.setVision(true)
	if _, err := NewPortraitService(f.st).Set(f.ctx, c.ID, pngDataURL(t, 40, 80)); err != nil {
		t.Fatal(err)
	}
	answer := `{"outfit": "a leather harness and a teal skirt", "tags": ["leather harness", "teal skirt"]}`
	f.model.picks = []string{answer}
	got, err := f.chat.ReadPortraitOutfit(f.ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	states, _ := f.st.States(f.ctx, f.world.ID)
	if states[c.ID].Outfit != "a leather harness and a teal skirt" {
		t.Errorf("tracker: %+v", states[c.ID])
	}
	if got.OutfitTags != "leather harness, teal skirt" || got.OutfitFrom != "a leather harness and a teal skirt" {
		t.Errorf("tags %q for %q", got.OutfitTags, got.OutfitFrom)
	}
	// The story changed her clothes: a second read updates the tags, never the tracker.
	st := states[c.ID]
	st.Outfit = "a travelling cloak"
	if err := f.st.SetState(f.ctx, st); err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{answer}
	got, err = f.chat.ReadPortraitOutfit(f.ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	states, _ = f.st.States(f.ctx, f.world.ID)
	if states[c.ID].Outfit != "a travelling cloak" || got.OutfitFrom != "a travelling cloak" {
		t.Errorf("the tracker was overwritten: %+v / from %q", states[c.ID], got.OutfitFrom)
	}
}

func TestFleshOutSendsThePictureWhenTheModelCanSee(t *testing.T) {
	f := newChatFixture(t)
	if _, err := f.chat.View(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	c := mustCreate(t, f, "Mara")
	if _, err := NewPortraitService(f.st).Set(f.ctx, c.ID, pngDataURL(t, 40, 80)); err != nil {
		t.Fatal(err)
	}
	f.model.setVision(true)
	f.model.picks = []string{`{"name":"Mara","description":"Who: Mara, a sailor.\nLook: tarred hands.","personality":"Grumpy.",` +
		`"core":"a sailor; grumpy","strengths":[],"weaknesses":[],"examples":[],"outfit":"","inventory":[],"backstory":[],"bonds":[]}`}
	if _, err := f.chat.FleshOut(f.ctx, f.world.ID, c.ID, ""); err != nil {
		t.Fatal(err)
	}
	msgs := f.model.lastRequest()["messages"].([]any)
	parts, ok := msgs[len(msgs)-1].(map[string]any)["content"].([]any)
	if !ok || len(parts) != 2 || parts[1].(map[string]any)["type"] != "image_url" {
		t.Errorf("no picture with the call: %v", msgs[len(msgs)-1])
	}
}

func TestCheckExpressionsWarnsOnly(t *testing.T) {
	f := newChatFixture(t)
	c := mustCreate(t, f, "Rhea")
	if err := f.st.SetCharacterAppearance(f.ctx, c.ID, "1girl, white hair, violet eyes"); err != nil {
		t.Fatal(err)
	}
	ps := NewPortraitService(f.st)
	for _, l := range []string{"joy", "anger"} {
		if _, err := ps.SetExpression(f.ctx, c.ID, l, pngDataURL(t, 40, 80)); err != nil {
			t.Fatal(err)
		}
	}
	f.model.setVision(true)
	f.model.picks = []string{`{"look_ok": true, "expression_ok": true, "notes": []}`,
		`{"look_ok": false, "expression_ok": true, "notes": ["hair: brown here, white in the look"]}`}
	got, err := f.chat.CheckExpressions(f.ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	bad := 0
	for _, g := range got {
		if !g.LookOK || !g.ExpressionOK {
			bad++
			if len(g.Notes) != 1 {
				t.Errorf("notes %+v", g)
			}
		}
	}
	if bad != 1 {
		t.Errorf("%d flagged, want 1: %+v", bad, got)
	}
}
