package app

import (
	"context"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// ItemEntry is one thing somebody is carrying, with what has happened to it.
//
// Assembled here rather than shipped as two lists the screen has to join, exactly as
// PlaceEntry carries a room's conditions beside the room.
type ItemEntry struct {
	store.Item
	// States are the tags on this item — broken, filthy, bloodstained — all campaign-scoped
	// by catalog rule. A SUPPRESSING one is why an item with a grant may be granting nothing.
	States []rules.Tag `json:"states"`
}

// InventoryView is what one character's gear panel renders.
type InventoryView struct {
	Items []ItemEntry `json:"items"`
	// Granted is what those items are currently giving their owner — derived, never stored,
	// and shown as its own list rather than mixed into the sheet's conditions. A granted tag
	// cannot be cleared on its own: the way to lose it is to drop the thing.
	Granted []rules.Tag `json:"granted"`
	// Kinds and Grants come from Go so the UI keeps no copy of either vocabulary.
	Kinds []string `json:"kinds"`
	// States is the ITEM catalog: what may have happened to a thing. A fourth vocabulary,
	// disjoint from the other three, and the only one whose entries can stop a grant — see
	// internal/rules/item.go. Suppressing entries are flagged so the panel can say which of
	// them silences the thing rather than merely marking it.
	States []StateOption `json:"states"`
	// Grants is the CONDITION catalog, with each entry's polarity and its label in the
	// campaign's language.
	//
	// A grant may only be something the catalog already knows: a modifier applies to every
	// roll for as long as the thing is carried, and an invented one is a difficulty nobody
	// agreed on that never expires. The labels travel with it rather than being duplicated
	// into the i18n catalogs, because the tag catalog is the authority on what a condition is
	// called and two copies of that would eventually disagree.
	Grants []GrantOption `json:"grants"`
}

// GrantOption is one thing an item may give its owner.
type GrantOption struct {
	Slug     string `json:"slug"`
	Label    string `json:"label"`
	Polarity int    `json:"polarity"`
}

// StateOption is one thing that may have happened to an item.
//
// No polarity, because every entry in that catalog is negative — what an item DOES is its
// grant, and what has happened to it is a state. Suppresses is the whole mechanical surface:
// a state that carries it stops the item granting, and one that does not is prose.
type StateOption struct {
	Slug       string `json:"slug"`
	Label      string `json:"label"`
	Suppresses bool   `json:"suppresses"`
}

// ItemInput creates or edits an item.
//
// No polarity field anywhere. The catalog supplies it from the slug, exactly as it does for a
// condition a model proposes — a grant whose strength was typed in by whoever added the row
// is the difficulty of every future roll, set by nobody in particular.
type ItemInput struct {
	CampaignID    string `json:"campaignId"`
	ID            string `json:"id"`
	OwnerID       string `json:"ownerId"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Qty           int    `json:"qty"`
	Equipped      bool   `json:"equipped"`
	GrantsSlug    string `json:"grantsSlug"`
	EmptySlug     string `json:"emptySlug"`
	NeedsEquipped bool   `json:"needsEquipped"`
	// Held is whether being disarmed suspends the grant. Separate from NeedsEquipped because
	// an outfit answers the two questions differently — see migration 022.
	Held  bool   `json:"held"`
	Notes string `json:"notes"`
}

// ItemService owns what characters carry.
//
// Thin like the rest: the derivation lives in internal/store, the vocabulary in
// internal/rules, and nothing here talks to a model.
type ItemService struct {
	st *store.Store
}

// NewItemService builds the service.
func NewItemService(st *store.Store) *ItemService { return &ItemService{st: st} }

// Inventory loads one owner's gear.
func (s *ItemService) Inventory(ctx context.Context, campaignID, ownerID string) (InventoryView, error) {
	items, err := s.st.Items(ctx, campaignID, ownerID)
	if err != nil {
		return InventoryView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	granted, err := s.st.GrantedTags(ctx, campaignID, ownerID)
	if err != nil {
		return InventoryView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	lang := "en"
	if c, err := s.st.Campaign(ctx, campaignID); err == nil {
		lang = c.NarrativeLang
	}
	// Every condition, not the register's slice. This is a person choosing what an item grants
	// from a picker, and CatalogSlugsFor exists to narrow what a MODEL is offered — the same
	// split TraitVocabulary makes one catalog over.
	slugs := rules.CatalogSlugs()
	grants := make([]GrantOption, 0, len(slugs))
	for _, slug := range slugs {
		c, ok := rules.Canonical(slug)
		if !ok {
			continue
		}
		grants = append(grants, GrantOption{
			Slug: slug, Label: rules.CanonicalLabel(slug, lang), Polarity: c.Polarity,
		})
	}
	stateSlugs := rules.ItemStateSlugs()
	states := make([]StateOption, 0, len(stateSlugs))
	for _, slug := range stateSlugs {
		states = append(states, StateOption{
			Slug: slug, Label: rules.ItemStateLabel(slug, lang),
			Suppresses: rules.ItemStateSuppresses(slug),
		})
	}

	// One read per item. The panel is opened by hand and shows one character's things, so the
	// campaign-wide read AllEffectiveTags uses would be the larger query here, not the smaller
	// one — and there is no turn in flight for it to compete with.
	entries := make([]ItemEntry, 0, len(items))
	for _, item := range items {
		held, err := s.st.ItemStates(ctx, campaignID, item.ID)
		if err != nil {
			return InventoryView{}, apperr.Wrap(apperr.CodeStorage, err)
		}
		entries = append(entries, ItemEntry{Item: item, States: held})
	}

	return InventoryView{
		Items: entries, Granted: granted,
		Kinds: store.ValidItemKinds(), Grants: grants, States: states,
	}, nil
}

// SetState records what has happened to an item, or takes it back off.
//
// Its own method rather than a Save with a field changed, for the reason Equip is: it happens
// mid-play, and the round trip should not carry the item's whole description.
//
// The slug goes through rules.NormalizeItemState, which is catalog-only with no invented-slug
// escape hatch — stricter than every other normalizer in the app, including the authored place
// path that lets somebody coin "flooded" for their own cellar. A coined state would have a
// coined `suppresses`, and there is nowhere to put one: the flag lives in the catalog, so an
// invented slug would sit in the inventory looking exactly like a state that does something.
func (s *ItemService) SetState(ctx context.Context, campaignID, itemID, slug string, on bool) error {
	item, err := s.st.Item(ctx, campaignID, itemID)
	if err != nil {
		return codedStorageErr(err)
	}
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return codedStorageErr(err)
	}

	if !on {
		// Removal only has to name something. Refusing to let somebody clean a coat because
		// the slug is not in the catalog would leave it filthy for the rest of the campaign.
		if err := s.st.RemoveTag(ctx, campaignID, item.ID, slug, c.TurnCounter); err != nil {
			return codedStorageErr(err)
		}
		return nil
	}

	tag, ok := rules.NormalizeItemState(rules.Tag{
		Slug: slug, OwnerID: item.ID, CreatedTurn: c.TurnCounter,
	}, c.NarrativeLang)
	if !ok {
		return apperr.New(apperr.CodeInvalidInput, "that is not a state a thing can be in")
	}
	if _, err := s.st.AddTag(ctx, campaignID, tag); err != nil {
		return apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	return nil
}

// Save adds an item or edits one.
//
// The name goes through agents.ProposedItemName even though a person typed it, for the reason
// a place name does: one validator, one answer about what an item may be called, and the same
// answer whether the row came from a player or from a proposal. An item IS a description —
// "a rusted iron key" is the right name — so that validator is not ProposedName.
func (s *ItemService) Save(ctx context.Context, in ItemInput) (store.Item, error) {
	name := agents.ProposedItemName(in.Name)
	if name == "" {
		return store.Item{}, apperr.New(apperr.CodeInvalidInput, "that is not an item name")
	}
	c, err := s.st.Campaign(ctx, in.CampaignID)
	if err != nil {
		return store.Item{}, codedStorageErr(err)
	}

	if in.ID == "" {
		item, err := s.st.CreateItem(ctx, in.CampaignID, store.NewItem{
			OwnerID: in.OwnerID, Name: name, Kind: in.Kind, Qty: in.Qty,
			Equipped: in.Equipped, GrantsSlug: in.GrantsSlug, EmptySlug: in.EmptySlug,
			NeedsEquipped: in.NeedsEquipped, Held: in.Held,
			Notes: in.Notes, CreatedTurn: c.TurnCounter,
		})
		if err != nil {
			return store.Item{}, apperr.Wrap(apperr.CodeInvalidInput, err)
		}
		return item, nil
	}

	existing, err := s.st.Item(ctx, in.CampaignID, in.ID)
	if err != nil {
		return store.Item{}, codedStorageErr(err)
	}
	existing.Name = name
	existing.Kind = in.Kind
	existing.Qty = in.Qty
	existing.Equipped = in.Equipped
	existing.GrantsSlug = in.GrantsSlug
	existing.EmptySlug = in.EmptySlug
	existing.NeedsEquipped = in.NeedsEquipped
	existing.Held = in.Held
	existing.Notes = in.Notes
	if in.OwnerID != "" {
		existing.OwnerID = in.OwnerID
	}
	if err := s.st.UpdateItem(ctx, in.CampaignID, existing); err != nil {
		return store.Item{}, apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	return existing, nil
}

// Drop removes an item. Whatever it granted stops being granted with nothing left to retire,
// which is the whole reason the grant was never a row in `tags` — and whatever had happened to
// it is retired at the current turn, those being real rows owned by an id that is going away.
func (s *ItemService) Drop(ctx context.Context, campaignID, itemID string) error {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return codedStorageErr(err)
	}
	if err := s.st.DeleteItem(ctx, campaignID, itemID, c.TurnCounter); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// Equip puts something in hand or takes it out of hand.
//
// Its own method rather than a Save with one field changed, because it is the one operation
// that happens mid-play and the round trip should not carry an item's whole description.
func (s *ItemService) Equip(ctx context.Context, campaignID, itemID string, equipped bool) error {
	item, err := s.st.Item(ctx, campaignID, itemID)
	if err != nil {
		return codedStorageErr(err)
	}
	item.Equipped = equipped
	if err := s.st.UpdateItem(ctx, campaignID, item); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// Spend changes how much of something is left, by delta, floored at zero.
//
// A supply is what makes an item a resource: the grant applies while any is left and the empty
// slug applies once it is gone, so one `rations` row with an empty slug of `hungry` is supply
// pressure with no new concept at all. Never below zero — a debt is a fact about the world for
// the chronicler to record, not an item with minus three in it.
func (s *ItemService) Spend(ctx context.Context, campaignID, itemID string, delta int) (store.Item, error) {
	item, err := s.st.Item(ctx, campaignID, itemID)
	if err != nil {
		return store.Item{}, codedStorageErr(err)
	}
	item.Qty += delta
	if item.Qty < 0 {
		item.Qty = 0
	}
	if err := s.st.UpdateItem(ctx, campaignID, item); err != nil {
		return store.Item{}, codedStorageErr(err)
	}
	return item, nil
}
