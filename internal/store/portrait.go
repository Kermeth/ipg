package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// SetPortrait stores a character's portrait and returns the new version.
//
// The version is bumped on every write and handed to the frontend, which caches decoded
// portraits by id and version. Without it a replaced portrait would keep showing the old face
// until the app restarted.
func (s *Store) SetPortrait(ctx context.Context, characterID, mime string, data []byte) (int, error) {
	if len(data) == 0 {
		return 0, fmt.Errorf("portrait is empty")
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE characters
		 SET portrait = ?, portrait_mime = ?, portrait_version = portrait_version + 1
		 WHERE id = ?`, data, mime, characterID)
	if err != nil {
		return 0, fmt.Errorf("storing portrait: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, ErrNotFound
	}

	var version int
	if err := s.db.QueryRowContext(ctx,
		`SELECT portrait_version FROM characters WHERE id = ?`, characterID).Scan(&version); err != nil {
		return 0, fmt.Errorf("reading portrait version: %w", err)
	}
	return version, nil
}

// ClearPortrait removes a character's portrait, still bumping the version so caches drop it.
func (s *Store) ClearPortrait(ctx context.Context, characterID string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE characters
		 SET portrait = NULL, portrait_mime = '', stage_image = NULL, stage_mime = '',
		     portrait_version = portrait_version + 1
		 WHERE id = ?`, characterID)
	if err != nil {
		return fmt.Errorf("clearing portrait: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Portrait returns a character's stored image, or empty values when they have none.
//
// A character without a portrait is not an error: most of the cast will never have one, and
// the caller renders initials instead.
func (s *Store) Portrait(ctx context.Context, characterID string) (string, []byte, error) {
	var (
		mime string
		data []byte
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT portrait_mime, portrait FROM characters WHERE id = ?`, characterID).Scan(&mime, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil {
		return "", nil, fmt.Errorf("loading portrait: %w", err)
	}
	return mime, data, nil
}
