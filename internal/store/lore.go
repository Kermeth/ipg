package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Lorebook is a book of world-info entries.
type Lorebook struct {
	ID        string  `json:"id"`
	WorldID   string  `json:"worldId"`
	Name      string  `json:"name"`
	Enabled   bool    `json:"enabled"`
	ScanDepth int     `json:"scanDepth"`
	Budget    int     `json:"budget"`
	Threshold float64 `json:"threshold"`
}

// LoreEntry is one world-info entry.
type LoreEntry struct {
	ID            string   `json:"id"`
	LorebookID    string   `json:"lorebookId"`
	Title         string   `json:"title"`
	Keys          []string `json:"keys"`
	SecondaryKeys []string `json:"secondaryKeys"`
	Logic         string   `json:"logic"`
	Content       string   `json:"content"`
	Constant      bool     `json:"constant"`
	Enabled       bool     `json:"enabled"`
	Position      string   `json:"position"`
	Order         int      `json:"order"`
	CaseSensitive bool     `json:"caseSensitive"`
	WholeWords    bool     `json:"wholeWords"`
	Semantic      bool     `json:"semantic"`
	// Place is '' until the background pass reads the entry, then "yes" or "no"; PlaceName
	// is what the map calls it. Both are read-only here: SetPlaceInfo writes them.
	Place     string `json:"place"`
	PlaceName string `json:"placeName"`
}

// Near is a place an entry's place is close to, and how long the way takes.
type Near struct {
	Name    string `json:"name"`
	Minutes int    `json:"minutes"`
}

// PlaceInfo is what is known about a lore entry as a place.
type PlaceInfo struct {
	IsPlace bool
	Name    string
	// Dir is a compass direction (n, ne, e, se, s, sw, w, nw) from the middle of the world,
	// or "".
	Dir  string
	Near []Near
	// Inside names the place it is a part of, or "".
	Inside string
}

// PlaceEntry is a lore entry known to be a place, with where it lies.
type PlaceEntry struct {
	LoreEntry
	Dir      string
	Near     []Near
	Inside   string
	MapState string
}

// CreateLorebook adds a book to a world.
func (s *Store) CreateLorebook(ctx context.Context, b Lorebook) (Lorebook, error) {
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" {
		return Lorebook{}, fmt.Errorf("lorebook name is empty")
	}
	id, err := newID(prefixLorebook)
	if err != nil {
		return Lorebook{}, err
	}
	b.ID = id
	now := time.Now().Unix()
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO lorebooks (id, world_id, name, enabled, scan_depth, budget, threshold, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.WorldID, b.Name, b.Enabled, b.ScanDepth, b.Budget, b.Threshold, now, now); err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return Lorebook{}, ErrNotFound
		}
		return Lorebook{}, fmt.Errorf("creating lorebook: %w", err)
	}
	return b, nil
}

// UpdateLorebook rewrites a book's settings.
func (s *Store) UpdateLorebook(ctx context.Context, b Lorebook) error {
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" {
		return fmt.Errorf("lorebook name is empty")
	}
	return s.affectOne(ctx, "updating lorebook",
		`UPDATE lorebooks SET name = ?, enabled = ?, scan_depth = ?, budget = ?, threshold = ?, updated_at = ? WHERE id = ?`,
		b.Name, b.Enabled, b.ScanDepth, b.Budget, b.Threshold, time.Now().Unix(), b.ID)
}

// DeleteLorebook removes a book and its entries.
func (s *Store) DeleteLorebook(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE characters SET lore_entry_id = ''
	     WHERE lore_entry_id IN (SELECT id FROM lore_entries WHERE lorebook_id = ?)`, id); err != nil {
		return fmt.Errorf("unlinking lorebook: %w", err)
	}
	return s.affectOne(ctx, "deleting lorebook", `DELETE FROM lorebooks WHERE id = ?`, id)
}

// Lorebook reads one book.
func (s *Store) Lorebook(ctx context.Context, id string) (Lorebook, error) {
	var b Lorebook
	err := s.db.QueryRowContext(ctx,
		`SELECT id, world_id, name, enabled, scan_depth, budget, threshold FROM lorebooks WHERE id = ?`, id).
		Scan(&b.ID, &b.WorldID, &b.Name, &b.Enabled, &b.ScanDepth, &b.Budget, &b.Threshold)
	if isNoRows(err) {
		return Lorebook{}, ErrNotFound
	}
	return b, err
}

// Lorebooks lists a world's books by name.
func (s *Store) Lorebooks(ctx context.Context, worldID string) ([]Lorebook, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, world_id, name, enabled, scan_depth, budget, threshold FROM lorebooks
		 WHERE world_id = ? ORDER BY name COLLATE NOCASE`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing lorebooks: %w", err)
	}
	defer rows.Close()
	out := []Lorebook{}
	for rows.Next() {
		var b Lorebook
		if err := rows.Scan(&b.ID, &b.WorldID, &b.Name, &b.Enabled, &b.ScanDepth, &b.Budget, &b.Threshold); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

const loreColumns = `id, lorebook_id, title, keys, secondary_keys, logic, content, constant, enabled,
	position, sort_order, case_sensitive, whole_words, semantic`

const loreReadColumns = loreColumns + `, place, place_name`

func scanLore(row interface{ Scan(...any) error }) (LoreEntry, error) {
	var e LoreEntry
	var keys, sec string
	err := row.Scan(&e.ID, &e.LorebookID, &e.Title, &keys, &sec, &e.Logic, &e.Content, &e.Constant, &e.Enabled,
		&e.Position, &e.Order, &e.CaseSensitive, &e.WholeWords, &e.Semantic, &e.Place, &e.PlaceName)
	e.Keys, e.SecondaryKeys = parseList(keys), parseList(sec)
	return e, err
}

// LoreEntries lists a book's entries in insertion order.
func (s *Store) LoreEntries(ctx context.Context, lorebookID string) ([]LoreEntry, error) {
	return s.loreQuery(ctx, `SELECT `+loreReadColumns+` FROM lore_entries WHERE lorebook_id = ? ORDER BY sort_order, rowid`, lorebookID)
}

// WorldLore lists the entries of a world's enabled books, by book then insertion order.
func (s *Store) WorldLore(ctx context.Context, worldID string) ([]LoreEntry, error) {
	return s.loreQuery(ctx,
		`SELECT e.id, e.lorebook_id, e.title, e.keys, e.secondary_keys, e.logic, e.content, e.constant, e.enabled,
		     e.position, e.sort_order, e.case_sensitive, e.whole_words, e.semantic, e.place, e.place_name
		 FROM lore_entries e JOIN lorebooks b ON b.id = e.lorebook_id
		 WHERE b.world_id = ? AND b.enabled = 1 ORDER BY b.name COLLATE NOCASE, e.sort_order, e.rowid`, worldID)
}

func (s *Store) loreQuery(ctx context.Context, q string, arg any) ([]LoreEntry, error) {
	rows, err := s.db.QueryContext(ctx, q, arg)
	if err != nil {
		return nil, fmt.Errorf("listing lore: %w", err)
	}
	defer rows.Close()
	out := []LoreEntry{}
	for rows.Next() {
		e, err := scanLore(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// LoreEntry reads one entry.
func (s *Store) LoreEntry(ctx context.Context, id string) (LoreEntry, error) {
	e, err := scanLore(s.db.QueryRowContext(ctx, `SELECT `+loreReadColumns+` FROM lore_entries WHERE id = ?`, id))
	if isNoRows(err) {
		return LoreEntry{}, ErrNotFound
	}
	return e, err
}

// SaveLoreEntry inserts an entry (empty ID) or rewrites one, dropping its vector when the
// content changed.
func (s *Store) SaveLoreEntry(ctx context.Context, e LoreEntry) (LoreEntry, error) {
	now := time.Now().Unix()
	if e.ID == "" {
		id, err := newID(prefixLoreEntry)
		if err != nil {
			return LoreEntry{}, err
		}
		e.ID = id
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO lore_entries (`+loreColumns+`, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			e.ID, e.LorebookID, e.Title, jsonList(e.Keys), jsonList(e.SecondaryKeys), e.Logic, e.Content, e.Constant,
			e.Enabled, e.Position, e.Order, e.CaseSensitive, e.WholeWords, e.Semantic, now, now)
		if err != nil {
			return LoreEntry{}, fmt.Errorf("creating lore entry: %w", err)
		}
		return e, nil
	}
	old, err := s.LoreEntry(ctx, e.ID)
	if err != nil {
		return LoreEntry{}, err
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE lore_entries SET title = ?, keys = ?, secondary_keys = ?, logic = ?, content = ?, constant = ?,
		     enabled = ?, position = ?, sort_order = ?, case_sensitive = ?, whole_words = ?, semantic = ?, updated_at = ?
		 WHERE id = ?`,
		e.Title, jsonList(e.Keys), jsonList(e.SecondaryKeys), e.Logic, e.Content, e.Constant, e.Enabled, e.Position,
		e.Order, e.CaseSensitive, e.WholeWords, e.Semantic, now, e.ID); err != nil {
		return LoreEntry{}, fmt.Errorf("updating lore entry: %w", err)
	}
	if old.Content != e.Content {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM lore_vectors WHERE entry_id = ?`, e.ID); err != nil {
			return LoreEntry{}, err
		}
		// New text may describe a different place, or none: read it again.
		if _, err := s.db.ExecContext(ctx, `UPDATE lore_entries SET place = '',
		     person = CASE WHEN person = 'dismissed' THEN person ELSE '' END WHERE id = ?`, e.ID); err != nil {
			return LoreEntry{}, err
		}
	}
	e.LorebookID = old.LorebookID
	return e, nil
}

// DeleteLoreEntry removes an entry.
func (s *Store) DeleteLoreEntry(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE characters SET lore_entry_id = '' WHERE lore_entry_id = ?`, id); err != nil {
		return fmt.Errorf("unlinking lore entry: %w", err)
	}
	return s.affectOne(ctx, "deleting lore entry", `DELETE FROM lore_entries WHERE id = ?`, id)
}

// LoreVectors returns the embeddings of a world's lore entries made by one model.
func (s *Store) LoreVectors(ctx context.Context, worldID, model string) (map[string][]float32, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT v.entry_id, v.vec FROM lore_vectors v JOIN lore_entries e ON e.id = v.entry_id
		 JOIN lorebooks b ON b.id = e.lorebook_id WHERE b.world_id = ? AND v.model = ?`, worldID, model)
	if err != nil {
		return nil, fmt.Errorf("listing lore vectors: %w", err)
	}
	defer rows.Close()
	out := map[string][]float32{}
	for rows.Next() {
		var id string
		var blob []byte
		if err := rows.Scan(&id, &blob); err != nil {
			return nil, err
		}
		out[id] = decodeVec(blob)
	}
	return out, rows.Err()
}

// SetLoreVector stores an entry's embedding.
func (s *Store) SetLoreVector(ctx context.Context, entryID, model string, vec []float32) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO lore_vectors (entry_id, model, vec) SELECT ?, ?, ? WHERE EXISTS (SELECT 1 FROM lore_entries WHERE id = ?)
		 ON CONFLICT (entry_id) DO UPDATE SET model = excluded.model, vec = excluded.vec`,
		entryID, model, encodeVec(vec), entryID)
	return err
}

// MissingLoreVectors lists semantic entries of a world with no embedding from model.
func (s *Store) MissingLoreVectors(ctx context.Context, worldID, model string, limit int) ([][2]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id, e.content FROM lore_entries e JOIN lorebooks b ON b.id = e.lorebook_id
		 LEFT JOIN lore_vectors v ON v.entry_id = e.id AND v.model = ?
		 WHERE b.world_id = ? AND e.semantic = 1 AND v.entry_id IS NULL LIMIT ?`, model, worldID, limit)
	if err != nil {
		return nil, fmt.Errorf("listing missing lore vectors: %w", err)
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var id, text string
		if err := rows.Scan(&id, &text); err != nil {
			return nil, err
		}
		out = append(out, [2]string{id, text})
	}
	return out, rows.Err()
}

// MeanwhileMark returns the scene the meanwhile pass last ran for and the clock then.
func (s *Store) MeanwhileMark(ctx context.Context, worldID string) (string, int, error) {
	var scene string
	var clock int
	err := s.db.QueryRowContext(ctx, `SELECT meanwhile_scene, meanwhile_clock FROM worlds WHERE id = ?`, worldID).Scan(&scene, &clock)
	if isNoRows(err) {
		return "", 0, ErrNotFound
	}
	return scene, clock, err
}

// EndedSceneCount provides a stable rotation for idle work, including
// scenes without messages. Retrying an interrupted pass keeps the same turn.
func (s *Store) EndedSceneCount(ctx context.Context, worldID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM scenes WHERE world_id = ? AND ended_at IS NOT NULL`, worldID).Scan(&n)
	return n, err
}

// SetMeanwhileMark records that the meanwhile pass ran for a scene at a clock.
func (s *Store) SetMeanwhileMark(ctx context.Context, worldID, sceneID string, clock int) error {
	return s.affectOne(ctx, "marking meanwhile",
		`UPDATE worlds SET meanwhile_scene = ?, meanwhile_clock = ? WHERE id = ?`, sceneID, clock, worldID)
}

// UnreadPlaces lists entries of a world's enabled books that the place pass has not read.
func (s *Store) UnreadPlaces(ctx context.Context, worldID string, limit int) ([]LoreEntry, error) {
	return s.loreQueryLimit(ctx,
		`SELECT e.id, e.lorebook_id, e.title, e.keys, e.secondary_keys, e.logic, e.content, e.constant, e.enabled,
		     e.position, e.sort_order, e.case_sensitive, e.whole_words, e.semantic, e.place, e.place_name
		 FROM lore_entries e JOIN lorebooks b ON b.id = e.lorebook_id
		 WHERE b.world_id = ? AND b.enabled = 1 AND e.enabled = 1 AND e.place = '' ORDER BY e.sort_order, e.rowid LIMIT ?`,
		worldID, limit)
}

func (s *Store) loreQueryLimit(ctx context.Context, q string, args ...any) ([]LoreEntry, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("listing lore: %w", err)
	}
	defer rows.Close()
	out := []LoreEntry{}
	for rows.Next() {
		e, err := scanLore(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// SetPlaceInfo records what the place pass learned about an entry.
func (s *Store) SetPlaceInfo(ctx context.Context, entryID string, p PlaceInfo) error {
	place := "no"
	if p.IsPlace {
		place = "yes"
	}
	near := p.Near
	if near == nil {
		near = []Near{}
	}
	raw, _ := json.Marshal(near)
	return s.affectOne(ctx, "recording place",
		`UPDATE lore_entries SET place = ?, place_name = ?, place_dir = ?, place_near = ?, place_inside = ? WHERE id = ?`,
		place, strings.TrimSpace(p.Name), p.Dir, string(raw), strings.TrimSpace(p.Inside), entryID)
}

// ForgetPlaceReadings has every entry of a world's enabled books read as a place again. What is
// on the map, and what the user took off it, stays so.
func (s *Store) ForgetPlaceReadings(ctx context.Context, worldID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE lore_entries SET place = '' WHERE enabled = 1 AND lorebook_id IN
		(SELECT id FROM lorebooks WHERE world_id = ? AND enabled = 1)`, worldID)
	return err
}

// PlaceEntries lists the entries of a world's enabled books known to be places.
func (s *Store) PlaceEntries(ctx context.Context, worldID string) ([]PlaceEntry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id, e.lorebook_id, e.title, e.keys, e.secondary_keys, e.logic, e.content, e.constant, e.enabled,
		     e.position, e.sort_order, e.case_sensitive, e.whole_words, e.semantic, e.place, e.place_name,
		     e.place_dir, e.place_near, e.place_inside, e.map_state
		 FROM lore_entries e JOIN lorebooks b ON b.id = e.lorebook_id
		 WHERE b.world_id = ? AND b.enabled = 1 AND e.enabled = 1 AND e.place = 'yes'
		 ORDER BY e.sort_order, e.rowid`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing places: %w", err)
	}
	defer rows.Close()
	out := []PlaceEntry{}
	for rows.Next() {
		var p PlaceEntry
		var keys, sec, near string
		if err := rows.Scan(&p.ID, &p.LorebookID, &p.Title, &keys, &sec, &p.Logic, &p.Content, &p.Constant, &p.Enabled,
			&p.Position, &p.Order, &p.CaseSensitive, &p.WholeWords, &p.Semantic, &p.Place, &p.PlaceName,
			&p.Dir, &near, &p.Inside, &p.MapState); err != nil {
			return nil, err
		}
		p.Keys, p.SecondaryKeys = parseList(keys), parseList(sec)
		if json.Unmarshal([]byte(near), &p.Near) != nil {
			p.Near = nil
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetMapState records whether an entry's place is on the map ('added'), was deleted by the
// user ('removed', never added again), or neither (”).
func (s *Store) SetMapState(ctx context.Context, entryID, state string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE lore_entries SET map_state = ? WHERE id = ?`, state, entryID)
	return err
}

// PlaceCounts reports how many of a world's enabled entries the place pass has read, how
// many of those are places, and how many of the places are neither on the map nor deleted
// from it.
func (s *Store) PlaceCounts(ctx context.Context, worldID string) (read, places, total, undrawn int, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(e.place <> ''), 0), COALESCE(SUM(e.place = 'yes'), 0), COUNT(*),
		     COALESCE(SUM(e.place = 'yes' AND e.map_state = ''), 0)
		 FROM lore_entries e JOIN lorebooks b ON b.id = e.lorebook_id
		 WHERE b.world_id = ? AND b.enabled = 1 AND e.enabled = 1`, worldID).Scan(&read, &places, &total, &undrawn)
	return
}

// LoreVectorCount reports how many of a world's semantic lore entries have an embedding from
// model, of all of them (in enabled books).
func (s *Store) LoreVectorCount(ctx context.Context, worldID, model string) (embedded, total int, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(v.entry_id IS NOT NULL), 0), COUNT(*)
		 FROM lore_entries e JOIN lorebooks b ON b.id = e.lorebook_id
		 LEFT JOIN lore_vectors v ON v.entry_id = e.id AND v.model = ?
		 WHERE b.world_id = ? AND b.enabled = 1 AND e.semantic = 1`, model, worldID).Scan(&embedded, &total)
	return
}

// DeleteWorldVectors drops every embedding of a world's events and lore, so they are made again.
func (s *Store) DeleteWorldVectors(ctx context.Context, worldID string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM event_vectors WHERE event_id IN (SELECT id FROM events WHERE world_id = ?)`, worldID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM lore_vectors WHERE entry_id IN (SELECT e.id FROM lore_entries e JOIN lorebooks b ON b.id = e.lorebook_id WHERE b.world_id = ?)`,
		worldID)
	return err
}
