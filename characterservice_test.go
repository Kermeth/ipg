package main

import (
	"context"
	"path/filepath"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

func newCharacterService(t *testing.T) (*CharacterService, *store.Store, context.Context) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return NewCharacterService(st, NewSettingsService(st), newModelQueues()), st, context.Background()
}

// The gap this service exists to close: before it, the only add-trait path in the app
// hardcoded the player character, so an NPC could pick up tags from play and never from an
// author.
func TestNPCsCanBeGivenTraits(t *testing.T) {
	s, st, ctx := newCharacterService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	npc, err := st.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}

	tags, err := s.AddTrait(ctx, TraitInput{
		CampaignID: c.ID, CharacterID: npc.ID, Slug: "forge-born", Polarity: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 || tags[0].Slug != "forge-born" {
		t.Fatalf("tags = %+v", tags)
	}
	if tags[0].Scope != rules.ScopePermanent {
		t.Errorf("scope = %q, want permanent", tags[0].Scope)
	}

	tags, err = s.RemoveTrait(ctx, c.ID, npc.ID, "forge-born")
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 0 {
		t.Errorf("tags after removal = %+v", tags)
	}
}

// The catalog decides what a known trait means, and refuses one that is really a condition.
func TestTheCatalogOverrulesTheAuthor(t *testing.T) {
	s, st, ctx := newCharacterService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "C", CharacterName: "Trancos", NarrativeLang: "es",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Proposed as a benefit; cowardice is not one, whoever typed it.
	tags, err := s.AddTrait(ctx, TraitInput{
		CampaignID: c.ID, CharacterID: pc.ID, Slug: "Cowardly", Polarity: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if tags[0].Polarity != -1 {
		t.Errorf("polarity = %d, want -1", tags[0].Polarity)
	}
	if tags[0].Label != "cobarde" {
		t.Errorf("label = %q, want the campaign's language", tags[0].Label)
	}

	// A wound is what happened to someone an hour ago. Accepted as a trait it could never be
	// healed, so it is refused with a code the UI can explain.
	_, err = s.AddTrait(ctx, TraitInput{
		CampaignID: c.ID, CharacterID: pc.ID, Slug: "wounded", Polarity: -1,
	})
	if apperr.CodeOf(err) != apperr.CodeNotATrait {
		t.Errorf("adding a condition as a trait = %v, want ERR_NOT_A_TRAIT", err)
	}

	// An invented trait needs a polarity, since nothing else knows one.
	_, err = s.AddTrait(ctx, TraitInput{
		CampaignID: c.ID, CharacterID: pc.ID, Slug: "brooding", Polarity: 0,
	})
	if apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("polarity 0 = %v, want ERR_INVALID_INPUT", err)
	}
}

// Accepting a batch of proposals is one decision, so it is one call — and re-running it is
// harmless, because AddTag is a no-op for a slug already active on the owner.
func TestAddTraitsIsABatchAndIsIdempotent(t *testing.T) {
	s, st, ctx := newCharacterService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	batch := []TraitInput{
		{CampaignID: c.ID, CharacterID: pc.ID, Slug: "sword-trained"},
		{CampaignID: c.ID, CharacterID: pc.ID, Slug: "one-eyed"},
		{CampaignID: c.ID, CharacterID: pc.ID, Slug: "forge-born", Polarity: 1},
	}
	tags, err := s.AddTraits(ctx, batch)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 3 {
		t.Fatalf("tags = %d, want 3", len(tags))
	}
	again, err := s.AddTraits(ctx, batch)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 3 {
		t.Errorf("re-running the batch produced %d tags", len(again))
	}

	// A batch is one character's decision; mixing them would apply half of it elsewhere.
	npc, _ := st.CreateNPC(ctx, c.ID, "Torvin", "", "")
	_, err = s.AddTraits(ctx, []TraitInput{
		{CampaignID: c.ID, CharacterID: pc.ID, Slug: "quick"},
		{CampaignID: c.ID, CharacterID: npc.ID, Slug: "strong"},
	})
	if err == nil {
		t.Error("a batch spanning two characters was accepted")
	}
	if _, err := s.AddTraits(ctx, nil); err == nil {
		t.Error("an empty batch was accepted")
	}
}

// Every trait used to be dated turn 0, which made one acquired mid-campaign indistinguishable
// from one written at creation.
func TestTraitsAreDatedWhenTheyWereAdded(t *testing.T) {
	s, st, ctx := newCharacterService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	scene, _ := st.CurrentScene(ctx, c.ID)
	for i := 0; i < 3; i++ {
		if _, err := st.AppendTurn(ctx, store.TurnDraft{CampaignID: c.ID, SceneID: scene.ID, Role: store.RolePlayer, Content: "I walk on."}); err != nil {
			t.Fatal(err)
		}
	}
	tags, err := s.AddTrait(ctx, TraitInput{
		CampaignID: c.ID, CharacterID: pc.ID, Slug: "hunted-by-the-guild", Polarity: -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if tags[0].CreatedTurn != 3 {
		t.Errorf("CreatedTurn = %d, want 3", tags[0].CreatedTurn)
	}
}

func TestCardCRUDAndCampaignOwnership(t *testing.T) {
	s, st, ctx := newCharacterService(t)
	a, pcA, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "A", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "B", CharacterName: "Other"})
	if err != nil {
		t.Fatal(err)
	}

	want := store.Card{Manner: "Watches the door.", Beliefs: "A debt sworn is a debt owed."}
	if err := s.SaveCard(ctx, a.ID, pcA.ID, want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Card(ctx, a.ID, pcA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("card = %+v", got)
	}

	// The store's character writes are keyed on id alone, so the campaign check is the only
	// thing between a stray id and someone else's character.
	if _, err := s.Card(ctx, b.ID, pcA.ID); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("reading across campaigns = %v, want ERR_NOT_FOUND", err)
	}
	if err := s.SaveCard(ctx, b.ID, pcA.ID, store.Card{}); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("writing across campaigns = %v, want ERR_NOT_FOUND", err)
	}
	if _, err := s.AddTrait(ctx, TraitInput{
		CampaignID: b.ID, CharacterID: pcA.ID, Slug: "quick",
	}); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("adding a trait across campaigns = %v, want ERR_NOT_FOUND", err)
	}
	if _, err := s.Card(ctx, a.ID, ""); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("empty character id = %v", err)
	}

	// And the card the campaign kept is untouched by any of that.
	if got, _ := s.Card(ctx, a.ID, pcA.ID); got != want {
		t.Errorf("card was disturbed: %+v", got)
	}
}

// Saving a character through the existing form must not touch their card. This is the
// scenario that kept the card off store.Character in the first place.
func TestSavingACharacterLeavesTheCardAlone(t *testing.T) {
	s, st, ctx := newCharacterService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	card := store.Card{Beliefs: "A debt sworn is a debt owed."}
	if err := s.SaveCard(ctx, c.ID, pc.ID, card); err != nil {
		t.Fatal(err)
	}

	// Exactly what castservice and the sheet do: a partial struct literal.
	if err := st.UpdateCharacter(ctx, store.Character{
		ID: pc.ID, Name: "Trancos", Persona: "A ranger with a debt.", Voice: "Terse.",
	}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Card(ctx, c.ID, pc.ID); got != card {
		t.Errorf("saving the character blanked the card: %+v", got)
	}
}
