package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNotFound is returned when a row does not exist. Callers map it to a coded error.
var ErrNotFound = errors.New("not found")

// World is one setting the player plays in: its map, cast, lore and memory hang off it.
type World struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Rules is what is always true in the world, one rule a line.
	Rules string `json:"rules"`
	Seed  uint64 `json:"seed"`
	// Clock is story time in minutes since 00:00 on day 1; CalendarStart is the date of day 1
	// (YYYY-MM-DD) or "".
	Clock         int    `json:"clock"`
	CalendarStart string `json:"calendarStart"`
	CreatedAt     int64  `json:"createdAt"`
	UpdatedAt     int64  `json:"updatedAt"`
}

const worldColumns = `id, name, description, rules, seed, clock, calendar_start, created_at, updated_at`

// CreateWorld inserts a world with a fresh seed.
func (s *Store) CreateWorld(ctx context.Context, name, description string) (World, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return World{}, fmt.Errorf("world name is empty")
	}
	id, err := newID(prefixWorld)
	if err != nil {
		return World{}, err
	}
	seed, err := newSeed()
	if err != nil {
		return World{}, err
	}
	now := time.Now().Unix()
	w := World{ID: id, Name: name, Description: strings.TrimSpace(description), Seed: seed, Clock: 8 * 60, CreatedAt: now, UpdatedAt: now}
	// SQLite integers are signed 64-bit; the seed round-trips through int64 bit-for-bit.
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO worlds (id, name, description, seed, clock, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		w.ID, w.Name, w.Description, int64(w.Seed), w.Clock, w.CreatedAt, w.UpdatedAt)
	if err != nil {
		return World{}, fmt.Errorf("creating world: %w", err)
	}
	return w, nil
}

// Worlds lists every world, most recently updated first.
func (s *Store) Worlds(ctx context.Context) ([]World, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+worldColumns+` FROM worlds ORDER BY updated_at DESC, name`)
	if err != nil {
		return nil, fmt.Errorf("listing worlds: %w", err)
	}
	defer rows.Close()
	out := []World{}
	for rows.Next() {
		var w World
		var seed int64
		if err := rows.Scan(&w.ID, &w.Name, &w.Description, &w.Rules, &seed, &w.Clock, &w.CalendarStart, &w.CreatedAt, &w.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scanning world: %w", err)
		}
		w.Seed = uint64(seed)
		out = append(out, w)
	}
	return out, rows.Err()
}

// World reads one world, or ErrNotFound.
func (s *Store) World(ctx context.Context, id string) (World, error) {
	var w World
	var seed int64
	err := s.db.QueryRowContext(ctx,
		`SELECT `+worldColumns+` FROM worlds WHERE id = ?`, id).
		Scan(&w.ID, &w.Name, &w.Description, &w.Rules, &seed, &w.Clock, &w.CalendarStart, &w.CreatedAt, &w.UpdatedAt)
	if isNoRows(err) {
		return World{}, ErrNotFound
	}
	if err != nil {
		return World{}, fmt.Errorf("reading world: %w", err)
	}
	w.Seed = uint64(seed)
	return w, nil
}

// UpdateWorld rewrites a world's name, description and rules. The seed never changes.
func (s *Store) UpdateWorld(ctx context.Context, id, name, description, rules string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("world name is empty")
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE worlds SET name = ?, description = ?, rules = ?, updated_at = ? WHERE id = ?`,
		name, strings.TrimSpace(description), strings.TrimSpace(rules), time.Now().Unix(), id)
	if err != nil {
		return fmt.Errorf("updating world: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteWorld removes a world. Child tables cascade once they exist.
func (s *Store) DeleteWorld(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM worlds WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting world: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetClock sets a world's story time and calendar. The caller validates calendarStart.
func (s *Store) SetClock(ctx context.Context, id string, minutes int, calendarStart string) error {
	return s.affectOne(ctx, "setting clock",
		`UPDATE worlds SET clock = ?, calendar_start = ?, clock_set_from = message_counter WHERE id = ?`,
		max(minutes, 0), calendarStart, id)
}

// ClockSetFrom is the first line after the last absolute clock setting.
// Relative advances, including travel, leave the boundary alone.
func (s *Store) ClockSetFrom(ctx context.Context, id string) (int, error) {
	var idx int
	err := s.db.QueryRowContext(ctx, `SELECT clock_set_from FROM worlds WHERE id = ?`, id).Scan(&idx)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return idx, err
}

// AdvanceClock moves a world's story time on by minutes (never below zero).
func (s *Store) AdvanceClock(ctx context.Context, id string, minutes int) error {
	return s.affectOne(ctx, "advancing clock",
		`UPDATE worlds SET clock = MAX(clock + ?, 0) WHERE id = ?`, minutes, id)
}
