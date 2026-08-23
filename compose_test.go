package main

import (
	"strings"
	"testing"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/store"
)

// Notes with nothing in them are a programmer error on the frontend's part — the button is
// disabled — so they come back as an exception rather than as a renderable state.
func TestComposeRefusesEmptyNotes(t *testing.T) {
	s, st, ctx := newCharacterService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}

	for _, notes := range []string{"", "   \n\t "} {
		_, err := s.Compose(ctx, ComposeInput{CampaignID: c.ID, Notes: notes})
		if apperr.CodeOf(err) != apperr.CodeInvalidInput {
			t.Errorf("Compose(%q) = %v, want ERR_INVALID_INPUT", notes, err)
		}
	}
}

// An unreachable model is a state the editor renders inline, not a red exception. Checked
// before the queue is touched, so it also proves composing does not require a saved character.
func TestComposeReportsNoModelAsData(t *testing.T) {
	s, st, ctx := newCharacterService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}

	got, err := s.Compose(ctx, ComposeInput{
		CampaignID: c.ID,
		Notes:      "A blacksmith who lost his forge to a debt.",
		// No CharacterID: composing a brand-new NPC is the commonest use of this.
	})
	if err != nil {
		t.Fatalf("Compose returned an exception for a missing model: %v", err)
	}
	if got.ErrorCode != apperr.CodeNoModel {
		t.Errorf("errorCode = %q, want %q", got.ErrorCode, apperr.CodeNoModel)
	}
}

// A character from another campaign must not be composable, for the reason owned() exists: the
// store's character writes are keyed on id alone.
func TestComposeRefusesAnotherCampaignsCharacter(t *testing.T) {
	s, st, ctx := newCharacterService(t)
	a, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "A", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	b, bpc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "B", CharacterName: "Sera"})
	if err != nil {
		t.Fatal(err)
	}
	_ = b

	_, err = s.Compose(ctx, ComposeInput{
		CampaignID: a.ID, CharacterID: bpc.ID, Notes: "A smith.",
	})
	if apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("Compose across campaigns = %v, want ERR_NOT_FOUND", err)
	}
}

// The notes are the composer's whole input and are bounded on the way in, not only in the UI.
func TestComposeTrimsOversizedNotes(t *testing.T) {
	long := strings.Repeat("ñ", store.MaxNotes+500)
	if n := len([]rune(store.TrimNotes(long))); n != store.MaxNotes {
		t.Errorf("TrimNotes kept %d runes, want %d", n, store.MaxNotes)
	}
	if strings.ContainsRune(store.TrimNotes(long), '�') {
		t.Error("notes were cut mid-rune on the way to the model")
	}
}

// Notes are stored beside the card and never inside it, so nothing that renders a card for a
// prompt can reach them. This is the guarantee migration 017 is written around.
func TestNotesRoundTripThroughTheService(t *testing.T) {
	s, st, ctx := newCharacterService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SaveNotes(ctx, c.ID, pc.ID, "Blacksmith. Owes the Ashen Circle."); err != nil {
		t.Fatal(err)
	}
	got, err := s.Notes(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != "Blacksmith. Owes the Ashen Circle." {
		t.Errorf("notes = %q", got)
	}

	// The card is untouched, so the reader still sees an empty description and Infer still
	// refuses rather than reading the notes by accident.
	card, err := s.Card(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !card.Empty() {
		t.Errorf("notes leaked into the card: %+v", card)
	}
	if _, err := s.Infer(ctx, InferInput{CampaignID: c.ID, CharacterID: pc.ID, Card: card}); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("Infer over a notes-only character = %v, want ERR_INVALID_INPUT", err)
	}
}

func TestNotesRefuseAnotherCampaignsCharacter(t *testing.T) {
	s, st, ctx := newCharacterService(t)
	a, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "A", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	_, bpc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "B", CharacterName: "Sera"})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SaveNotes(ctx, a.ID, bpc.ID, "x"); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("SaveNotes across campaigns = %v, want ERR_NOT_FOUND", err)
	}
	if _, err := s.Notes(ctx, a.ID, bpc.ID); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("Notes across campaigns = %v, want ERR_NOT_FOUND", err)
	}
}

// composedCard is what the reader pass is run over, and what the review panel proposes. It
// must carry exactly the eight card fields and nothing else — a name in a card field would be
// filed into the wrong column and then read to the Narrator every turn.
func TestComposedCardTakesOnlyTheEightFields(t *testing.T) {
	got := composedCard(agents.Composition{
		Name:          "Torvin",
		Persona:       "A blacksmith.",
		Voice:         "Low and slow.",
		Appearance:    "  Broad and soot-stained.  ",
		Manner:        "Terse.",
		Background:    "Lost the Hollow Forge.",
		Beliefs:       "A debt paid is a debt closed.",
		Fears:         "Open flame.",
		Relationships: "Owes the Ashen Circle.",
		Secrets:       "Skimming the repayments.",
		Speech:        "Say it plain.",
	})

	if got.Appearance != "Broad and soot-stained." {
		t.Errorf("appearance = %q, want it trimmed", got.Appearance)
	}
	for i, f := range (&got).Fields() {
		if strings.TrimSpace(*f) == "" {
			t.Errorf("card field %d was dropped", i)
		}
		if strings.Contains(*f, "Torvin") || strings.Contains(*f, "Low and slow") {
			t.Errorf("field %d picked up something that is not a card field: %q", i, *f)
		}
	}
}

// Over the field cap, a value is trimmed rather than refused and the author is told which one
// — silently losing the end of somebody's paragraph is worse than saying so. Import already
// makes this promise; Compose makes the same one.
func TestComposedCardTrimsToTheFieldCap(t *testing.T) {
	long := strings.Repeat("a", store.MaxCardField+100)
	got := composedCard(agents.Composition{Background: long})
	if n := len([]rune(got.Background)); n != store.MaxCardField {
		t.Errorf("background kept %d runes, want %d", n, store.MaxCardField)
	}
}

func TestFirstNonEmpty(t *testing.T) {
	if got := firstNonEmpty("", "  ", " Torvin "); got != "Torvin" {
		t.Errorf("firstNonEmpty = %q", got)
	}
	if got := firstNonEmpty("", ""); got != "" {
		t.Errorf("firstNonEmpty over nothing = %q", got)
	}
}

// The eight keys the review panel writes back into must match store.Card's column order, or a
// ticked "Fears" row would land in Relationships.
func TestComposeFieldKeysMatchTheCardColumns(t *testing.T) {
	var card store.Card
	if len(composeFieldKeys) != len((&card).Fields()) {
		t.Fatalf("composeFieldKeys has %d entries, the card has %d fields",
			len(composeFieldKeys), len((&card).Fields()))
	}
	want := []string{
		"appearance", "manner", "background", "beliefs",
		"fears", "relationships", "secrets", "speech",
	}
	for i, k := range want {
		if composeFieldKeys[i] != k {
			t.Errorf("composeFieldKeys[%d] = %q, want %q", i, composeFieldKeys[i], k)
		}
	}
	// cardFieldNames says the same thing for Import; the two must not drift.
	for i := range want {
		if cardFieldNames[i] != composeFieldKeys[i] {
			t.Errorf("Import and Compose disagree about field %d: %q vs %q",
				i, cardFieldNames[i], composeFieldKeys[i])
		}
	}
}
