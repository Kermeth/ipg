package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Expression names one of a character's portraits by expression, at the version the
// frontend caches it under.
type Expression struct {
	Label   string `json:"label"`
	Version int    `json:"version"`
	// Sprite says the whole picture is kept for the stage, not only the avatar crop.
	Sprite bool `json:"sprite"`
}

// expressionsColumn lists a character's expressions as JSON, inside a SELECT over characters.
const expressionsColumn = `COALESCE((SELECT json_group_array(json_object('label', e.label, 'version', e.version,
	'sprite', json(CASE WHEN e.sprite IS NULL THEN 'false' ELSE 'true' END)))
	FROM (SELECT label, version, sprite FROM character_expressions WHERE character_id = characters.id ORDER BY label) e), '[]')`

func parseExpressions(s string) []Expression {
	var out []Expression
	if json.Unmarshal([]byte(s), &out) != nil || out == nil {
		return []Expression{}
	}
	return out
}

// ExpressionImages are one expression's pictures: the avatar crop, and the whole sprite for
// the stage (nil when none is kept).
type ExpressionImages struct {
	Mime       string
	Avatar     []byte
	SpriteMime string
	Sprite     []byte
}

// SetExpression stores the pictures for one of a character's expressions, replacing any, and
// returns its new version.
func (s *Store) SetExpression(ctx context.Context, characterID, label string, img ExpressionImages) (int, error) {
	if len(img.Avatar) == 0 || label == "" {
		return 0, fmt.Errorf("expression is empty")
	}
	var sprite any
	if len(img.Sprite) > 0 {
		sprite = img.Sprite
	}
	var version int
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO character_expressions (character_id, label, image, mime, sprite, sprite_mime) VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT (character_id, label) DO UPDATE SET image = excluded.image, mime = excluded.mime,
		     sprite = excluded.sprite, sprite_mime = excluded.sprite_mime, version = character_expressions.version + 1
		 RETURNING version`, characterID, label, img.Avatar, img.Mime, sprite, img.SpriteMime).Scan(&version)
	if err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return 0, ErrNotFound
		}
		return 0, fmt.Errorf("storing expression: %w", err)
	}
	return version, nil
}

// DeleteExpression removes one of a character's expressions; a missing one is no error.
func (s *Store) DeleteExpression(ctx context.Context, characterID, label string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM character_expressions WHERE character_id = ? AND label = ?`, characterID, label)
	return err
}

// ExpressionImage returns one expression's image, or ErrNotFound.
func (s *Store) ExpressionImage(ctx context.Context, characterID, label string) (string, []byte, error) {
	var mime string
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT mime, image FROM character_expressions WHERE character_id = ? AND label = ?`,
		characterID, label).Scan(&mime, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil {
		return "", nil, fmt.Errorf("loading expression: %w", err)
	}
	return mime, data, nil
}

// ExpressionSprite returns one expression's whole sprite, or ErrNotFound when none is kept.
func (s *Store) ExpressionSprite(ctx context.Context, characterID, label string) (string, []byte, error) {
	var mime string
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT sprite_mime, sprite FROM character_expressions
		WHERE character_id = ? AND label = ? AND sprite IS NOT NULL`, characterID, label).Scan(&mime, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil {
		return "", nil, fmt.Errorf("loading sprite: %w", err)
	}
	return mime, data, nil
}

// SetStageImage keeps a character's main picture whole for the stage (nil clears it). Call it
// before SetPortrait, whose version bump tells caches about both.
func (s *Store) SetStageImage(ctx context.Context, characterID, mime string, data []byte) error {
	var v any
	if len(data) > 0 {
		v = data
	}
	_, err := s.db.ExecContext(ctx, `UPDATE characters SET stage_image = ?, stage_mime = ? WHERE id = ?`, v, mime, characterID)
	return err
}

// StageImage returns a character's whole main picture, or ErrNotFound when none is kept.
func (s *Store) StageImage(ctx context.Context, characterID string) (string, []byte, error) {
	var mime string
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT stage_mime, stage_image FROM characters WHERE id = ? AND stage_image IS NOT NULL`,
		characterID).Scan(&mime, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil {
		return "", nil, fmt.Errorf("loading stage image: %w", err)
	}
	return mime, data, nil
}

// SetExpressionLinks records the expression images a character's card links to.
func (s *Store) SetExpressionLinks(ctx context.Context, characterID string, links map[string]string) error {
	if links == nil {
		links = map[string]string{}
	}
	raw, _ := json.Marshal(links)
	res, err := s.db.ExecContext(ctx, `UPDATE characters SET expression_links = ? WHERE id = ?`, string(raw), characterID)
	if err != nil {
		return fmt.Errorf("storing expression links: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetMessageMood records the mood a message's speaker was in once a tracker pass read it.
func (s *Store) SetMessageMood(ctx context.Context, messageID, mood string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE messages SET mood = ? WHERE id = ?`, mood, messageID)
	return err
}
