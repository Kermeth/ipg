package store

import (
	"context"
	"testing"

	"ipg/internal/rules"
)

func sword(owner string) NewItem {
	return NewItem{
		OwnerID: owner, Name: "a plain sword", Kind: ItemGear,
		Qty: 1, Equipped: true, GrantsSlug: "armed", NeedsEquipped: true, Held: true,
	}
}

// Mail: worn rather than held, which is the whole of the difference. NeedsEquipped is on
// because it only counts while it is on you, and Held is off because it is not in your hands.
func mail(owner string) NewItem {
	return NewItem{
		OwnerID: owner, Name: "a mail shirt", Kind: ItemGear,
		Qty: 1, Equipped: true, GrantsSlug: "armoured", NeedsEquipped: true, Held: false,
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
	if err := s.DeleteItem(ctx, c.ID, first.ID, 1); err != nil {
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

// The reason `held` had to be split off `needs_equipped` in migration 022.
//
// Armour has to be WORN to count, so NeedsEquipped is on — and while the disarmed test was
// keyed on that flag, knocking somebody's blade out of their hand took their mail off with it.
// One flag was answering two questions, and for a sword the two answers happen to agree.
//
// Both reads are checked because they are two independent implementations of the same rule:
// GrantedTags asks per owner, AllEffectiveTags composes the whole cast in two queries, and a
// fix applied to one of them is a rail and a prompt disagreeing about what somebody is wearing.
func TestBeingDisarmedDoesNotStripYourArmour(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	if _, err := s.CreateItem(ctx, c.ID, sword(pc.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateItem(ctx, c.ID, mail(pc.ID)); err != nil {
		t.Fatal(err)
	}

	disarmed, _ := rules.Canonical(DisarmedSlug)
	if _, err := s.AddTag(ctx, c.ID, rules.Tag{
		Slug: DisarmedSlug, Polarity: disarmed.Polarity, Scope: disarmed.Scope, OwnerID: pc.ID,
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
	if !slugs["armoured"] {
		t.Errorf("losing hold of a blade took the mail shirt off too: %+v", granted)
	}

	byOwner, err := s.AllEffectiveTags(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	effective := map[string]bool{}
	for _, tag := range byOwner[pc.ID] {
		effective[tag.Slug] = true
	}
	if effective["armed"] {
		t.Error("AllEffectiveTags still arms a disarmed character")
	}
	if !effective["armoured"] {
		t.Errorf("AllEffectiveTags disagrees with GrantedTags about the mail: %+v", byOwner[pc.ID])
	}
}

// setState is the store-level half of ItemService.SetState: a state is an ordinary tag whose
// owner is the ITEM.
func setState(t *testing.T, s *Store, campaignID, itemID, slug string) {
	t.Helper()
	tag, ok := rules.NormalizeItemState(rules.Tag{Slug: slug, OwnerID: itemID}, "en")
	if !ok {
		t.Fatalf("%q is not an item state", slug)
	}
	if _, err := s.AddTag(context.Background(), campaignID, tag); err != nil {
		t.Fatal(err)
	}
}

// A suppressing state stops the thing working, and it does so through the branch qty == 0
// already took — so this is one rule reused rather than a new path to the dice.
//
// Both reads again, for the reason the disarmed test checks both: GrantedTags queries per
// owner and AllEffectiveTags composes the campaign, and the two must not be able to disagree
// about whether somebody is armed.
func TestABrokenItemGrantsNothing(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	blade, err := s.CreateItem(ctx, c.ID, sword(pc.ID))
	if err != nil {
		t.Fatal(err)
	}
	granted, err := s.GrantedTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(granted) != 1 || granted[0].Slug != "armed" {
		t.Fatalf("an intact sword did not arm anybody: %+v", granted)
	}

	setState(t, s, c.ID, blade.ID, "broken")

	granted, err = s.GrantedTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(granted) != 0 {
		t.Errorf("a broken sword is still arming its owner: %+v", granted)
	}
	byOwner, err := s.AllEffectiveTags(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range byOwner[pc.ID] {
		if tag.Slug == "armed" {
			t.Errorf("AllEffectiveTags disagrees about the broken sword: %+v", byOwner[pc.ID])
		}
	}
}

// The other half of the flag, and the reason it is a flag rather than every state suppressing.
// A coat can be dirty and still be a coat. `dirty` and `filthy` are one axis at two
// intensities, which is what makes the catalog's judgement legible rather than arbitrary.
func TestANonSuppressingStateLeavesTheGrantAlone(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	coat, err := s.CreateItem(ctx, c.ID, NewItem{
		OwnerID: pc.ID, Name: "a good wool coat", Kind: ItemGear, Qty: 1,
		Equipped: true, GrantsSlug: "well-dressed", NeedsEquipped: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	setState(t, s, c.ID, coat.ID, "dirty")

	granted, err := s.GrantedTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(granted) != 1 || granted[0].Slug != "well-dressed" {
		t.Fatalf("a dirty coat stopped being a coat: %+v", granted)
	}

	// And the intensity above it does suppress, which is the pair the catalog is built around.
	setState(t, s, c.ID, coat.ID, "filthy")
	granted, err = s.GrantedTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(granted) != 0 {
		t.Errorf("a filthy coat still counts as well dressed: %+v", granted)
	}
}

// The index argument from migration 013, now running in the other direction.
//
// idx_tags_active_unique is per OWNER, and a state's owner is the item — so two daggers are
// two owners and breaking one says nothing about the other. Had states been written onto the
// carrier instead, one `broken` would have covered everything they were holding.
func TestTwoSwordsBreakIndependently(t *testing.T) {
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

	setState(t, s, c.ID, first.ID, "broken")

	granted, err := s.GrantedTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(granted) != 1 || granted[0].Slug != "armed" {
		t.Errorf("breaking one sword disarmed a character holding another: %+v", granted)
	}
	// And nothing landed on the person: a state is a fact about a thing.
	written, err := s.ActiveTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 0 {
		t.Errorf("breaking a sword wrote a tag onto its owner: %+v", written)
	}
}

// A state is a real row owned by an id that stops existing, unlike a grant, which is derived
// and needs no cleaning up. Retired rather than deleted: `removed_turn` is how this schema says
// something stopped being true.
func TestDroppingAnItemRetiresItsStates(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	blade, err := s.CreateItem(ctx, c.ID, sword(pc.ID))
	if err != nil {
		t.Fatal(err)
	}
	setState(t, s, c.ID, blade.ID, "broken")
	if states, err := s.ItemStates(ctx, c.ID, blade.ID); err != nil || len(states) != 1 {
		t.Fatalf("states = %+v, err = %v", states, err)
	}

	if err := s.DeleteItem(ctx, c.ID, blade.ID, 7); err != nil {
		t.Fatal(err)
	}
	states, err := s.ItemStates(ctx, c.ID, blade.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 0 {
		t.Errorf("dropping a broken sword left its states behind: %+v", states)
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
