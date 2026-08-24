package store

import (
	"context"
	"fmt"
)

// SetAbsent records that a character is not in this scene, whatever the transcript says.
//
// The presence approximation reads the scene's turns, so somebody who walked out three beats
// ago is still named there and still counts as present. This is the player correcting that,
// and it wins over the scan: the row is applied AFTER it, so a later beat mentioning them by
// name does not quietly put them back in the room.
//
// Idempotent. Removing somebody twice is one row, and a player clicking again is not an error.
func (s *Store) SetAbsent(ctx context.Context, sceneID, entityID string, atTurn int) error {
	if sceneID == "" || entityID == "" {
		return fmt.Errorf("scene and entity are required")
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO scene_absences (scene_id, entity_id, at_turn) VALUES (?, ?, ?)
		 ON CONFLICT (scene_id, entity_id) DO NOTHING`, sceneID, entityID, atTurn); err != nil {
		return fmt.Errorf("marking absent: %w", err)
	}
	return nil
}

// ClearAbsent puts a character back in the scene.
//
// The undo, and it is a real one: the row is deleted and the scan decides again from the
// transcript. Silent on a character who was never removed, for the same reason SetAbsent is
// silent on one who already was.
func (s *Store) ClearAbsent(ctx context.Context, sceneID, entityID string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM scene_absences WHERE scene_id = ? AND entity_id = ?`,
		sceneID, entityID); err != nil {
		return fmt.Errorf("clearing absence: %w", err)
	}
	return nil
}

// AbsentIn is who the player has taken out of this scene, as a set.
//
// A set rather than a slice because every caller is asking "is this one of them" while
// walking the cast, and the answer feeds a scan that runs on every turn.
func (s *Store) AbsentIn(ctx context.Context, sceneID string) (map[string]bool, error) {
	out := map[string]bool{}
	if sceneID == "" {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT entity_id FROM scene_absences WHERE scene_id = ?`, sceneID)
	if err != nil {
		return nil, fmt.Errorf("listing absences: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
