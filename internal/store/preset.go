package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// StoredPreset is a preset row. Data is internal/preset.Preset as JSON; this package does not
// look inside it.
type StoredPreset struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Data           string `json:"-"`
	BuiltinVersion int    `json:"builtinVersion"`
	CreatedAt      int64  `json:"createdAt"`
	UpdatedAt      int64  `json:"updatedAt"`
}

const presetColumns = `id, name, data, builtin_version, created_at, updated_at`

func scanPreset(row interface{ Scan(...any) error }) (StoredPreset, error) {
	var p StoredPreset
	err := row.Scan(&p.ID, &p.Name, &p.Data, &p.BuiltinVersion, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

// CreatePreset stores a new preset.
func (s *Store) CreatePreset(ctx context.Context, name, data string, builtinVersion int) (StoredPreset, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return StoredPreset{}, fmt.Errorf("preset name is empty")
	}
	id, err := newID(prefixPreset)
	if err != nil {
		return StoredPreset{}, err
	}
	now := time.Now().Unix()
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO presets (`+presetColumns+`) VALUES (?, ?, ?, ?, ?, ?)`,
		id, name, data, builtinVersion, now, now); err != nil {
		return StoredPreset{}, fmt.Errorf("creating preset: %w", err)
	}
	return s.Preset(ctx, id)
}

// UpdatePreset rewrites a preset's name and data. builtinVersion follows the data: a reset to
// the built-in sets it, an ordinary edit keeps what was there.
func (s *Store) UpdatePreset(ctx context.Context, id, name, data string, builtinVersion int) (StoredPreset, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return StoredPreset{}, fmt.Errorf("preset name is empty")
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE presets SET name = ?, data = ?, builtin_version = ?, updated_at = ? WHERE id = ?`,
		name, data, builtinVersion, time.Now().Unix(), id)
	if err != nil {
		return StoredPreset{}, fmt.Errorf("updating preset: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return StoredPreset{}, ErrNotFound
	}
	return s.Preset(ctx, id)
}

// Preset reads one preset, or ErrNotFound.
func (s *Store) Preset(ctx context.Context, id string) (StoredPreset, error) {
	p, err := scanPreset(s.db.QueryRowContext(ctx, `SELECT `+presetColumns+` FROM presets WHERE id = ?`, id))
	if isNoRows(err) {
		return StoredPreset{}, ErrNotFound
	}
	if err != nil {
		return StoredPreset{}, fmt.Errorf("reading preset: %w", err)
	}
	return p, nil
}

// Presets lists every preset by name.
func (s *Store) Presets(ctx context.Context) ([]StoredPreset, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+presetColumns+` FROM presets ORDER BY name COLLATE NOCASE, created_at`)
	if err != nil {
		return nil, fmt.Errorf("listing presets: %w", err)
	}
	defer rows.Close()
	out := []StoredPreset{}
	for rows.Next() {
		p, err := scanPreset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeletePreset removes a preset.
func (s *Store) DeletePreset(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM presets WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting preset: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
