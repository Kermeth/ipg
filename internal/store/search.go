package store

import (
	"context"
	"fmt"
)

// FoundMessage is a story line a search matched.
type FoundMessage struct {
	ID          string
	SceneID     string
	Idx         int
	Role        string
	SpeakerName string
	Content     string
}

// SearchMessages returns the latest story lines whose text match accepts, newest first, and
// whether there are more than limit. It reads the transcript a row at a time, back to the
// limit: only for a search the user asked for, never on a turn.
func (s *Store) SearchMessages(ctx context.Context, worldID string, limit int, match func(string) bool) ([]FoundMessage, bool, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, scene_id, idx, role, speaker_name, content FROM messages
		 WHERE world_id = ? AND role <> ? ORDER BY idx DESC`, worldID, RoleSystem)
	if err != nil {
		return nil, false, fmt.Errorf("searching messages: %w", err)
	}
	defer rows.Close()
	var out []FoundMessage
	for rows.Next() {
		var m FoundMessage
		if err := rows.Scan(&m.ID, &m.SceneID, &m.Idx, &m.Role, &m.SpeakerName, &m.Content); err != nil {
			return nil, false, fmt.Errorf("scanning message: %w", err)
		}
		if !match(m.Content) {
			continue
		}
		if len(out) == limit {
			return out, true, nil
		}
		out = append(out, m)
	}
	return out, false, rows.Err()
}
