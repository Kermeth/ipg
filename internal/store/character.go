package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"ipg/internal/theme"
)

// Character is a card living in one world. The portrait bytes never travel with it: only
// whether there is one and its version, which the frontend caches by.
type Character struct {
	ID          string `json:"id"`
	WorldID     string `json:"worldId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Personality string `json:"personality"`
	// Core is one line of who they are (role, defining traits, voice), repeated late in the
	// prompt against drift. Empty: derived from the description and personality.
	Core string `json:"core"`
	// Role is what the story calls them by when it does not use their name ("innkeeper of
	// the Rusty Anchor"); at their place, "the innkeeper" is them. Empty for most.
	Role string `json:"role"`
	// Appearance is how they look as image tags, for the image prompts the user copies.
	Appearance string `json:"appearance"`
	// OutfitTags is what they wear in detail as image tags, written for the tracked outfit
	// OutfitFrom; once the tracker's outfit differs, it is stale. Image prompts only.
	OutfitTags         string   `json:"outfitTags"`
	OutfitFrom         string   `json:"outfitFrom"`
	Scenario           string   `json:"scenario"`
	FirstMes           string   `json:"firstMes"`
	AlternateGreetings []string `json:"alternateGreetings"`
	MesExample         string   `json:"mesExample"`
	SystemPrompt       string   `json:"systemPrompt"`
	PostHistory        string   `json:"postHistory"`
	HonourCardPrompts  bool     `json:"honourCardPrompts"`
	// Strengths and weaknesses add or take one from a roll they apply to.
	Strengths  []string `json:"strengths"`
	Weaknesses []string `json:"weaknesses"`
	// Bonds are who they are to others before the story begins.
	Bonds []Bond `json:"bonds"`
	// Expressions are their portraits by expression, besides the main one.
	Expressions []Expression `json:"expressions"`
	// ExpressionLinks are the expression images their card links to, label -> URL.
	ExpressionLinks  map[string]string `json:"expressionLinks"`
	HasCharacterBook bool              `json:"hasCharacterBook"`
	// HasOriginal says an import tidy rewrote the card and its text can be put back.
	HasOriginal bool `json:"hasOriginal"`
	IsPlayer    bool `json:"isPlayer"`
	// LocationID is where the character is on the map, or "" when offstage.
	LocationID  string `json:"locationId"`
	HasPortrait bool   `json:"hasPortrait"`
	// HasStageImage says the main picture is also kept whole, for the stage.
	HasStageImage bool `json:"hasStageImage"`
	// Colour is the one the user picked (#rrggbb), or "" to take one from the portrait.
	Colour          string `json:"colour"`
	PortraitVersion int    `json:"portraitVersion"`
	CreatedAt       int64  `json:"createdAt"`
	UpdatedAt       int64  `json:"updatedAt"`
}

// CharacterFields is everything an author edits. The world, the player flag and the portrait
// have their own writes.
type CharacterFields struct {
	Name               string   `json:"name"`
	Description        string   `json:"description"`
	Personality        string   `json:"personality"`
	Core               string   `json:"core"`
	Role               string   `json:"role"`
	Appearance         string   `json:"appearance"`
	Scenario           string   `json:"scenario"`
	FirstMes           string   `json:"firstMes"`
	AlternateGreetings []string `json:"alternateGreetings"`
	MesExample         string   `json:"mesExample"`
	SystemPrompt       string   `json:"systemPrompt"`
	PostHistory        string   `json:"postHistory"`
	HonourCardPrompts  bool     `json:"honourCardPrompts"`
	Strengths          []string `json:"strengths"`
	Weaknesses         []string `json:"weaknesses"`
	Bonds              []Bond   `json:"bonds"`
}

// Bond is a relationship a character has before the story: With is another character's name
// (it need not be in the world yet) or "{{user}}" for the player; Bond says what they are to
// them; Closeness, -5 to 5, is how close, and seeds tracked closeness toward the player.
type Bond struct {
	With      string `json:"with"`
	Bond      string `json:"bond"`
	Closeness int    `json:"closeness"`
}

// MaxRole caps a character's role.
const MaxRole = 80

// Caps on bonds.
const (
	MaxBonds     = 8
	MaxBondWith  = 60
	MaxBondText  = 240
	MaxBondClose = 5
)

// CleanBonds trims every bond, drops those missing a name or a text, the second for the same
// name, and caps their number, lengths and closeness.
func CleanBonds(in []Bond) []Bond {
	out := []Bond{}
	seen := map[string]bool{}
	for _, b := range in {
		b.With = clipRunes(strings.Join(strings.Fields(b.With), " "), MaxBondWith)
		b.Bond = clipRunes(strings.Join(strings.Fields(b.Bond), " "), MaxBondText)
		b.Closeness = min(max(b.Closeness, -MaxBondClose), MaxBondClose)
		k := strings.ToLower(b.With)
		if b.With == "" || b.Bond == "" || seen[k] || len(out) == MaxBonds {
			continue
		}
		seen[k] = true
		out = append(out, b)
	}
	return out
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n]))
	}
	return s
}

func parseBonds(s string) []Bond {
	var out []Bond
	if json.Unmarshal([]byte(s), &out) != nil {
		return []Bond{}
	}
	return CleanBonds(out)
}

func jsonBonds(b []Bond) string {
	if b == nil {
		b = []Bond{}
	}
	raw, _ := json.Marshal(b)
	return string(raw)
}

// normalise trims what should be trimmed and drops blank greetings.
func (f CharacterFields) normalise() (CharacterFields, error) {
	f.Name = strings.TrimSpace(f.Name)
	if f.Name == "" {
		return f, fmt.Errorf("character name is empty")
	}
	greetings := make([]string, 0, len(f.AlternateGreetings))
	for _, g := range f.AlternateGreetings {
		if g = strings.TrimSpace(g); g != "" {
			greetings = append(greetings, g)
		}
	}
	f.AlternateGreetings = greetings
	f.Core = strings.Join(strings.Fields(f.Core), " ")
	f.Role = strings.Join(strings.Fields(f.Role), " ")
	if r := []rune(f.Role); len(r) > MaxRole {
		f.Role = strings.TrimSpace(string(r[:MaxRole]))
	}
	f.Appearance = strings.Join(strings.Fields(f.Appearance), " ")
	f.Strengths, f.Weaknesses = tags(f.Strengths), tags(f.Weaknesses)
	f.Bonds = CleanBonds(f.Bonds)
	return f, nil
}

const characterColumns = `id, world_id, name, description, personality, core, scenario, first_mes,
	alternate_greetings, mes_example, system_prompt, post_history, honour_card_prompts,
	strengths, weaknesses, bonds, character_book <> '', original <> '', is_player, COALESCE(location_id, ''), portrait IS NOT NULL, stage_image IS NOT NULL, portrait_version, created_at, updated_at, expression_links, colour, appearance, outfit_tags, outfit_from, role, ` + expressionsColumn

func scanCharacter(row interface{ Scan(...any) error }) (Character, error) {
	var c Character
	var greetings, strengths, weaknesses, bonds, expressions, links string
	err := row.Scan(&c.ID, &c.WorldID, &c.Name, &c.Description, &c.Personality, &c.Core, &c.Scenario,
		&c.FirstMes, &greetings, &c.MesExample, &c.SystemPrompt, &c.PostHistory,
		&c.HonourCardPrompts, &strengths, &weaknesses, &bonds, &c.HasCharacterBook, &c.HasOriginal, &c.IsPlayer, &c.LocationID, &c.HasPortrait, &c.HasStageImage,
		&c.PortraitVersion, &c.CreatedAt, &c.UpdatedAt, &links, &c.Colour, &c.Appearance, &c.OutfitTags, &c.OutfitFrom, &c.Role, &expressions)
	if err != nil {
		return Character{}, err
	}
	if json.Unmarshal([]byte(greetings), &c.AlternateGreetings) != nil || c.AlternateGreetings == nil {
		c.AlternateGreetings = []string{}
	}
	c.Strengths, c.Weaknesses = parseList(strengths), parseList(weaknesses)
	c.Bonds = parseBonds(bonds)
	c.Expressions = parseExpressions(expressions)
	// Checked again on the way out: an archive could carry anything in the column.
	if col, ok := theme.NormalizeColor(c.Colour); ok {
		c.Colour = col
	} else {
		c.Colour = ""
	}
	if json.Unmarshal([]byte(links), &c.ExpressionLinks) != nil || c.ExpressionLinks == nil {
		c.ExpressionLinks = map[string]string{}
	}
	return c, nil
}

// CreateCharacter adds a character to a world. characterBook is the raw embedded lorebook from
// an imported card, or empty.
func (s *Store) CreateCharacter(ctx context.Context, worldID string, f CharacterFields, characterBook string) (Character, error) {
	f, err := f.normalise()
	if err != nil {
		return Character{}, err
	}
	id, err := newID(prefixCharacter)
	if err != nil {
		return Character{}, err
	}
	greetings, _ := json.Marshal(f.AlternateGreetings)
	now := time.Now().Unix()
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO characters (id, world_id, name, description, personality, core, scenario, first_mes,
		     alternate_greetings, mes_example, system_prompt, post_history, honour_card_prompts,
		     strengths, weaknesses, bonds, character_book, appearance, role, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, worldID, f.Name, f.Description, f.Personality, f.Core, f.Scenario, f.FirstMes,
		string(greetings), f.MesExample, f.SystemPrompt, f.PostHistory, f.HonourCardPrompts,
		jsonList(f.Strengths), jsonList(f.Weaknesses), jsonBonds(f.Bonds), characterBook, f.Appearance, f.Role, now, now)
	if err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return Character{}, ErrNotFound
		}
		return Character{}, fmt.Errorf("creating character: %w", err)
	}
	return s.Character(ctx, id)
}

// UpdateCharacter rewrites a character's authored fields.
func (s *Store) UpdateCharacter(ctx context.Context, id string, f CharacterFields) (Character, error) {
	f, err := f.normalise()
	if err != nil {
		return Character{}, err
	}
	greetings, _ := json.Marshal(f.AlternateGreetings)
	res, err := s.db.ExecContext(ctx,
		`UPDATE characters SET name = ?, description = ?, personality = ?, core = ?, scenario = ?,
		     first_mes = ?, alternate_greetings = ?, mes_example = ?, system_prompt = ?,
		     post_history = ?, honour_card_prompts = ?, strengths = ?, weaknesses = ?, bonds = ?, appearance = ?, role = ?, updated_at = ?
		 WHERE id = ?`,
		f.Name, f.Description, f.Personality, f.Core, f.Scenario, f.FirstMes, string(greetings),
		f.MesExample, f.SystemPrompt, f.PostHistory, f.HonourCardPrompts,
		jsonList(f.Strengths), jsonList(f.Weaknesses), jsonBonds(f.Bonds), f.Appearance, f.Role, time.Now().Unix(), id)
	if err != nil {
		return Character{}, fmt.Errorf("updating character: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Character{}, ErrNotFound
	}
	return s.Character(ctx, id)
}

// ErrNotAColour is a colour that is not #rgb or #rrggbb.
var ErrNotAColour = errors.New("not a hex colour")

// SetCharacterColour sets the colour a character is shown in; "" goes back to the one taken
// from their portrait. Anything but a hex colour is ErrNotAColour.
func (s *Store) SetCharacterColour(ctx context.Context, id, colour string) error {
	if colour != "" {
		norm, ok := theme.NormalizeColor(colour)
		if !ok {
			return ErrNotAColour
		}
		colour = norm
	}
	res, err := s.db.ExecContext(ctx, `UPDATE characters SET colour = ? WHERE id = ?`, colour, id)
	if err != nil {
		return fmt.Errorf("setting colour: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Character reads one character, or ErrNotFound.
func (s *Store) Character(ctx context.Context, id string) (Character, error) {
	c, err := scanCharacter(s.db.QueryRowContext(ctx,
		`SELECT `+characterColumns+` FROM characters WHERE id = ?`, id))
	if isNoRows(err) {
		return Character{}, ErrNotFound
	}
	if err != nil {
		return Character{}, fmt.Errorf("reading character: %w", err)
	}
	return c, nil
}

// Characters lists a world's cast, the player first and then by name.
func (s *Store) Characters(ctx context.Context, worldID string) ([]Character, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+characterColumns+` FROM characters WHERE world_id = ?
		 ORDER BY is_player DESC, name COLLATE NOCASE`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing characters: %w", err)
	}
	defer rows.Close()
	out := []Character{}
	for rows.Next() {
		c, err := scanCharacter(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning character: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteCharacter removes a character. Their messages keep the speaker's name. Memories they
// were the last witness of go with them, since recall is by witness and nobody could recall
// them again (their card's backstory, off-screen events of theirs alone); memories somebody
// else witnessed stay.
func (s *Store) DeleteCharacter(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT event_id FROM event_witnesses WHERE character_id = ?`, id)
	if err != nil {
		return fmt.Errorf("listing witnessed events: %w", err)
	}
	var seen []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			rows.Close()
			return err
		}
		seen = append(seen, e)
	}
	rows.Close()
	// Somebody made from a lore entry and deleted is not wanted: the story's next mention of
	// them does not bring them back.
	if _, err := tx.ExecContext(ctx, `UPDATE lore_entries SET person = 'dismissed'
	     WHERE id = (SELECT lore_entry_id FROM characters WHERE id = ?) AND person = 'yes'`, id); err != nil {
		return fmt.Errorf("dismissing lore person: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM characters WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting character: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	for _, e := range seen {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM events WHERE id = ? AND NOT EXISTS (SELECT 1 FROM event_witnesses WHERE event_id = ?)`, e, e); err != nil {
			return fmt.Errorf("deleting unwitnessed event: %w", err)
		}
	}
	return tx.Commit()
}

// SetPlayer makes one character the world's player, unsetting whoever was. The player is
// never "present" in the NPC sense, so they leave the scene's presence list in the same
// transaction.
func (s *Store) SetPlayer(ctx context.Context, worldID, characterID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var owner string
	if err := tx.QueryRowContext(ctx, `SELECT world_id FROM characters WHERE id = ?`, characterID).Scan(&owner); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	if owner != worldID {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE characters SET is_player = 0 WHERE world_id = ? AND is_player = 1`, worldID); err != nil {
		return fmt.Errorf("clearing player: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE characters SET is_player = 1 WHERE id = ?`, characterID); err != nil {
		return fmt.Errorf("setting player: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE scene_presence SET left_idx = (SELECT message_counter FROM worlds WHERE id = ?)
		 WHERE character_id = ? AND left_idx IS NULL`, worldID, characterID); err != nil {
		return fmt.Errorf("removing player from presence: %w", err)
	}
	return tx.Commit()
}

// Player returns the world's player character, or ErrNotFound when none is set.
func (s *Store) Player(ctx context.Context, worldID string) (Character, error) {
	c, err := scanCharacter(s.db.QueryRowContext(ctx,
		`SELECT `+characterColumns+` FROM characters WHERE world_id = ? AND is_player = 1`, worldID))
	if isNoRows(err) {
		return Character{}, ErrNotFound
	}
	if err != nil {
		return Character{}, fmt.Errorf("reading player: %w", err)
	}
	return c, nil
}

// tags trims dice tags, drops blanks and duplicates, and caps their number and length.
func tags(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.Join(strings.Fields(t), " ")
		if r := []rune(t); len(r) > 40 {
			t = string(r[:40])
		}
		if t == "" || seen[strings.ToLower(t)] || len(out) == 8 {
			continue
		}
		seen[strings.ToLower(t)] = true
		out = append(out, t)
	}
	return out
}

// CharacterBook returns a character's raw embedded lorebook JSON ("" when the card had none).
func (s *Store) CharacterBook(ctx context.Context, id string) (string, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT character_book FROM characters WHERE id = ?`, id).Scan(&raw)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	return raw, err
}

// Original is the card text an import tidy replaced (JSON), or "" when there is none.
func (s *Store) Original(ctx context.Context, id string) (string, error) {
	var o string
	err := s.db.QueryRowContext(ctx, `SELECT original FROM characters WHERE id = ?`, id).Scan(&o)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	return o, err
}

// SetOriginal records (or, with "", forgets) the card text a tidy replaced.
func (s *Store) SetOriginal(ctx context.Context, id, original string) error {
	return s.affectOne(ctx, "recording original card", `UPDATE characters SET original = ? WHERE id = ?`, original, id)
}

// SetCharacterOutfit sets what a character wears in detail as image tags, and the tracked
// outfit it was written for, leaving the rest of the card.
func (s *Store) SetCharacterOutfit(ctx context.Context, id, tags, from string) error {
	tags = strings.Join(strings.Fields(tags), " ")
	from = strings.Join(strings.Fields(from), " ")
	res, err := s.db.ExecContext(ctx, `UPDATE characters SET outfit_tags = ?, outfit_from = ?, updated_at = ? WHERE id = ?`,
		tags, from, time.Now().Unix(), id)
	if err != nil {
		return fmt.Errorf("setting outfit tags: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetCharacterAppearance sets how a character looks as image tags, leaving the rest of the card.
func (s *Store) SetCharacterAppearance(ctx context.Context, id, appearance string) error {
	appearance = strings.Join(strings.Fields(appearance), " ")
	res, err := s.db.ExecContext(ctx, `UPDATE characters SET appearance = ?, updated_at = ? WHERE id = ?`,
		appearance, time.Now().Unix(), id)
	if err != nil {
		return fmt.Errorf("setting appearance: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
