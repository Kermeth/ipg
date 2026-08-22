package main

import (
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

// An item is only worth having if it changes a roll, and the only way it does that is by
// reaching the participants the engine is handed. This is the wiring test for the five call
// sites that switched from ActiveTags to EffectiveTags.
func TestGearReachesTheDiceWithoutBeingWrittenDown(t *testing.T) {
	play, st, ctx := newSessionService(t)
	items := NewItemService(st)

	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := items.Save(ctx, ItemInput{
		CampaignID: c.ID, OwnerID: pc.ID, Name: "a plain sword", Kind: store.ItemGear,
		Qty: 1, Equipped: true, GrantsSlug: "armed", NeedsEquipped: true,
	}); err != nil {
		t.Fatal(err)
	}

	// buildInput is what the Narrator sees, and it must see the sword.
	tc, err := play.buildInput(ctx, c.ID, "I draw and step in.")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tag := range tc.In.Tags {
		if tag.Slug == "armed" {
			found = true
		}
	}
	if !found {
		t.Errorf("the Narrator was not told the character is armed: %+v", tc.In.Tags)
	}

	// And nothing was written, so the unique index was never approached and there is no tag
	// for a scene ending to retire.
	written, err := st.ActiveTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 0 {
		t.Errorf("an item wrote a tag: %+v", written)
	}
}

// A grant is a modifier on every roll for as long as the thing is carried, so the catalog
// decides its strength — not whoever typed the row, and not a model.
func TestAnItemCannotInventWhatItIsWorth(t *testing.T) {
	_, st, ctx := newSessionService(t)
	items := NewItemService(st)

	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	item, err := items.Save(ctx, ItemInput{
		CampaignID: c.ID, OwnerID: pc.ID, Name: "the blade of a thousand truths",
		Kind: store.ItemGear, Qty: 1, GrantsSlug: "unstoppable",
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.GrantsSlug != "" {
		t.Errorf("an invented grant survived: %q", item.GrantsSlug)
	}

	// An item IS a description, so the name validator is ProposedItemName and not
	// ProposedName — "a rusted iron key" has to be allowed through.
	if _, err := items.Save(ctx, ItemInput{
		CampaignID: c.ID, OwnerID: pc.ID, Name: "a rusted iron key", Kind: store.ItemGear, Qty: 1,
	}); err != nil {
		t.Errorf("a perfectly good item name was refused: %v", err)
	}
	for _, bad := range []string{"", "the item", "  ", "a key, or maybe a lockpick"} {
		if _, err := items.Save(ctx, ItemInput{
			CampaignID: c.ID, OwnerID: pc.ID, Name: bad, Kind: store.ItemGear, Qty: 1,
		}); apperr.CodeOf(err) != apperr.CodeInvalidInput {
			t.Errorf("Save(%q) returned %v", bad, err)
		}
	}
}

// Spending is how a supply becomes pressure, and the floor at zero is what keeps a debt from
// being modelled as an item with minus three in it.
func TestSpendingASupplyStopsAtNothing(t *testing.T) {
	_, st, ctx := newSessionService(t)
	items := NewItemService(st)

	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	rations, err := items.Save(ctx, ItemInput{
		CampaignID: c.ID, OwnerID: pc.ID, Name: "two days' rations",
		Kind: store.ItemSupply, Qty: 2, EmptySlug: "exhausted",
	})
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 5; i++ {
		if _, err := items.Spend(ctx, c.ID, rations.ID, -1); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.Item(ctx, c.ID, rations.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Qty != 0 {
		t.Errorf("qty = %d, want 0", got.Qty)
	}

	// Empty, so the row is now pressure rather than a resource.
	effective, err := st.EffectiveTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(effective) != 1 || effective[0].Slug != "exhausted" {
		t.Errorf("running out gave %+v", effective)
	}
}
