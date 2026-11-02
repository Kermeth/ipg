package store

import (
	"context"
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

func scanLore(row interface{ Scan(...any) error }) (LoreEntry, error) {
	var e LoreEntry
	var keys, sec string
	err := row.Scan(&e.ID, &e.LorebookID, &e.Title, &keys, &sec, &e.Logic, &e.Content, &e.Constant, &e.Enabled,
		&e.Position, &e.Order, &e.CaseSensitive, &e.WholeWords, &e.Semantic)
	e.Keys, e.SecondaryKeys = parseList(keys), parseList(sec)
	return e, err
}

// LoreEntries lists a book's entries in insertion order.
func (s *Store) LoreEntries(ctx context.Context, lorebookID string) ([]LoreEntry, error) {
	return s.loreQuery(ctx, `SELECT `+loreColumns+` FROM lore_entries WHERE lorebook_id = ? ORDER BY sort_order, rowid`, lorebookID)
}

// WorldLore lists the entries of a world's enabled books, by book then insertion order.
func (s *Store) WorldLore(ctx context.Context, worldID string) ([]LoreEntry, error) {
	return s.loreQuery(ctx,
		`SELECT e.id, e.lorebook_id, e.title, e.keys, e.secondary_keys, e.logic, e.content, e.constant, e.enabled,
		     e.position, e.sort_order, e.case_sensitive, e.whole_words, e.semantic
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
	e, err := scanLore(s.db.QueryRowContext(ctx, `SELECT `+loreColumns+` FROM lore_entries WHERE id = ?`, id))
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
	}
	e.LorebookID = old.LorebookID
	return e, nil
}

// DeleteLoreEntry removes an entry.
func (s *Store) DeleteLoreEntry(ctx context.Context, id string) error {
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

// SetMeanwhileMark records that the meanwhile pass ran for a scene at a clock.
func (s *Store) SetMeanwhileMark(ctx context.Context, worldID, sceneID string, clock int) error {
	return s.affectOne(ctx, "marking meanwhile",
		`UPDATE worlds SET meanwhile_scene = ?, meanwhile_clock = ? WHERE id = ?`, sceneID, clock, worldID)
}
