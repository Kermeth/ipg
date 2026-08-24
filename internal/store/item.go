package store

import (
	"context"
	"fmt"
	"strings"

	"ipg/internal/rules"
)

// What sort of thing an item is.
//
// Kind is about how the row behaves, not about genre: gear is a thing you hold, supply is a
// thing you use up, money buys things and never modifies a roll, and a keepsake is neither —
// it is there because it matters to somebody.
const (
	ItemGear     = "gear"
	ItemMoney    = "money"
	ItemSupply   = "supply"
	ItemKeepsake = "keepsake"
)

// ValidItemKinds lists the kinds, in the order a screen should offer them.
func ValidItemKinds() []string {
	return []string{ItemGear, ItemSupply, ItemMoney, ItemKeepsake}
}

func validItemKind(kind string) bool {
	for _, k := range ValidItemKinds() {
		if k == kind {
			return true
		}
	}
	return false
}

// DisarmedSlug is the condition that suppresses the grants of anything held.
//
// A sword only helps while it is in your hand, and `disarmed` is precisely the statement that
// it is not. Keyed on Held rather than on a notion of "weapon", because the schema has no such
// notion and being held is exactly the property that matters: a signet ring goes on helping you
// when your sword is on the floor, and so does the mail you are wearing.
//
// It was keyed on NeedsEquipped until migration 022. That is the same test for a sword and the
// wrong one for an outfit: armour has to be worn to count, so it needs that flag set, and
// having your blade knocked away would then have stripped your armour off with it.
const DisarmedSlug = "disarmed"

// Item is a thing somebody is carrying.
//
// GrantsSlug is the mechanical arm, and it is never written into `tags` — see GrantedTags and
// migration 013 for why. EmptySlug is what running out gives you, which is how a supply
// becomes pressure without a second concept.
type Item struct {
	ID         string `json:"id"`
	CampaignID string `json:"campaignId"`
	OwnerID    string `json:"ownerId"`
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	Kind       string `json:"kind"`
	Qty        int    `json:"qty"`
	Equipped   bool   `json:"equipped"`

	GrantsSlug     string `json:"grantsSlug"`
	GrantsPolarity int    `json:"grantsPolarity"`
	EmptySlug      string `json:"emptySlug"`
	EmptyPolarity  int    `json:"emptyPolarity"`
	NeedsEquipped  bool   `json:"needsEquipped"`
	// Held is whether being disarmed takes this away. Two flags rather than one because a
	// sword answers both questions the same way and an outfit does not — see migration 022.
	Held bool `json:"held"`

	Notes       string `json:"notes"`
	CreatedTurn int    `json:"createdTurn"`
}

// grants reports the tag this item is currently giving its owner, if any.
//
// Two conditions, one row: the grant applies while there is any of it left, and the empty
// slug applies when there is not. A supply with neither is just a thing you are counting.
//
// `suppressed` is whether one of the item's own states has stopped it working, and it joins
// the qty test rather than getting a branch of its own — deliberately, because a broken thing
// and an empty one are the same situation from the owner's point of view: what it gave you is
// gone, and what its absence gives you applies instead. One rule, already written, rather than
// a fifth source of modifiers. The caller computes it (see rules.AnySuppresses) so this stays
// pure and the whole cast can be composed without a query per item.
func (i Item) grants(lang string, suppressed bool) (rules.Tag, bool) {
	slug, polarity := i.GrantsSlug, i.GrantsPolarity
	if i.Qty == 0 || suppressed {
		slug, polarity = i.EmptySlug, i.EmptyPolarity
	} else if i.NeedsEquipped && !i.Equipped {
		return rules.Tag{}, false
	}
	if slug == "" || (polarity != 1 && polarity != -1) {
		return rules.Tag{}, false
	}
	// Scope is inert on a derived tag: nothing writes it, so nothing expires it, and it stops
	// existing the moment the item is dropped. Campaign is the honest value of the five —
	// it is true for as long as the thing is held — and it keeps a granted tag out of the
	// permanent bucket the character sheet reads as "who this person is".
	return rules.Tag{
		Slug: slug, Polarity: polarity, Scope: rules.ScopeCampaign,
		OwnerID: i.OwnerID, Label: rules.CanonicalLabel(slug, lang),
	}, true
}

// NewItem is one on its way in.
type NewItem struct {
	OwnerID       string
	Name          string
	Kind          string
	Qty           int
	Equipped      bool
	GrantsSlug    string
	EmptySlug     string
	NeedsEquipped bool
	Held          bool
	Notes         string
	CreatedTurn   int
}

// CreateItem records something somebody is carrying.
//
// Both slugs go through rules.Normalize, so the CATALOG supplies polarity and label rather
// than the caller. That is the same rule as everywhere else and it matters more here than
// most: a grant is a modifier on every future roll, and one that was decided by whoever
// happened to type the row is a difficulty nobody reviewed.
func (s *Store) CreateItem(ctx context.Context, campaignID string, in NewItem) (Item, error) {
	item, err := prepareItem(campaignID, Item{
		OwnerID: in.OwnerID, Name: in.Name, Kind: in.Kind, Qty: in.Qty,
		Equipped: in.Equipped, GrantsSlug: in.GrantsSlug, EmptySlug: in.EmptySlug,
		NeedsEquipped: in.NeedsEquipped, Held: in.Held,
		Notes: in.Notes, CreatedTurn: in.CreatedTurn,
	})
	if err != nil {
		return Item{}, err
	}
	id, err := newID(prefixItem)
	if err != nil {
		return Item{}, err
	}
	item.ID = id

	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO items (id, campaign_id, owner_id, name, slug, kind, qty, equipped,
		                    grants_slug, grants_polarity, empty_slug, empty_polarity,
		                    needs_equipped, held, notes, created_turn)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, campaignID, item.OwnerID, item.Name, item.Slug, item.Kind, item.Qty,
		boolToInt(item.Equipped), item.GrantsSlug, item.GrantsPolarity,
		item.EmptySlug, item.EmptyPolarity, boolToInt(item.NeedsEquipped),
		boolToInt(item.Held), item.Notes, item.CreatedTurn); err != nil {
		return Item{}, fmt.Errorf("creating item: %w", err)
	}
	return item, nil
}

// UpdateItem rewrites an item in place.
func (s *Store) UpdateItem(ctx context.Context, campaignID string, in Item) error {
	item, err := prepareItem(campaignID, in)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE items SET owner_id = ?, name = ?, slug = ?, kind = ?, qty = ?, equipped = ?,
		                  grants_slug = ?, grants_polarity = ?, empty_slug = ?,
		                  empty_polarity = ?, needs_equipped = ?, held = ?, notes = ?
		  WHERE id = ? AND campaign_id = ?`,
		item.OwnerID, item.Name, item.Slug, item.Kind, item.Qty, boolToInt(item.Equipped),
		item.GrantsSlug, item.GrantsPolarity, item.EmptySlug, item.EmptyPolarity,
		boolToInt(item.NeedsEquipped), boolToInt(item.Held), item.Notes, in.ID, campaignID)
	if err != nil {
		return fmt.Errorf("updating item: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteItem removes an item, and its states with it.
//
// Whatever it was GRANTING stops being granted with no tag left behind to retire, which is the
// point of deriving them. Its STATES are real rows, though, owned by an id that is about to
// stop existing — so they are retired in the same transaction. Retired rather than deleted,
// matching how every other tag leaves: `removed_turn` is how this schema says something stopped
// being true, and a sword being broken was a thing that happened whatever became of the sword.
func (s *Store) DeleteItem(ctx context.Context, campaignID, itemID string, turn int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`DELETE FROM items WHERE id = ? AND campaign_id = ?`, itemID, campaignID)
	if err != nil {
		return fmt.Errorf("deleting item: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE tags SET removed_turn = ?
		 WHERE campaign_id = ? AND owner_id = ? AND removed_turn IS NULL`,
		turn, campaignID, itemID); err != nil {
		return fmt.Errorf("retiring the states of %s: %w", itemID, err)
	}
	return tx.Commit()
}

// Items lists what one owner is carrying, oldest first.
func (s *Store) Items(ctx context.Context, campaignID, ownerID string) ([]Item, error) {
	return s.queryItems(ctx,
		`SELECT id, campaign_id, owner_id, name, slug, kind, qty, equipped,
		        grants_slug, grants_polarity, empty_slug, empty_polarity,
		        needs_equipped, held, notes, created_turn
		 FROM items WHERE campaign_id = ? AND owner_id = ?
		 ORDER BY created_turn, id`, campaignID, ownerID)
}

// Item reads one back.
func (s *Store) Item(ctx context.Context, campaignID, itemID string) (Item, error) {
	found, err := s.queryItems(ctx,
		`SELECT id, campaign_id, owner_id, name, slug, kind, qty, equipped,
		        grants_slug, grants_polarity, empty_slug, empty_polarity,
		        needs_equipped, held, notes, created_turn
		 FROM items WHERE campaign_id = ? AND id = ?`, campaignID, itemID)
	if err != nil {
		return Item{}, err
	}
	if len(found) == 0 {
		return Item{}, ErrNotFound
	}
	return found[0], nil
}

// ItemStates reads what has happened to one item — broken, filthy, bloodstained.
//
// A state is an ordinary row in `tags` whose owner is the ITEM, exactly as a place's conditions
// are rows whose owner is the room. No new table, and the index that forced grants to be
// derived is the same one that makes this safe:
//
//	CREATE UNIQUE INDEX idx_tags_active_unique ON tags(campaign_id, owner_id, slug) ...
//
// One `broken` per owner, and the owner is the item — so two daggers are two owners and each
// breaks on its own. Migration 013's argument inverts exactly: the grant is derived because
// the index is per-owner, and the state is written for the same reason.
func (s *Store) ItemStates(ctx context.Context, campaignID, itemID string) ([]rules.Tag, error) {
	return s.ActiveTags(ctx, campaignID, itemID)
}

// ItemStatesFor reads the live states of many items in ONE query, keyed by item id.
//
// The exported half of itemStates, for the callers assembling a prompt: both the referee's
// handle list and the Narrator's gear block want every state a character's things carry, and a
// query per item would turn one read into seven on a pool of exactly one connection.
func (s *Store) ItemStatesFor(ctx context.Context, campaignID string, items []Item) (map[string][]rules.Tag, error) {
	return s.itemStates(ctx, campaignID, items)
}

// itemStates reads the live states of many items in ONE query, keyed by item id.
//
// GrantedTags answers for a single owner and has no campaign-wide read to piggyback on, so it
// pays one query here; AllEffectiveTags already has every tag in the campaign in hand and pays
// nothing. A query per item would turn a character with six things into seven round trips on a
// connection pool of exactly one.
func (s *Store) itemStates(ctx context.Context, campaignID string, items []Item) (map[string][]rules.Tag, error) {
	if len(items) == 0 {
		return map[string][]rules.Tag{}, nil
	}
	args := make([]any, 0, len(items)+1)
	args = append(args, campaignID)
	placeholders := make([]byte, 0, len(items)*2)
	for i, item := range items {
		if i > 0 {
			placeholders = append(placeholders, ',')
		}
		placeholders = append(placeholders, '?')
		args = append(args, item.ID)
	}

	tags, err := s.queryTags(ctx,
		`SELECT slug, label, polarity, scope, owner_id, created_turn
		 FROM tags
		 WHERE campaign_id = ? AND owner_id IN (`+string(placeholders)+`) AND removed_turn IS NULL
		 ORDER BY created_turn, id`, args...)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]rules.Tag, len(items))
	for _, t := range tags {
		out[t.OwnerID] = append(out[t.OwnerID], t)
	}
	return out, nil
}

// GrantedTags composes the tags an owner's items are currently giving them.
//
// Composed, never stored. See migration 013: one active `armed` per owner is a unique index,
// and AddTag returns the existing row rather than erroring, so two swords writing tags would
// end up sharing one and dropping either would disarm the other.
//
// While `disarmed` is on the owner, anything HELD gives nothing. One `if`, trivial now and
// inexplicable in six months — which is why it is here rather than in the caller: a sword only
// helps while it is in your hand, and `disarmed` is exactly the statement that it is not.
//
// Held, not NeedsEquipped. Mail needs equipping and is not held, so losing your grip on a
// blade leaves it exactly where it was. See migration 022.
func (s *Store) GrantedTags(ctx context.Context, campaignID, ownerID string) ([]rules.Tag, error) {
	items, err := s.Items(ctx, campaignID, ownerID)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return []rules.Tag{}, nil
	}
	held, err := s.ActiveTags(ctx, campaignID, ownerID)
	if err != nil {
		return nil, err
	}
	disarmed := false
	for _, t := range held {
		if t.Slug == DisarmedSlug {
			disarmed = true
			break
		}
	}

	states, err := s.itemStates(ctx, campaignID, items)
	if err != nil {
		return nil, err
	}

	lang := s.langOf(ctx, campaignID)
	seen := map[string]bool{}
	out := []rules.Tag{}
	for _, item := range items {
		if disarmed && item.Held {
			continue
		}
		tag, ok := item.grants(lang, rules.AnySuppresses(states[item.ID]))
		if !ok || seen[tag.Slug] {
			// Two swords grant `armed` once. Flat ±1 means a second copy would be wrong even
			// if the index allowed it.
			continue
		}
		seen[tag.Slug] = true
		out = append(out, tag)
	}
	return out, nil
}

// EffectiveTags is what an owner actually has: their written tags plus what their gear grants.
//
// This is what the engine and the prompts read. A WRITTEN tag wins over a granted one of the
// same slug — a wound somebody rolled for is a fact about them, and an item must not be able
// to overwrite it with a cheerier polarity.
func (s *Store) EffectiveTags(ctx context.Context, campaignID, ownerID string) ([]rules.Tag, error) {
	held, err := s.ActiveTags(ctx, campaignID, ownerID)
	if err != nil {
		return nil, err
	}
	granted, err := s.GrantedTags(ctx, campaignID, ownerID)
	if err != nil {
		return nil, err
	}
	if len(granted) == 0 {
		return held, nil
	}

	seen := make(map[string]bool, len(held))
	for _, t := range held {
		seen[t.Slug] = true
	}
	out := held
	for _, t := range granted {
		if seen[t.Slug] {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

// AllItems lists every item in the campaign, for the callers that need the whole cast at once.
func (s *Store) AllItems(ctx context.Context, campaignID string) ([]Item, error) {
	return s.queryItems(ctx,
		`SELECT id, campaign_id, owner_id, name, slug, kind, qty, equipped,
		        grants_slug, grants_polarity, empty_slug, empty_polarity,
		        needs_equipped, held, notes, created_turn
		 FROM items WHERE campaign_id = ? ORDER BY owner_id, created_turn, id`, campaignID)
}

// AllEffectiveTags composes every owner's tags, written and granted, keyed by owner.
//
// Two queries for the whole campaign rather than two per owner. The three callers that need
// this — the skill check's target list, the scene opening's cast, and the play screen's rail —
// each want everyone at once, and a per-owner loop would turn one read into sixty.
//
// The returned map is keyed by owner, and ITEMS ARE OWNERS: an item's states are rows in
// `tags` whose owner is the item, so `byOwner` carries a key per item that has any. Harmless
// for every caller today, all of which look one character up by id — and worth knowing before
// anyone ranges over it, because a range would hand the referee a sword as a possible target.
func (s *Store) AllEffectiveTags(ctx context.Context, campaignID string) (map[string][]rules.Tag, error) {
	all, err := s.AllActiveTags(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	byOwner := map[string][]rules.Tag{}
	written := map[string]map[string]bool{}
	for _, t := range all {
		byOwner[t.OwnerID] = append(byOwner[t.OwnerID], t)
		if written[t.OwnerID] == nil {
			written[t.OwnerID] = map[string]bool{}
		}
		written[t.OwnerID][t.Slug] = true
	}

	items, err := s.AllItems(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	lang := s.langOf(ctx, campaignID)
	for _, item := range items {
		// Same suppression as GrantedTags: nothing you HOLD helps while you are disarmed, and
		// what you are wearing is untouched. Read from the written tags, which is where
		// `disarmed` always lives — an item cannot grant it, because grants come from the
		// condition catalog and this checks the owner's own row.
		if item.Held && written[item.OwnerID][DisarmedSlug] {
			continue
		}
		// An item's own states are already in `all`, because they are rows in `tags` whose
		// owner is the item — so byOwner[item.ID] is here for nothing, and the whole cast is
		// still composed in the two queries this function promises.
		tag, ok := item.grants(lang, rules.AnySuppresses(byOwner[item.ID]))
		if !ok || written[item.OwnerID][tag.Slug] {
			// A written tag wins: a wound somebody rolled for is a fact about them, and an
			// item must not overwrite it with a cheerier polarity. Two swords grant `armed`
			// once, for the same reason.
			continue
		}
		if written[item.OwnerID] == nil {
			written[item.OwnerID] = map[string]bool{}
		}
		written[item.OwnerID][tag.Slug] = true
		byOwner[item.OwnerID] = append(byOwner[item.OwnerID], tag)
	}
	return byOwner, nil
}

// prepareItem validates and normalises a row on its way in or back.
func prepareItem(campaignID string, item Item) (Item, error) {
	item.CampaignID = campaignID
	item.OwnerID = strings.TrimSpace(item.OwnerID)
	if item.OwnerID == "" {
		return Item{}, fmt.Errorf("item has no owner")
	}
	item.Name = strings.TrimSpace(item.Name)
	if item.Name == "" {
		return Item{}, fmt.Errorf("item has no name")
	}
	item.Slug = rules.NormalizeSlug(item.Name)
	if item.Slug == "" {
		return Item{}, fmt.Errorf("item name %q has no slug in it", item.Name)
	}
	if item.Kind == "" {
		item.Kind = ItemGear
	}
	if !validItemKind(item.Kind) {
		return Item{}, fmt.Errorf("unknown item kind %q", item.Kind)
	}
	if item.Qty < 0 {
		// A debt is a fact about the world for the chronicler to record, not an item with
		// minus three in it.
		return Item{}, fmt.Errorf("quantity %d is negative", item.Qty)
	}
	// Money buys things; it does not modify rolls. Letting a purse grant a tag would make
	// wealth a permanent bonus on every roll, decided by nobody.
	if item.Kind == ItemMoney {
		item.GrantsSlug, item.EmptySlug, item.NeedsEquipped, item.Held = "", "", false, false
	}

	item.GrantsSlug, item.GrantsPolarity = normalizeGrant(item.GrantsSlug)
	item.EmptySlug, item.EmptyPolarity = normalizeGrant(item.EmptySlug)
	item.Notes = strings.TrimSpace(item.Notes)
	return item, nil
}

// normalizeGrant resolves a grant against the CONDITION catalog.
//
// Catalog-only, deliberately. An invented slug would be a modifier whose meaning nobody has
// agreed and whose polarity was chosen by whoever typed the row — and unlike an invented
// condition from a missed roll, which expires, a grant applies to every roll for as long as
// the thing is carried.
// The label is deliberately NOT stored: it is resolved at read time from the campaign's
// language, so changing that language relabels every grant at once rather than leaving the
// ones written earlier in the old one.
func normalizeGrant(slug string) (string, int) {
	slug = rules.NormalizeSlug(slug)
	if slug == "" {
		return "", 0
	}
	c, ok := rules.Canonical(slug)
	if !ok {
		return "", 0
	}
	return slug, c.Polarity
}

// langOf reads the campaign's narrative language, falling back to English.
//
// Best-effort: a label in the wrong language is a cosmetic fault, and refusing to compose an
// owner's tags because the campaign row would not load would take the dice down with it.
func (s *Store) langOf(ctx context.Context, campaignID string) string {
	var lang string
	if err := s.db.QueryRowContext(ctx,
		`SELECT narrative_lang FROM campaigns WHERE id = ?`, campaignID).Scan(&lang); err != nil || lang == "" {
		return "en"
	}
	return lang
}

func (s *Store) queryItems(ctx context.Context, query string, args ...any) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing items: %w", err)
	}
	defer rows.Close()

	out := []Item{}
	for rows.Next() {
		var i Item
		var equipped, needsEquipped, held int
		if err := rows.Scan(&i.ID, &i.CampaignID, &i.OwnerID, &i.Name, &i.Slug, &i.Kind,
			&i.Qty, &equipped, &i.GrantsSlug, &i.GrantsPolarity, &i.EmptySlug,
			&i.EmptyPolarity, &needsEquipped, &held, &i.Notes, &i.CreatedTurn); err != nil {
			return nil, fmt.Errorf("scanning item: %w", err)
		}
		i.Equipped = equipped != 0
		i.NeedsEquipped = needsEquipped != 0
		i.Held = held != 0
		out = append(out, i)
	}
	return out, rows.Err()
}
