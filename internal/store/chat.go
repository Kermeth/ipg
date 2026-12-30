package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// Message roles.
const (
	RolePlayer    = "player"
	RoleCharacter = "character"
	RoleNarrator  = "narrator"
	RoleSystem    = "system"
)

// Scene is a stretch of play at one place.
type Scene struct {
	ID         string `json:"id"`
	WorldID    string `json:"worldId"`
	LocationID string `json:"locationId"`
	StartedAt  int64  `json:"startedAt"`
	EndedAt    *int64 `json:"endedAt"`
}

// Message is one entry in the transcript with every swipe it has had.
type Message struct {
	ID          string   `json:"id"`
	WorldID     string   `json:"worldId"`
	SceneID     string   `json:"sceneId"`
	Idx         int      `json:"idx"`
	Role        string   `json:"role"`
	SpeakerID   string   `json:"speakerId"`
	SpeakerName string   `json:"speakerName"`
	Content     string   `json:"content"`
	Swipes      []string `json:"swipes"`
	ActiveSwipe int      `json:"activeSwipe"`
	Hidden      bool     `json:"hidden"`
	// Reasoning is what a thinking model wrote before its latest generation here.
	Reasoning string `json:"reasoning"`
	// Clock is the story time it was written at, or -1 from before the clock existed.
	Clock int `json:"clock"`
	// Mood is the speaker's tracked mood once a tracker pass read this message, or "".
	Mood      string `json:"mood"`
	CreatedAt int64  `json:"createdAt"`
}

// NewMessage is the input to AppendMessage. Swipes must hold at least one entry.
type NewMessage struct {
	WorldID     string
	SceneID     string
	Role        string
	SpeakerID   string
	SpeakerName string
	Swipes      []string
	ActiveSwipe int
	Reasoning   string
}

// OpenScene returns the world's open scene, starting one if there is none.
func (s *Store) OpenScene(ctx context.Context, worldID string) (Scene, error) {
	var sc Scene
	var loc sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, world_id, location_id, started_at FROM scenes WHERE world_id = ? AND ended_at IS NULL`,
		worldID).Scan(&sc.ID, &sc.WorldID, &loc, &sc.StartedAt)
	if err == nil {
		sc.LocationID = loc.String
		return sc, nil
	}
	if !isNoRows(err) {
		return Scene{}, fmt.Errorf("reading open scene: %w", err)
	}
	if _, err := s.World(ctx, worldID); err != nil {
		return Scene{}, err
	}
	id, err := newID(prefixScene)
	if err != nil {
		return Scene{}, err
	}
	// The screen asks for the view and the trackers of a new world at once, and both find no
	// scene: the one-open-scene index keeps the first insert, and the other reads it back.
	if _, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO scenes (id, world_id, started_at) VALUES (?, ?, ?)`,
		id, worldID, time.Now().Unix()); err != nil {
		return Scene{}, fmt.Errorf("starting scene: %w", err)
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT id, world_id, location_id, started_at FROM scenes WHERE world_id = ? AND ended_at IS NULL`,
		worldID).Scan(&sc.ID, &sc.WorldID, &loc, &sc.StartedAt); err != nil {
		return Scene{}, fmt.Errorf("reading open scene: %w", err)
	}
	sc.LocationID = loc.String
	return sc, nil
}

// StartScene ends the world's open scene, closing everyone's presence in it, and opens a new
// one at locationID ("" for nowhere in particular).
func (s *Store) StartScene(ctx context.Context, worldID, locationID string) (Scene, error) {
	id, err := newID(prefixScene)
	if err != nil {
		return Scene{}, err
	}
	now := time.Now().Unix()
	if err := s.Atomic(ctx, func(tx *Store) error { return tx.startScene(ctx, worldID, locationID, id, now) }); err != nil {
		return Scene{}, err
	}
	return Scene{ID: id, WorldID: worldID, LocationID: locationID, StartedAt: now}, nil
}

func (s *Store) startScene(ctx context.Context, worldID, locationID, id string, now int64) error {
	var counter int
	if err := s.db.QueryRowContext(ctx, `SELECT message_counter FROM worlds WHERE id = ?`, worldID).Scan(&counter); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return err
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE scene_presence SET left_idx = ?
		 WHERE left_idx IS NULL AND scene_id IN (SELECT id FROM scenes WHERE world_id = ? AND ended_at IS NULL)`,
		counter, worldID); err != nil {
		return fmt.Errorf("closing presence: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE scenes SET ended_at = ? WHERE world_id = ? AND ended_at IS NULL`, now, worldID); err != nil {
		return fmt.Errorf("ending scene: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO scenes (id, world_id, location_id, started_at) VALUES (?, ?, ?, ?)`,
		id, worldID, nullable(locationID), now); err != nil {
		return fmt.Errorf("starting scene: %w", err)
	}
	return nil
}

// SetSceneLocation says where a scene is taking place.
func (s *Store) SetSceneLocation(ctx context.Context, sceneID, locationID string) error {
	return s.affectOne(ctx, "locating scene", `UPDATE scenes SET location_id = ? WHERE id = ?`, nullable(locationID), sceneID)
}

// PresentIDs lists who is currently present in a scene, in the order they joined.
func (s *Store) PresentIDs(ctx context.Context, sceneID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT character_id FROM scene_presence WHERE scene_id = ? AND left_idx IS NULL ORDER BY joined_idx, rowid`,
		sceneID)
	if err != nil {
		return nil, fmt.Errorf("listing presence: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// WitnessedMessages returns just the indices a character was present for. A
// character can leave and return several times, even within the scene's tail.
func (s *Store) WitnessedMessages(ctx context.Context, worldID, characterID string, from, to int) (map[int]bool, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT m.idx FROM messages m
		 WHERE m.world_id = ? AND m.idx BETWEEN ? AND ? AND EXISTS (
		     SELECT 1 FROM scene_presence p WHERE p.scene_id = m.scene_id
		     AND p.character_id = ? AND p.joined_idx <= m.idx
		     AND (p.left_idx IS NULL OR p.left_idx > m.idx))`,
		worldID, from, to, characterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[int]bool{}
	for rows.Next() {
		var idx int
		if err := rows.Scan(&idx); err != nil {
			return nil, err
		}
		seen[idx] = true
	}
	return seen, rows.Err()
}

// PresenceChanges lists the message counters at which anyone joined or left a scene, in
// order: each is the index of the first message written after the change.
func (s *Store) PresenceChanges(ctx context.Context, sceneID string) ([]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT joined_idx FROM scene_presence WHERE scene_id = ?
		 UNION SELECT left_idx FROM scene_presence WHERE scene_id = ? AND left_idx IS NOT NULL
		 ORDER BY 1`, sceneID, sceneID)
	if err != nil {
		return nil, fmt.Errorf("listing presence changes: %w", err)
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var idx int
		if err := rows.Scan(&idx); err != nil {
			return nil, err
		}
		out = append(out, idx)
	}
	return out, rows.Err()
}

// Joined maps everyone currently present in a scene to the message counter they joined at.
func (s *Store) Joined(ctx context.Context, sceneID string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT character_id, joined_idx FROM scene_presence WHERE scene_id = ? AND left_idx IS NULL`, sceneID)
	if err != nil {
		return nil, fmt.Errorf("listing presence: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var idx int
		if err := rows.Scan(&id, &idx); err != nil {
			return nil, err
		}
		out[id] = idx
	}
	return out, rows.Err()
}

// SetPresence brings a character into a scene or sends them out, measured against the world's
// message counter so memory can later tell which messages they were there for. Idempotent.
func (s *Store) SetPresence(ctx context.Context, worldID, sceneID, characterID string, present bool) error {
	var counter int
	if err := s.db.QueryRowContext(ctx, `SELECT message_counter FROM worlds WHERE id = ?`, worldID).Scan(&counter); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return err
	}
	if present {
		_, err := s.db.ExecContext(ctx,
			`INSERT INTO scene_presence (scene_id, character_id, joined_idx)
			 SELECT ?, ?, ? WHERE NOT EXISTS (
			     SELECT 1 FROM scene_presence WHERE scene_id = ? AND character_id = ? AND left_idx IS NULL)
			 ON CONFLICT (scene_id, character_id, joined_idx) DO UPDATE SET left_idx = NULL`,
			// A conflict means they left and came back with no message in between: reopening
			// that row loses nothing, since they were away for no part of the transcript.
			sceneID, characterID, counter, sceneID, characterID)
		if err != nil {
			return fmt.Errorf("joining scene: %w", err)
		}
		return nil
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE scene_presence SET left_idx = ? WHERE scene_id = ? AND character_id = ? AND left_idx IS NULL`,
		counter, sceneID, characterID)
	if err != nil {
		return fmt.Errorf("leaving scene: %w", err)
	}
	return nil
}

const messageColumns = `id, world_id, scene_id, idx, role, COALESCE(speaker_id, ''), speaker_name,
	content, swipes, active_swipe, hidden, reasoning, COALESCE(clock, -1), mood, created_at`

func scanMessage(row interface{ Scan(...any) error }) (Message, error) {
	var m Message
	var swipes string
	if err := row.Scan(&m.ID, &m.WorldID, &m.SceneID, &m.Idx, &m.Role, &m.SpeakerID, &m.SpeakerName,
		&m.Content, &swipes, &m.ActiveSwipe, &m.Hidden, &m.Reasoning, &m.Clock, &m.Mood, &m.CreatedAt); err != nil {
		return Message{}, err
	}
	if json.Unmarshal([]byte(swipes), &m.Swipes) != nil || len(m.Swipes) == 0 {
		m.Swipes = []string{m.Content}
		m.ActiveSwipe = 0
	}
	return m, nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// AppendMessage writes the next message in a world, taking the next index from the world's
// counter in the same transaction.
func (s *Store) AppendMessage(ctx context.Context, in NewMessage) (Message, error) {
	var m Message
	err := s.Atomic(ctx, func(tx *Store) error {
		var err error
		m, err = tx.appendMessage(ctx, in)
		return err
	})
	if err != nil {
		return Message{}, err
	}
	return m, nil
}

func (s *Store) appendMessage(ctx context.Context, in NewMessage) (Message, error) {
	if len(in.Swipes) == 0 {
		return Message{}, fmt.Errorf("message has no text")
	}
	if in.ActiveSwipe < 0 || in.ActiveSwipe >= len(in.Swipes) {
		in.ActiveSwipe = 0
	}
	id, err := newID(prefixMessage)
	if err != nil {
		return Message{}, err
	}
	swipes, _ := json.Marshal(in.Swipes)

	var idx int
	if err := s.db.QueryRowContext(ctx,
		`UPDATE worlds SET message_counter = message_counter + 1, updated_at = ? WHERE id = ?
		 RETURNING message_counter - 1`, time.Now().Unix(), in.WorldID).Scan(&idx); err != nil {
		if isNoRows(err) {
			return Message{}, ErrNotFound
		}
		return Message{}, fmt.Errorf("advancing counter: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO messages (id, world_id, scene_id, idx, role, speaker_id, speaker_name, content,
		     swipes, active_swipe, reasoning, clock, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, (SELECT clock FROM worlds WHERE id = ?), ?)`,
		id, in.WorldID, in.SceneID, idx, in.Role, nullable(in.SpeakerID), in.SpeakerName,
		in.Swipes[in.ActiveSwipe], string(swipes), in.ActiveSwipe, in.Reasoning, in.WorldID, time.Now().Unix()); err != nil {
		return Message{}, fmt.Errorf("writing message: %w", err)
	}
	return s.Message(ctx, id)
}

// Message reads one message, or ErrNotFound.
func (s *Store) Message(ctx context.Context, id string) (Message, error) {
	m, err := scanMessage(s.db.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE id = ?`, id))
	if isNoRows(err) {
		return Message{}, ErrNotFound
	}
	if err != nil {
		return Message{}, fmt.Errorf("reading message: %w", err)
	}
	return m, nil
}

// SceneMessages returns a scene's transcript, oldest first.
func (s *Store) SceneMessages(ctx context.Context, sceneID string) ([]Message, error) {
	return s.messages(ctx, `SELECT `+messageColumns+` FROM messages WHERE scene_id = ? ORDER BY idx`, sceneID)
}

// WorldMessages returns a world's whole transcript across scenes, oldest first.
func (s *Store) WorldMessages(ctx context.Context, worldID string) ([]Message, error) {
	return s.messages(ctx, `SELECT `+messageColumns+` FROM messages WHERE world_id = ? ORDER BY idx`, worldID)
}

func (s *Store) messages(ctx context.Context, query string, arg any) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, fmt.Errorf("listing messages: %w", err)
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning message: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SetSwipes replaces a message's swipes and which one is active; content follows the active one.
func (s *Store) SetSwipes(ctx context.Context, id string, swipes []string, active int) (Message, error) {
	if len(swipes) == 0 {
		return Message{}, fmt.Errorf("message has no text")
	}
	if active < 0 || active >= len(swipes) {
		return Message{}, fmt.Errorf("swipe %d out of range", active)
	}
	raw, _ := json.Marshal(swipes)
	res, err := s.db.ExecContext(ctx,
		`UPDATE messages SET swipes = ?, active_swipe = ?, content = ? WHERE id = ?`,
		string(raw), active, swipes[active], id)
	if err != nil {
		return Message{}, fmt.Errorf("updating swipes: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Message{}, ErrNotFound
	}
	return s.Message(ctx, id)
}

// SetReasoning records the reasoning behind a message's latest generation.
func (s *Store) SetReasoning(ctx context.Context, id, reasoning string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE messages SET reasoning = ? WHERE id = ?`, reasoning, id)
	if err != nil {
		return fmt.Errorf("updating reasoning: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteMessage removes a message. The world's counter does not rewind.
func (s *Store) DeleteMessage(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM messages WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting message: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// HasMessages reports whether a world's transcript has anything in it.
func (s *Store) HasMessages(ctx context.Context, worldID string) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM messages WHERE world_id = ?)`, worldID).Scan(&ok)
	return ok, err
}

// Scene reads one scene, or ErrNotFound.
func (s *Store) Scene(ctx context.Context, id string) (Scene, error) {
	var sc Scene
	var loc sql.NullString
	var ended sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT id, world_id, location_id, started_at, ended_at FROM scenes WHERE id = ?`, id).
		Scan(&sc.ID, &sc.WorldID, &loc, &sc.StartedAt, &ended)
	if isNoRows(err) {
		return Scene{}, ErrNotFound
	}
	if err != nil {
		return Scene{}, fmt.Errorf("reading scene: %w", err)
	}
	sc.LocationID = loc.String
	if ended.Valid {
		sc.EndedAt = &ended.Int64
	}
	return sc, nil
}

// PendingRoll is a roll the player has been asked to make.
type PendingRoll struct {
	WorldID    string   `json:"worldId"`
	MessageID  string   `json:"messageId"`
	SpeakerID  string   `json:"speakerId"`
	Action     string   `json:"action"`
	Difficulty string   `json:"difficulty"`
	Tags       []string `json:"tags"`
}

// SetPendingRoll records the roll a reply stopped at, replacing any other in the world.
func (s *Store) SetPendingRoll(ctx context.Context, p PendingRoll) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO pending_rolls (world_id, message_id, speaker_id, action, difficulty, tags, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (world_id) DO UPDATE SET message_id = excluded.message_id, speaker_id = excluded.speaker_id,
		     action = excluded.action, difficulty = excluded.difficulty, tags = excluded.tags, created_at = excluded.created_at`,
		p.WorldID, p.MessageID, p.SpeakerID, p.Action, p.Difficulty, jsonList(p.Tags), time.Now().Unix())
	if err != nil {
		return fmt.Errorf("recording pending roll: %w", err)
	}
	return nil
}

// PendingRollOf returns the world's pending roll, or ErrNotFound.
func (s *Store) PendingRollOf(ctx context.Context, worldID string) (PendingRoll, error) {
	var p PendingRoll
	var tags string
	err := s.db.QueryRowContext(ctx,
		`SELECT world_id, message_id, speaker_id, action, difficulty, tags FROM pending_rolls WHERE world_id = ?`, worldID).
		Scan(&p.WorldID, &p.MessageID, &p.SpeakerID, &p.Action, &p.Difficulty, &tags)
	if isNoRows(err) {
		return PendingRoll{}, ErrNotFound
	}
	if err != nil {
		return PendingRoll{}, err
	}
	p.Tags = parseList(tags)
	return p, nil
}

// ClearPendingRoll drops the world's pending roll, if any.
func (s *Store) ClearPendingRoll(ctx context.Context, worldID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM pending_rolls WHERE world_id = ?`, worldID)
	return err
}

// NextIdx is the index the world's next message will take.
func (s *Store) NextIdx(ctx context.Context, worldID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT message_counter FROM worlds WHERE id = ?`, worldID).Scan(&n)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return n, err
}

// LatestMessages returns a world's last limit messages, oldest first.
func (s *Store) LatestMessages(ctx context.Context, worldID string, limit int) ([]Message, error) {
	return s.messagesArgs(ctx,
		`SELECT * FROM (SELECT `+messageColumns+` FROM messages WHERE world_id = ? ORDER BY idx DESC LIMIT ?) ORDER BY idx`,
		worldID, limit)
}

// MessagesBefore returns up to limit messages with an index below before, oldest first.
func (s *Store) MessagesBefore(ctx context.Context, worldID string, before, limit int) ([]Message, error) {
	return s.messagesArgs(ctx,
		`SELECT * FROM (SELECT `+messageColumns+` FROM messages WHERE world_id = ? AND idx < ? ORDER BY idx DESC LIMIT ?) ORDER BY idx`,
		worldID, before, limit)
}

// MessagesAfter returns up to limit messages with an index above after, oldest first.
func (s *Store) MessagesAfter(ctx context.Context, worldID string, after, limit int) ([]Message, error) {
	return s.messagesArgs(ctx,
		`SELECT `+messageColumns+` FROM messages WHERE world_id = ? AND idx > ? ORDER BY idx LIMIT ?`,
		worldID, after, limit)
}

// MessagesBetween returns the messages with an index in [from, to], oldest first.
func (s *Store) MessagesBetween(ctx context.Context, worldID string, from, to int) ([]Message, error) {
	return s.messagesArgs(ctx,
		`SELECT `+messageColumns+` FROM messages WHERE world_id = ? AND idx >= ? AND idx <= ? ORDER BY idx`,
		worldID, from, to)
}

// CountMessages counts a world's messages.
func (s *Store) CountMessages(ctx context.Context, worldID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE world_id = ?`, worldID).Scan(&n)
	return n, err
}

// StoryAfter returns the oldest unread story lines, using the same exclusions
// as CountStoryAfter. Gaps and journeys don't consume the limit.
func (s *Store) StoryAfter(ctx context.Context, worldID string, after, limit int) ([]Message, error) {
	return s.messagesArgs(ctx,
		`SELECT `+messageColumns+` FROM messages WHERE world_id = ? AND idx > ?
		 AND role <> 'system' AND hidden = 0 ORDER BY idx LIMIT ?`, worldID, after, limit)
}

// CountStoryAfter counts the story messages (not journeys, not hidden) after an index.
func (s *Store) CountStoryAfter(ctx context.Context, worldID string, after int) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM messages WHERE world_id = ? AND idx > ? AND role <> 'system' AND hidden = 0`,
		worldID, after).Scan(&n)
	return n, err
}

// Played says whether the player has written anything, in any world.
func (s *Store) Played(ctx context.Context) (bool, error) {
	var yes bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM messages WHERE role = 'player')`).Scan(&yes)
	return yes, err
}

func (s *Store) messagesArgs(ctx context.Context, query string, args ...any) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing messages: %w", err)
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning message: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MessageSpots is where everyone stood once the tracker pass had read up to a message, as
// recorded on it ("" when nothing was), in its raw JSON form, so undo can put it back.
func (s *Store) MessageSpots(ctx context.Context, messageID string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT spots FROM messages WHERE id = ?`, messageID).Scan(&v)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	return v, err
}

// SetMessageSpots records where everyone stood at a message (raw JSON, "" for nothing).
func (s *Store) SetMessageSpots(ctx context.Context, messageID, spots string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE messages SET spots = ? WHERE id = ?`, spots, messageID)
	return err
}

// SpotsFrom returns, for a scene's messages from idx from to to, where everyone stood: the
// record in force at from (the latest at or before it) and every later one up to to, oldest
// first, each a map of name to spot.
func (s *Store) SpotsFrom(ctx context.Context, sceneID string, from, to int) ([]map[string]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT idx, spots FROM messages WHERE scene_id = ? AND idx <= ? AND spots != '' ORDER BY idx DESC`, sceneID, to)
	if err != nil {
		return nil, fmt.Errorf("reading spots: %w", err)
	}
	defer rows.Close()
	var out []map[string]string
	for rows.Next() {
		var idx int
		var raw string
		if err := rows.Scan(&idx, &raw); err != nil {
			return nil, err
		}
		m := map[string]string{}
		if json.Unmarshal([]byte(raw), &m) == nil {
			out = append([]map[string]string{m}, out...)
		}
		if idx <= from {
			break
		}
	}
	return out, rows.Err()
}

// LeftBefore is the message counter a character last left a scene at, before the presence
// that began at joined, or -1 when they had never been in one.
func (s *Store) LeftBefore(ctx context.Context, worldID, characterID string, joined int) (int, error) {
	left := -1
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sp.left_idx), -1)
		 FROM scene_presence sp JOIN scenes sc ON sc.id = sp.scene_id
		 WHERE sc.world_id = ? AND sp.character_id = ? AND sp.left_idx <= ?`, worldID, characterID, joined).Scan(&left)
	if err != nil {
		return -1, fmt.Errorf("reading last leaving: %w", err)
	}
	return left, nil
}

// LastSeen is, for every character who has ever been in one of the world's scenes, the latest
// message index they were present at (their last leaving, or joining while still there).
func (s *Store) LastSeen(ctx context.Context, worldID string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT sp.character_id, MAX(COALESCE(sp.left_idx, sp.joined_idx))
		 FROM scene_presence sp JOIN scenes sc ON sc.id = sp.scene_id
		 WHERE sc.world_id = ? GROUP BY sp.character_id`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing last seen: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var idx int
		if err := rows.Scan(&id, &idx); err != nil {
			return nil, err
		}
		out[id] = idx
	}
	return out, rows.Err()
}
