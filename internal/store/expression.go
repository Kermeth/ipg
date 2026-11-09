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
}

// expressionsColumn lists a character's expressions as JSON, inside a SELECT over characters.
const expressionsColumn = `COALESCE((SELECT json_group_array(json_object('label', e.label, 'version', e.version))
	FROM (SELECT label, version FROM character_expressions WHERE character_id = characters.id ORDER BY label) e), '[]')`

func parseExpressions(s string) []Expression {
	var out []Expression
	if json.Unmarshal([]byte(s), &out) != nil || out == nil {
		return []Expression{}
	}
	return out
}

// SetExpression stores the image for one of a character's expressions, replacing any, and
// returns its new version.
func (s *Store) SetExpression(ctx context.Context, characterID, label, mime string, data []byte) (int, error) {
	if len(data) == 0 || label == "" {
		return 0, fmt.Errorf("expression is empty")
	}
	var version int
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO character_expressions (character_id, label, image, mime) VALUES (?, ?, ?, ?)
		 ON CONFLICT (character_id, label) DO UPDATE SET image = excluded.image, mime = excluded.mime,
		     version = character_expressions.version + 1
		 RETURNING version`, characterID, label, data, mime).Scan(&version)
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
