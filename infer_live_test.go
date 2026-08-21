package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/rules"
	"ipg/internal/store"
)

// The whole authoring path against a live model: write a card, read it, accept part of the
// reading, and confirm what landed is what was ticked and nothing else.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveInfer -v
func TestLiveInferThenAccept(t *testing.T) {
	url := os.Getenv("IPG_KOBOLD_URL")
	if url == "" {
		t.Skip("IPG_KOBOLD_URL not set")
	}
	ctx := context.Background()

	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetSetting(ctx, "kobold.endpoint", url); err != nil {
		t.Fatal(err)
	}
	settings := NewSettingsService(st)
	if err := settings.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	characters := NewCharacterService(st, settings, newModelQueues())

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Trancos",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}
	npc, err := st.CreateNPC(ctx, c.ID, "Torvin", "A greying smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}

	card := store.Card{
		Appearance: "Thick through the shoulders, two fingers short on the left hand.",
		Manner:     "Keeps working while you talk. Will not meet your eye until he has decided about you.",
		Background: "Third generation at the Hollow Forge, forty years at the anvil. Lost it to the guild over a debt he never signed for.",
		// The ambition is STATED, not implied. Measured: with only "lost it to the guild over a
		// debt", the reader returned no goal about half the time — and it was right to. The card
		// says what happened to him, never what he wants about it, and the prompt forbids
		// inventing an ambition for a character who has none written. A card that states none is
		// covered by Aria in reader_live_test.go; this one tests the other half.
		Beliefs: "A debt is a debt. Steel does not lie. The guild are thieves with paperwork. " +
			"He will have the Hollow Forge back before he dies.",
		Fears:         "That his son takes the guild's coin.",
		Relationships: "Mira, his daughter, estranged and writing anyway.",
		Secrets:       "He forged the blade that killed the old duke.",
		Speech:        `"Empty pockets don't pay for steel."`,
	}
	if err := characters.SaveCard(ctx, c.ID, npc.ID, card); err != nil {
		t.Fatal(err)
	}

	got, err := characters.Infer(ctx, InferInput{
		CampaignID: c.ID, CharacterID: npc.ID, Name: npc.Name, Kind: store.KindNPC, Card: card,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ErrorCode != "" {
		t.Fatalf("infer reported %s", got.ErrorCode)
	}
	t.Logf("long: %q  short: %q", got.LongTermGoal, got.ShortTermGoal)
	for _, p := range got.Traits {
		t.Logf("  %+d %-18s known=%v existing=%v  %s", p.Polarity, p.Slug, p.Known, p.Existing, p.Why)
	}
	if len(got.Traits) == 0 {
		t.Fatal("a full card produced no proposals")
	}
	// Asserted across both readings below rather than here: the claim is that a card like this
	// yields a goal, not that it yields one on every single call at temperature 0.2. One run of
	// the full suite had this fail alone while everything around it passed.

	// Accept the first proposal only. The point of proposing is that the rest does not land.
	first := got.Traits[0]
	result, err := characters.Accept(ctx, AcceptInput{
		CampaignID: c.ID, CharacterID: npc.ID,
		Traits:      []TraitProposal{first},
		SetLongTerm: true, LongTermGoal: got.LongTermGoal,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Tags) != 1 || result.Tags[0].Slug != first.Slug {
		t.Fatalf("tags = %+v, want only %q", result.Tags, first.Slug)
	}
	// Whatever landed must be a real trait the engine will honour.
	if result.Tags[0].Scope != rules.ScopePermanent || !result.Tags[0].Valid() {
		t.Errorf("accepted tag is not a usable trait: %+v", result.Tags[0])
	}
	if result.State.LongTermGoal != got.LongTermGoal {
		t.Errorf("goal = %q", result.State.LongTermGoal)
	}

	// And a second reading knows what it already gave him.
	again, err := characters.Infer(ctx, InferInput{
		CampaignID: c.ID, CharacterID: npc.ID, Name: npc.Name, Kind: store.KindNPC, Card: card,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range again.Traits {
		if p.Slug == first.Slug && !p.Existing {
			t.Errorf("%q was proposed again without being marked as already held", p.Slug)
		}
	}
	if again.CurrentLongTermGoal != got.LongTermGoal {
		t.Errorf("the panel would not show what it is about to replace: %q", again.CurrentLongTermGoal)
	}
	if got.LongTermGoal == "" && again.LongTermGoal == "" {
		t.Error("a card naming a lost forge and a debt produced no long-term goal in either reading")
	}

	// The card reaches the model as itself, not as a summary of itself.
	digest, err := NewCastService(st).View(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(digest.Members) != 1 {
		t.Fatalf("members = %d", len(digest.Members))
	}
	if !strings.Contains(digest.Members[0].Digest, "A debt is a debt") {
		t.Errorf("the card is not in the digest:\n%s", digest.Members[0].Digest)
	}
	t.Logf("digest %d tokens, %d omitted", digest.Members[0].DigestTokens, digest.Members[0].DigestOmitted)
}
