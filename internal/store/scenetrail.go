package store

import (
	"context"
	"fmt"
	"strings"
)

// SceneListing is one scene of the chat screen's trail.
type SceneListing struct {
	ID         string
	LocationID string
	Title      string
	Ended      bool
	FromIdx    int
	ToIdx      int
	// Story counts the scene's story messages (not journeys or roll lines, not hidden).
	Story int
	// Clock is the story time of its first message that has one, or -1.
	Clock int
}

// SceneList lists a world's scenes that have messages, oldest first.
func (s *Store) SceneList(ctx context.Context, worldID string) ([]SceneListing, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT s.id, COALESCE(s.location_id, ''), s.title, s.ended_at IS NOT NULL, MIN(m.idx), MAX(m.idx),
		        SUM(CASE WHEN m.role <> 'system' AND m.hidden = 0 THEN 1 ELSE 0 END),
		        COALESCE((SELECT m2.clock FROM messages m2 WHERE m2.scene_id = s.id AND m2.clock >= 0
		                  ORDER BY m2.idx LIMIT 1), -1)
		 FROM scenes s JOIN messages m ON m.scene_id = s.id
		 WHERE s.world_id = ?
		 GROUP BY s.id ORDER BY MIN(m.idx)`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing scenes: %w", err)
	}
	defer rows.Close()
	out := []SceneListing{}
	for rows.Next() {
		var l SceneListing
		if err := rows.Scan(&l.ID, &l.LocationID, &l.Title, &l.Ended, &l.FromIdx, &l.ToIdx, &l.Story, &l.Clock); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// SetSceneTitle names a scene.
func (s *Store) SetSceneTitle(ctx context.Context, sceneID, title string) error {
	return s.affectOne(ctx, "naming scene", `UPDATE scenes SET title = ? WHERE id = ?`, strings.TrimSpace(title), sceneID)
}

// SceneTitle reads a scene's title ("" when it has none).
func (s *Store) SceneTitle(ctx context.Context, sceneID string) (string, error) {
	var t string
	err := s.db.QueryRowContext(ctx, `SELECT title FROM scenes WHERE id = ?`, sceneID).Scan(&t)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	return t, err
}

// LatestSceneMessages returns a scene's last limit messages, oldest first.
func (s *Store) LatestSceneMessages(ctx context.Context, sceneID string, limit int) ([]Message, error) {
	return s.messagesArgs(ctx,
		`SELECT * FROM (SELECT `+messageColumns+` FROM messages WHERE scene_id = ? ORDER BY idx DESC LIMIT ?) ORDER BY idx`,
		sceneID, limit)
}

// SceneMessagesBefore returns up to limit messages of a scene with an index below before,
// oldest first.
func (s *Store) SceneMessagesBefore(ctx context.Context, sceneID string, before, limit int) ([]Message, error) {
	return s.messagesArgs(ctx,
		`SELECT * FROM (SELECT `+messageColumns+` FROM messages WHERE scene_id = ? AND idx < ? ORDER BY idx DESC LIMIT ?) ORDER BY idx`,
		sceneID, before, limit)
}

// LatestSceneStory returns a scene's last limit story messages (not journeys or roll lines,
// not hidden), oldest first.
func (s *Store) LatestSceneStory(ctx context.Context, sceneID string, limit int) ([]Message, error) {
	return s.messagesArgs(ctx,
		`SELECT * FROM (SELECT `+messageColumns+` FROM messages WHERE scene_id = ? AND role <> 'system' AND hidden = 0
		 ORDER BY idx DESC LIMIT ?) ORDER BY idx`,
		sceneID, limit)
}

// LocationStory returns the first and the last story messages told at a place, over every scene
// there, oldest first.
func (s *Store) LocationStory(ctx context.Context, locationID string, first, last int) ([]Message, error) {
	const at = `SELECT ` + messageColumns + ` FROM messages WHERE scene_id IN (SELECT id FROM scenes WHERE location_id = ?)
		 AND role <> 'system' AND hidden = 0 ORDER BY idx`
	return s.messagesArgs(ctx,
		`SELECT * FROM (SELECT * FROM (`+at+` LIMIT ?) UNION SELECT * FROM (`+at+` DESC LIMIT ?)) ORDER BY idx`,
		locationID, first, locationID, last)
}

// CountSceneMessages counts a scene's messages.
func (s *Store) CountSceneMessages(ctx context.Context, sceneID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE scene_id = ?`, sceneID).Scan(&n)
	return n, err
}

// SceneSummary returns the text of a scene's summary, or "" when it has none.
func (s *Store) SceneSummary(ctx context.Context, worldID, sceneID string) (string, error) {
	var text string
	err := s.db.QueryRowContext(ctx,
		`SELECT text FROM events WHERE world_id = ? AND scene_id = ? AND origin IN (?, ?) ORDER BY created_at DESC LIMIT 1`,
		worldID, sceneID, OriginSummary, OriginSummaryEdited).Scan(&text)
	if isNoRows(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading scene summary: %w", err)
	}
	return text, nil
}
