package store

import (
	"context"
	"testing"

	"ipg/internal/rules"
)

func sword(owner string) NewItem {
	return NewItem{
		OwnerID: owner, Name: "a plain sword", Kind: ItemGear,
		Qty: 1, Equipped: true, GrantsSlug: "armed", NeedsEquipped: true,
	}
}

// The bug the whole design exists to avoid, run against the real index and the real AddTag.
//
// idx_tags_active_unique allows one active `armed` per owner, and AddTag returns the existing
// row for a duplicate rather than erroring — so two swords writing tags would share one, and
// dropping the first would retire the tag the second was relying on. A wrong modifier on every
// roll afterwards with nothing in the data to show where it went.
func TestTwoSwordsDoNotFightOverOneTag(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	first, err := s.CreateItem(ctx, c.ID, sword(pc.ID))
	if err != nil {
		t.Fatal(err)
	}
	second := sword(pc.ID)
	second.Name = "a notched sword"
	if _, err := s.CreateItem(ctx, c.ID, second); err != nil {
		t.Fatal(err)
	}

	// Two rows, deliberately: they are two things and they are dropped separately.
	items, err := s.Items(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	// One tag, though: flat ±1 means a second copy would be wrong even if it were possible.
	granted, err := s.GrantedTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(granted) != 1 || granted[0].Slug != "armed" {
		t.Fatalf("granted = %+v", granted)
	}

	// And dropping the first leaves the second still arming them, which is the half that
	// would have broken if the tag had been written down.
	if err := s.DeleteItem(ctx, c.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	granted, err = s.GrantedTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(granted) != 1 || granted[0].Slug != "armed" {
		t.Errorf("dropping one sword disarmed a character holding another: %+v", granted)
	}

	// Nothing was ever written, which is what keeps the index out of it entirely.
	written, err := s.ActiveTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 0 {
		t.Errorf("an item wrote a tag: %+v", written)
	}
}

// A grant only counts while the thing is in hand, and `disarmed` is exactly the statement
// that it is not. Keyed on needs_equipped rather than a notion of "weapon", so a signet ring
// goes on helping when the sword is on the floor.
func TestBeingDisarmedSuppressesWhatYouHaveToHold(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	if _, err := s.CreateItem(ctx, c.ID, sword(pc.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateItem(ctx, c.ID, NewItem{
		OwnerID: pc.ID, Name: "a signet ring", Kind: ItemKeepsake, Qty: 1,
		GrantsSlug: "trusted",
	}); err != nil {
		t.Fatal(err)
	}

	disarmed, _ := rules.Canonical(DisarmedSlug)
	if _, err := s.AddTag(ctx, c.ID, rules.Tag{
		Slug: "disarmed", Polarity: disarmed.Polarity, Scope: disarmed.Scope, OwnerID: pc.ID,
	}); err != nil {
		t.Fatal(err)
	}

	granted, err := s.GrantedTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	slugs := map[string]bool{}
	for _, g := range granted {
		slugs[g.Slug] = true
	}
	if slugs["armed"] {
		t.Error("a disarmed character is still armed by the sword on the floor")
	}
	// The ring does not need holding, so being disarmed says nothing about it.
	if !slugs["trusted"] {
		t.Errorf("the signet ring stopped working when the sword was dropped: %+v", granted)
	}
}

// One row is a resource: the grant applies while there is any left, and the empty slug
// applies once there is not. No second concept, no second table.
func TestASupplyBecomesPressureWhenItRunsOut(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	rations, err := s.CreateItem(ctx, c.ID, NewItem{
		OwnerID: pc.ID, Name: "three days' rations", Kind: ItemSupply,
		Qty: 3, EmptySlug: "exhausted",
	})
	if err != nil {
		t.Fatal(err)
	}

	granted, _ := s.GrantedTags(ctx, c.ID, pc.ID)
	if len(granted) != 0 {
		t.Errorf("full rations granted something: %+v", granted)
	}

	rations.Qty = 0
	if err := s.UpdateItem(ctx, c.ID, rations); err != nil {
		t.Fatal(err)
	}
	granted, _ = s.GrantedTags(ctx, c.ID, pc.ID)
	if len(granted) != 1 || granted[0].Slug != "exhausted" || granted[0].Polarity != -1 {
		t.Errorf("running out granted %+v", granted)
	}

	// And a negative quantity is refused: a debt is a fact for the chronicler, not an item
	// with minus three in it.
	rations.Qty = -1
	if err := s.UpdateItem(ctx, c.ID, rations); err == nil {
		t.Error("a negative quantity was accepted")
	}
}

// A grant is a modifier on every roll for as long as the thing is carried. The catalog
// supplies its polarity, and an invented slug is not a grant at all.
func TestOnlyTheCatalogDecidesWhatAnItemIsWorth(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	item, err := s.CreateItem(ctx, c.ID, NewItem{
		OwnerID: pc.ID, Name: "a cursed blade", Kind: ItemGear, Qty: 1,
		Equipped: true, GrantsSlug: "sword-of-utter-doom", NeedsEquipped: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.GrantsSlug != "" || item.GrantsPolarity != 0 {
		t.Errorf("an invented grant was kept: %q/%d", item.GrantsSlug, item.GrantsPolarity)
	}

	// A known one keeps its catalog polarity whatever anybody wanted it to be.
	wounded, err := s.CreateItem(ctx, c.ID, NewItem{
		OwnerID: pc.ID, Name: "a barbed hook", Kind: ItemGear, Qty: 1, GrantsSlug: "wounded",
	})
	if err != nil {
		t.Fatal(err)
	}
	if wounded.GrantsPolarity != -1 {
		t.Errorf("polarity = %d, the catalog did not decide it", wounded.GrantsPolarity)
	}

	// Money buys things; it does not modify rolls. A purse that granted a tag would make
	// wealth a permanent bonus nobody reviewed.
	purse, err := s.CreateItem(ctx, c.ID, NewItem{
		OwnerID: pc.ID, Name: "forty marks", Kind: ItemMoney, Qty: 40, GrantsSlug: "trusted",
	})
	if err != nil {
		t.Fatal(err)
	}
	if purse.GrantsSlug != "" {
		t.Errorf("money granted %q", purse.GrantsSlug)
	}
}

// A wound somebody rolled for is a fact about them. An item must not overwrite it with a
// cheerier polarity just because the slugs match.
func TestAWrittenTagBeatsAGrantedOne(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	wounded, _ := rules.Canonical("wounded")
	if _, err := s.AddTag(ctx, c.ID, rules.Tag{
		Slug: "wounded", Polarity: wounded.Polarity, Scope: wounded.Scope, OwnerID: pc.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateItem(ctx, c.ID, NewItem{
		OwnerID: pc.ID, Name: "a barbed hook", Kind: ItemGear, Qty: 1, GrantsSlug: "wounded",
	}); err != nil {
		t.Fatal(err)
	}

	effective, err := s.EffectiveTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, tag := range effective {
		if tag.Slug == "wounded" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("`wounded` appears %d times in %+v", n, effective)
	}
}

// The three callers that want the whole cast at once must get the same answer as the
// per-owner path, or the rail, the target list and the dice would disagree.
func TestTheWholeCastComposesTheSameWayOneOwnerDoes(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	npc, err := s.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateItem(ctx, c.ID, sword(pc.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateItem(ctx, c.ID, NewItem{
		OwnerID: npc.ID, Name: "a leather coat", Kind: ItemGear, Qty: 1,
		Equipped: true, GrantsSlug: "in-cover", NeedsEquipped: true,
	}); err != nil {
		t.Fatal(err)
	}

	all, err := s.AllEffectiveTags(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{pc.ID, npc.ID} {
		one, err := s.EffectiveTags(ctx, c.ID, owner)
		if err != nil {
			t.Fatal(err)
		}
		if len(all[owner]) != len(one) {
			t.Errorf("owner %s: whole-cast %+v, per-owner %+v", owner, all[owner], one)
		}
	}
	if len(all[npc.ID]) != 1 || all[npc.ID][0].Slug != "in-cover" {
		t.Errorf("the smith's coat did not reach the target list: %+v", all[npc.ID])
	}
}

// Nothing an item grants is ever written, so nothing an item grants is ever expired. A tag on
// a character is retired at a boundary; a grant simply stops existing when the thing is gone.
func TestGrantsAreNeverTouchedByExpiry(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	if _, err := s.CreateItem(ctx, c.ID, sword(pc.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ExpireBoundary(ctx, c.ID, rules.BoundaryScene, 4); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ExpireExchange(ctx, c.ID, 5); err != nil {
		t.Fatal(err)
	}

	granted, err := s.GrantedTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(granted) != 1 {
		t.Errorf("a scene ending took the sword away: %+v", granted)
	}
}
