package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/store"
)

// The notes a campaign was created from are kept, and that is what stops the new-campaign form
// being a one-shot.
//
// `world_notes` is what the loremaster and the cartographer read; the player character's own
// `notes` column is what the composer reads. Without this, an author who described their world
// on the create form would open the World tab to an empty notes box and be asked to type the
// same paragraphs a second time — with the first copy visible on screen in the brief, which is
// worse than never having offered the box.
func TestCreatingACampaignKeepsTheNotesItWasWrittenFrom(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := NewCampaignService(st, NewSettingsService(st), newModelQueues())
	sheet, err := svc.Create(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Kess",
		Brief:          "The capital rots outward.",
		WorldNotes:     "The crown stopped paying the levy two winters ago.",
		CharacterNotes: "A sellsword working off her brother's debt.",
	})
	if err != nil {
		t.Fatal(err)
	}

	world, err := st.WorldNotes(ctx, sheet.Campaign.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(world, "stopped paying the levy") {
		t.Errorf("the world notes were not kept: %q", world)
	}

	// Read through store.Notes, not store.Card: notes are deliberately NOT a card field, so
	// that Card.Empty() and (*Card).Fields() cannot carry them into a prompt during play.
	notes, err := st.Notes(ctx, sheet.Character.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(notes, "brother's debt") {
		t.Errorf("the character notes were not kept: %q", notes)
	}
}

// A campaign created without notes is exactly what it was before this existed. The whole
// feature is optional: every field it fills can be typed, and an author who types them must not
// end up with empty rows written on their behalf.
func TestCreatingACampaignWithoutNotesWritesNone(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := NewCampaignService(st, NewSettingsService(st), newModelQueues())
	sheet, err := svc.Create(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	if world, _ := st.WorldNotes(ctx, sheet.Campaign.ID); world != "" {
		t.Errorf("world notes appeared from nowhere: %q", world)
	}
	if notes, _ := st.Notes(ctx, sheet.Character.ID); notes != "" {
		t.Errorf("character notes appeared from nowhere: %q", notes)
	}
}

// An empty form is refused before any model is asked, and with no model configured the refusal
// is a STATE rather than an exception — the create form has to render either way, and every
// field this button fills can be typed by hand.
func TestDraftingRefusesAnEmptyFormAndReportsAMissingModel(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := NewCampaignService(st, NewSettingsService(st), newModelQueues())

	if _, err := svc.Draft(ctx, DraftInput{NarrativeLang: "en"}); err == nil {
		t.Error("an empty form was sent to the model")
	}
	// Notes but no endpoint: a code the form renders, not an exception it has to catch.
	got, err := svc.Draft(ctx, DraftInput{NarrativeLang: "en", WorldNotes: "A rotting kingdom."})
	if err != nil {
		t.Fatalf("a missing model was raised as an error: %v", err)
	}
	if got.ErrorCode == "" {
		t.Error("a missing model was reported as success")
	}
	if got.Name != "" || got.Brief != "" {
		t.Errorf("fields came back with no model behind them: %+v", got)
	}
}

// An unsupported narrative language is refused here as it is on Create, rather than reaching an
// agent that would silently narrate in English.
func TestDraftingRefusesAnUnknownLanguage(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := NewCampaignService(st, NewSettingsService(st), newModelQueues())
	if _, err := svc.Draft(ctx, DraftInput{NarrativeLang: "fr", WorldNotes: "A rotting kingdom."}); err == nil {
		t.Error("an unsupported language was accepted")
	}
}
