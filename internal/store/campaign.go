package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"ipg/internal/rules"
)

// Character kinds.
const (
	KindPC  = "pc"
	KindNPC = "npc"
)

// ErrNotFound is returned when a row does not exist. Callers map it to a coded error.
var ErrNotFound = errors.New("not found")

// Campaign is one playthrough.
type Campaign struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Brief is the one-paragraph pitch, injected into every prompt as static context.
	Brief string `json:"brief"`
	// Seed with the turn index determines every roll, so a campaign replays identically.
	Seed        uint64 `json:"seed"`
	TurnCounter int    `json:"turnCounter"`
	// NarrativeLang is what facts, episodes and summaries are written in. It can be changed
	// after creation, but nothing already recorded is rewritten, so a campaign that switches
	// ends up with a bilingual memory store. Every surface that offers the change says so.
	NarrativeLang string `json:"narrativeLang"`
	// Register is what a model is OFFERED in this campaign — the catalog slices, the Director
	// moves, the register directive. Unlike NarrativeLang it may be changed freely afterwards:
	// language decides what memory is written IN, and switching leaves the store bilingual,
	// whereas the register only decides what is offered next turn. See rules.ValidRegisters.
	Register  string `json:"register"`
	CreatedAt int64  `json:"createdAt"`
}

// Character is the player character or an NPC.
type Character struct {
	ID         string `json:"id"`
	CampaignID string `json:"campaignId"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Persona    string `json:"persona"`
	Voice      string `json:"voice"`
	// HasPortrait and PortraitVersion travel with every character; the image itself never
	// does. Portraits are fetched one at a time and cached by id+version, so a list of the
	// cast stays a few hundred bytes rather than a few hundred kilobytes.
	HasPortrait     bool `json:"hasPortrait"`
	PortraitVersion int  `json:"portraitVersion"`
	// Ephemeral marks a walk-on: a character the story invented mid-scene that nothing has
	// committed to keeping. Forgotten at scene end unless it left a trace in memory.
	Ephemeral bool `json:"ephemeral"`
}

// NewCampaign is the input for creating a campaign together with its player character.
// The two are created in one transaction: a campaign without a character is not playable,
// so it should never be possible to end up with one.
type NewCampaign struct {
	Name          string `json:"name"`
	Brief         string `json:"brief"`
	NarrativeLang string `json:"narrativeLang"`
	Register      string `json:"register"`
	CharacterName string `json:"characterName"`
	Persona       string `json:"persona"`
	// The freeform notes the form was written from, if any. CreateCampaign does NOT store
	// these — they are saved by CampaignService.Create once the rows exist, because they go to
	// two different tables and neither is worth rolling a campaign back over. They live on this
	// struct so the whole form crosses the boundary as one thing.
	WorldNotes     string `json:"worldNotes"`
	CharacterNotes string `json:"characterNotes"`
}

// CreateCampaign creates a campaign and its player character atomically.
func (s *Store) CreateCampaign(ctx context.Context, in NewCampaign) (Campaign, Character, error) {
	name := strings.TrimSpace(in.Name)
	charName := strings.TrimSpace(in.CharacterName)
	lang := strings.TrimSpace(in.NarrativeLang)
	register := rules.NormalizeRegister(in.Register)
	if name == "" {
		return Campaign{}, Character{}, fmt.Errorf("campaign name is empty")
	}
	if charName == "" {
		return Campaign{}, Character{}, fmt.Errorf("character name is empty")
	}
	if lang == "" {
		lang = "en"
	}

	campaignID, err := newID(prefixCampaign)
	if err != nil {
		return Campaign{}, Character{}, err
	}
	characterID, err := newID(prefixCharacter)
	if err != nil {
		return Campaign{}, Character{}, err
	}
	seed, err := newSeed()
	if err != nil {
		return Campaign{}, Character{}, err
	}

	c := Campaign{
		ID: campaignID, Name: name, Brief: strings.TrimSpace(in.Brief),
		Seed: seed, NarrativeLang: lang, Register: register, CreatedAt: time.Now().Unix(),
	}
	pc := Character{
		ID: characterID, CampaignID: campaignID, Name: charName,
		Kind: KindPC, Persona: strings.TrimSpace(in.Persona),
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Campaign{}, Character{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO campaigns (id, name, brief, seed, turn_counter, narrative_lang, register, created_at)
		 VALUES (?, ?, ?, ?, 0, ?, ?, ?)`,
		c.ID, c.Name, c.Brief, int64(c.Seed), c.NarrativeLang, c.Register, c.CreatedAt); err != nil {
		return Campaign{}, Character{}, fmt.Errorf("inserting campaign: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO characters (id, campaign_id, name, kind, persona, voice)
		 VALUES (?, ?, ?, ?, ?, '')`,
		pc.ID, pc.CampaignID, pc.Name, pc.Kind, pc.Persona); err != nil {
		return Campaign{}, Character{}, fmt.Errorf("inserting character: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Campaign{}, Character{}, fmt.Errorf("commit: %w", err)
	}
	return c, pc, nil
}

// Campaigns lists campaigns, newest first.
func (s *Store) Campaigns(ctx context.Context) ([]Campaign, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, brief, seed, turn_counter, narrative_lang, register, created_at
		 FROM campaigns ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, fmt.Errorf("listing campaigns: %w", err)
	}
	defer rows.Close()

	out := []Campaign{}
	for rows.Next() {
		c, err := scanCampaign(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Campaign fetches one campaign.
func (s *Store) Campaign(ctx context.Context, id string) (Campaign, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, name, brief, seed, turn_counter, narrative_lang, register, created_at
		 FROM campaigns WHERE id = ?`, id)
	c, err := scanCampaign(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Campaign{}, ErrNotFound
	}
	return c, err
}

// DeleteCampaign removes a campaign and everything belonging to it. Foreign keys cascade,
// so characters, tags, scenes, facts and canon all go with it.
func (s *Store) DeleteCampaign(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM campaigns WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting campaign: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// scanner covers both *sql.Row and *sql.Rows.
type scanner interface{ Scan(dest ...any) error }

// characterColumns is the one SELECT list every character read uses.
//
// Shared because it was previously written out at four call sites, and one of them —
// ForgettableWalkOns — had drifted: it omitted `ephemeral`, so it returned Ephemeral:false for
// rows that are ephemeral by definition. A single list makes that class of drift impossible.
//
// The card columns are deliberately absent. They are read on their own, by id; see card.go.
const characterColumns = `id, campaign_id, name, kind, persona, voice,
	portrait_mime <> '', portrait_version, ephemeral`

// scanCharacter reads one row selected with characterColumns.
func scanCharacter(sc scanner) (Character, error) {
	var ch Character
	if err := sc.Scan(&ch.ID, &ch.CampaignID, &ch.Name, &ch.Kind, &ch.Persona, &ch.Voice,
		&ch.HasPortrait, &ch.PortraitVersion, &ch.Ephemeral); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Character{}, err
		}
		return Character{}, fmt.Errorf("scanning character: %w", err)
	}
	return ch, nil
}

func scanCampaign(sc scanner) (Campaign, error) {
	var c Campaign
	// SQLite has no unsigned integers; the seed round-trips through int64 bit-for-bit.
	var seed int64
	if err := sc.Scan(&c.ID, &c.Name, &c.Brief, &seed, &c.TurnCounter,
		&c.NarrativeLang, &c.Register, &c.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Campaign{}, err
		}
		return Campaign{}, fmt.Errorf("scanning campaign: %w", err)
	}
	c.Seed = uint64(seed)
	return c, nil
}

// PlayerCharacter returns the campaign's PC.
func (s *Store) PlayerCharacter(ctx context.Context, campaignID string) (Character, error) {
	ch, err := scanCharacter(s.db.QueryRowContext(ctx,
		`SELECT `+characterColumns+`
		 FROM characters WHERE campaign_id = ? AND kind = ? ORDER BY id LIMIT 1`,
		campaignID, KindPC))
	if errors.Is(err, sql.ErrNoRows) {
		return Character{}, ErrNotFound
	}
	if err != nil {
		return Character{}, err
	}
	return ch, nil
}

// UpdateCampaign saves a campaign's editable fields.
//
// NarrativeLang moving is the caller's decision to present, not storage's to refuse: what is
// already recorded stays in the language it was written in. Storage rejects only what is
// malformed.
// The register is normalized rather than refused, for the reason NormalizeRegister exists: an
// unrecognised value narrows what a model is offered, which is never the dangerous direction.
func (s *Store) UpdateCampaign(ctx context.Context, id, name, brief, narrativeLang, register string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("campaign name is empty")
	}
	lang := strings.TrimSpace(narrativeLang)
	if lang == "" {
		return fmt.Errorf("narrative language is empty")
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE campaigns SET name = ?, brief = ?, narrative_lang = ?, register = ? WHERE id = ?`,
		name, strings.TrimSpace(brief), lang, rules.NormalizeRegister(register), id)
	if err != nil {
		return fmt.Errorf("updating campaign: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateCharacter saves the editable fields of a character.
func (s *Store) UpdateCharacter(ctx context.Context, ch Character) error {
	name := strings.TrimSpace(ch.Name)
	if name == "" {
		return fmt.Errorf("character name is empty")
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE characters SET name = ?, persona = ?, voice = ? WHERE id = ?`,
		name, strings.TrimSpace(ch.Persona), strings.TrimSpace(ch.Voice), ch.ID)
	if err != nil {
		return fmt.Errorf("updating character: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
