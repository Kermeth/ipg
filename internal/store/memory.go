package store

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

// Event origins.
const (
	OriginChat      = "chat"
	OriginManual    = "manual"
	OriginMeanwhile = "meanwhile"
	// OriginCard is backstory a tidied card brought, witnessed by its character alone.
	OriginCard = "card"
	// OriginSummary is a scene summary written from the scene's events; OriginSummaryEdited
	// is one the user has edited, which is never replaced.
	OriginSummary       = "summary"
	OriginSummaryEdited = "summaryEdited"
)

// IsSummary reports whether an origin is a scene summary's.
func IsSummary(origin string) bool { return origin == OriginSummary || origin == OriginSummaryEdited }

// Event is one remembered happening with who witnessed it.
type Event struct {
	ID         string   `json:"id"`
	WorldID    string   `json:"worldId"`
	WindowID   string   `json:"windowId"`
	SceneID    string   `json:"sceneId"`
	LocationID string   `json:"locationId"`
	FromIdx    int      `json:"fromIdx"`
	ToIdx      int      `json:"toIdx"`
	Clock      int      `json:"clock"`
	Kind       string   `json:"kind"`
	Importance int      `json:"importance"`
	Text       string   `json:"text"`
	Characters []string `json:"characters"`
	Keywords   []string `json:"keywords"`
	Persist    bool     `json:"persist"`
	Pinned     bool     `json:"pinned"`
	Origin     string   `json:"origin"`
	// Witnesses are character ids.
	Witnesses []string `json:"witnesses"`
	CreatedAt int64    `json:"createdAt"`
	edited    bool
}

// Edited reports whether a stored event has been rewritten by hand.
func (e Event) Edited() bool { return e.edited }

// NewEvent is an event to write. The store assigns the id.
type NewEvent struct {
	SceneID    string
	LocationID string
	FromIdx    int
	ToIdx      int
	Clock      int
	Kind       string
	Importance int
	Text       string
	Characters []string
	Keywords   []string
	Persist    bool
	Pinned     bool
	Origin     string
	Witnesses  []string
}

// Window is a stretch of messages extracted together.
type Window struct {
	ID      string `json:"id"`
	SceneID string `json:"sceneId"`
	FromIdx int    `json:"fromIdx"`
	ToIdx   int    `json:"toIdx"`
	Dirty   bool   `json:"dirty"`
}

// ExtractedIdx is the last message index extraction has read (-1 for none).
func (s *Store) ExtractedIdx(ctx context.Context, worldID string) (int, error) {
	var idx int
	err := s.db.QueryRowContext(ctx, `SELECT extracted_idx FROM worlds WHERE id = ?`, worldID).Scan(&idx)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return idx, err
}

// Windows lists a world's extraction windows in order.
func (s *Store) Windows(ctx context.Context, worldID string) ([]Window, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, scene_id, from_idx, to_idx, dirty FROM memory_windows WHERE world_id = ? ORDER BY from_idx`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing windows: %w", err)
	}
	defer rows.Close()
	out := []Window{}
	for rows.Next() {
		var w Window
		if err := rows.Scan(&w.ID, &w.SceneID, &w.FromIdx, &w.ToIdx, &w.Dirty); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// MarkWindowsDirty flags the windows holding a message index for extraction again.
// The summary and the arc pass of their scene go too, since its events will change; they are
// written again once they are extracted.
func (s *Store) MarkWindowsDirty(ctx context.Context, worldID string, idx int) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM events WHERE world_id = ? AND origin = ? AND scene_id IN
		   (SELECT scene_id FROM memory_windows WHERE world_id = ? AND from_idx <= ? AND to_idx >= ?)`,
		worldID, OriginSummary, worldID, idx, idx); err != nil {
		return fmt.Errorf("dropping stale summary: %w", err)
	}
	if err := deleteArcPasses(ctx, s.db, worldID,
		`scene_id IN (SELECT scene_id FROM memory_windows WHERE world_id = ? AND from_idx <= ? AND to_idx >= ?)`,
		worldID, idx, idx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE memory_windows SET dirty = 1 WHERE world_id = ? AND from_idx <= ? AND to_idx >= ?`, worldID, idx, idx)
	if err != nil {
		return fmt.Errorf("marking windows dirty: %w", err)
	}
	return nil
}

// DeleteWindow removes a window and, by cascade, its events.
func (s *Store) DeleteWindow(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM memory_windows WHERE id = ?`, id)
	return err
}

// SaveWindow writes the events extracted from a window. With windowID "" it creates the
// window and moves the world's extraction cursor to its end; with an existing (dirty) window
// it replaces that window's events and marks it clean. One transaction either way.
func (s *Store) SaveWindow(ctx context.Context, worldID, windowID, sceneID string, from, to int, events []NewEvent) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	if windowID == "" {
		if windowID, err = newID(prefixWindow); err != nil {
			return "", err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO memory_windows (id, world_id, scene_id, from_idx, to_idx, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			windowID, worldID, sceneID, from, to, now); err != nil {
			return "", fmt.Errorf("creating window: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE worlds SET extracted_idx = MAX(extracted_idx, ?) WHERE id = ?`, to, worldID); err != nil {
			return "", fmt.Errorf("advancing extraction: %w", err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE window_id = ?`, windowID); err != nil {
			return "", fmt.Errorf("clearing window: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE memory_windows SET dirty = 0 WHERE id = ?`, windowID); err != nil {
			return "", fmt.Errorf("cleaning window: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE world_id = ? AND scene_id = ? AND origin = ?`,
			worldID, sceneID, OriginSummary); err != nil {
			return "", fmt.Errorf("dropping stale summary: %w", err)
		}
		if err := deleteArcPasses(ctx, tx, worldID, `scene_id = ?`, sceneID); err != nil {
			return "", err
		}
	}
	for _, e := range events {
		if _, err := insertEvent(ctx, tx, worldID, windowID, e, now); err != nil {
			return "", err
		}
	}
	return windowID, tx.Commit()
}

// SkipTo moves the extraction cursor past messages with nothing to extract.
func (s *Store) SkipTo(ctx context.Context, worldID string, idx int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE worlds SET extracted_idx = MAX(extracted_idx, ?) WHERE id = ?`, idx, worldID)
	return err
}

// AddEvent writes one event outside any window (by hand, or from the meanwhile pass).
func (s *Store) AddEvent(ctx context.Context, worldID string, e NewEvent) (string, error) {
	var id string
	err := s.Atomic(ctx, func(tx *Store) error {
		var err error
		id, err = insertEvent(ctx, tx.db, worldID, "", e, time.Now().Unix())
		return err
	})
	return id, err
}

func insertEvent(ctx context.Context, tx execer, worldID, windowID string, e NewEvent, now int64) (string, error) {
	id, err := newID(prefixEvent)
	if err != nil {
		return "", err
	}
	if e.Origin == "" {
		e.Origin = OriginChat
	}
	chars, keys := jsonList(e.Characters), jsonList(e.Keywords)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO events (id, world_id, window_id, scene_id, location_id, from_idx, to_idx, clock, kind,
		     importance, text, characters, keywords, persist, pinned, origin, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, worldID, nullable(windowID), e.SceneID, e.LocationID, e.FromIdx, e.ToIdx, e.Clock, e.Kind,
		e.Importance, e.Text, chars, keys, e.Persist, e.Pinned, e.Origin, now, now); err != nil {
		return "", fmt.Errorf("writing event: %w", err)
	}
	if err := writeWitnesses(ctx, tx, id, e.Witnesses); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO events_fts (event_id, text, keywords) VALUES (?, ?, ?)`,
		id, e.Text, strings.Join(append(append([]string{}, e.Keywords...), e.Characters...), " ")); err != nil {
		return "", fmt.Errorf("indexing event: %w", err)
	}
	return id, nil
}

func writeWitnesses(ctx context.Context, tx execer, eventID string, ids []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM event_witnesses WHERE event_id = ?`, eventID); err != nil {
		return err
	}
	for _, c := range ids {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO event_witnesses (event_id, character_id)
			 SELECT ?, id FROM characters WHERE id = ?`, eventID, c); err != nil {
			return fmt.Errorf("writing witness: %w", err)
		}
	}
	return nil
}

func jsonList(v []string) string {
	if v == nil {
		v = []string{}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// EventEdit is a hand edit of an event.
type EventEdit struct {
	Text       string
	Kind       string
	Importance int
	Persist    bool
	Pinned     bool
	Witnesses  []string
}

// UpdateEvent rewrites an event by hand. Its vector is dropped, so it is embedded again.
// Keep the edit distinguishable even if it happens in the second the event was created.
func (s *Store) UpdateEvent(ctx context.Context, id string, e EventEdit) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`UPDATE events SET text = ?, kind = ?, importance = ?, persist = ?, pinned = ?, updated_at = MAX(created_at + 1, ?) WHERE id = ?`,
		e.Text, e.Kind, e.Importance, e.Persist, e.Pinned, time.Now().Unix(), id)
	if err != nil {
		return fmt.Errorf("updating event: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := writeWitnesses(ctx, tx, id, e.Witnesses); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE events_fts SET text = ? WHERE event_id = ?`, e.Text, id); err != nil {
		return fmt.Errorf("reindexing event: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM event_vectors WHERE event_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteCardEvents removes the backstory a tidied card brought for one character.
func (s *Store) DeleteCardEvents(ctx context.Context, characterID string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM events WHERE origin = ? AND id IN (SELECT event_id FROM event_witnesses WHERE character_id = ?)`,
		OriginCard, characterID)
	if err != nil {
		return fmt.Errorf("deleting card events: %w", err)
	}
	return nil
}

// DeleteEvent removes an event.
func (s *Store) DeleteEvent(ctx context.Context, id string) error {
	return s.affectOne(ctx, "deleting event", `DELETE FROM events WHERE id = ?`, id)
}

const eventColumns = `e.id, e.world_id, COALESCE(e.window_id, ''), e.scene_id, e.location_id, e.from_idx,
	e.to_idx, e.clock, e.kind, e.importance, e.text, e.characters, e.keywords, e.persist, e.pinned,
	e.origin, e.created_at, e.updated_at > e.created_at`

// Events lists a world's events oldest first, with their witnesses.
func (s *Store) Events(ctx context.Context, worldID string) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+eventColumns+` FROM events e WHERE e.world_id = ? ORDER BY e.to_idx, e.created_at, e.rowid`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing events: %w", err)
	}
	defer rows.Close()
	out := []Event{}
	index := map[string]int{}
	for rows.Next() {
		var e Event
		var chars, keys string
		if err := rows.Scan(&e.ID, &e.WorldID, &e.WindowID, &e.SceneID, &e.LocationID, &e.FromIdx, &e.ToIdx,
			&e.Clock, &e.Kind, &e.Importance, &e.Text, &chars, &keys, &e.Persist, &e.Pinned, &e.Origin, &e.CreatedAt, &e.edited); err != nil {
			return nil, err
		}
		e.Characters, e.Keywords = parseList(chars), parseList(keys)
		e.Witnesses = []string{}
		index[e.ID] = len(out)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	wr, err := s.db.QueryContext(ctx,
		`SELECT w.event_id, w.character_id FROM event_witnesses w JOIN events e ON e.id = w.event_id
		 WHERE e.world_id = ?`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing witnesses: %w", err)
	}
	defer wr.Close()
	for wr.Next() {
		var ev, ch string
		if err := wr.Scan(&ev, &ch); err != nil {
			return nil, err
		}
		if i, ok := index[ev]; ok {
			out[i].Witnesses = append(out[i].Witnesses, ch)
		}
	}
	return out, wr.Err()
}

func parseList(s string) []string {
	var out []string
	if json.Unmarshal([]byte(s), &out) != nil || out == nil {
		return []string{}
	}
	return out
}

// EventStillKnown checks one piece of evidence immediately before saving
// an answer based on it. An edit, a dirty window or a removed witness makes
// the old wording unsafe to use.
func (s *Store) EventStillKnown(ctx context.Context, id, text string, witnesses []string) (bool, error) {
	if len(witnesses) == 0 {
		return false, nil
	}
	args := []any{id, text}
	for _, witness := range witnesses {
		args = append(args, witness)
	}
	args = append(args, len(witnesses))
	var ok bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM events e LEFT JOIN memory_windows w ON e.window_id = w.id
		WHERE e.id = ? AND e.text = ? AND COALESCE(w.dirty,0)=0
		 AND (SELECT COUNT(*) FROM event_witnesses ew WHERE ew.event_id=e.id
		      AND ew.character_id IN (`+marks(len(witnesses))+`))=?)`, args...).Scan(&ok)
	return ok, err
}

// SearchEvents runs an FTS5 query over a world's events, best match first.
func (s *Store) SearchEvents(ctx context.Context, worldID, query string, limit int) ([]string, error) {
	if strings.TrimSpace(query) == "" {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT f.event_id FROM events_fts f JOIN events e ON e.id = f.event_id
		 WHERE events_fts MATCH ? AND e.world_id = ? ORDER BY bm25(events_fts) LIMIT ?`, query, worldID, limit)
	if err != nil {
		return nil, fmt.Errorf("searching events: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Vectors returns a world's event embeddings made by one model.
func (s *Store) Vectors(ctx context.Context, worldID, model string) (map[string][]float32, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT v.event_id, v.vec FROM event_vectors v JOIN events e ON e.id = v.event_id
		 WHERE e.world_id = ? AND v.model = ?`, worldID, model)
	if err != nil {
		return nil, fmt.Errorf("listing vectors: %w", err)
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

// SetVector stores an event's embedding.
func (s *Store) SetVector(ctx context.Context, eventID, model string, vec []float32) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO event_vectors (event_id, model, dims, vec) SELECT ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM events WHERE id = ?)
		 ON CONFLICT (event_id) DO UPDATE SET model = excluded.model, dims = excluded.dims, vec = excluded.vec`,
		eventID, model, len(vec), encodeVec(vec), eventID)
	if err != nil {
		return fmt.Errorf("writing vector: %w", err)
	}
	return nil
}

// MissingVectors lists events with no embedding from model, oldest first: (id, text) pairs.
func (s *Store) MissingVectors(ctx context.Context, worldID, model string, limit int) ([][2]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id, e.text FROM events e LEFT JOIN event_vectors v ON v.event_id = e.id AND v.model = ?
		 WHERE e.world_id = ? AND v.event_id IS NULL ORDER BY e.to_idx LIMIT ?`, model, worldID, limit)
	if err != nil {
		return nil, fmt.Errorf("listing missing vectors: %w", err)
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

// VectorCount reports how many of a world's events have an embedding from model, of all.
func (s *Store) VectorCount(ctx context.Context, worldID, model string) (embedded, total int, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM event_vectors v JOIN events e ON e.id = v.event_id WHERE e.world_id = ? AND v.model = ?),
		        (SELECT COUNT(*) FROM events WHERE world_id = ?)`, worldID, model, worldID).Scan(&embedded, &total)
	return
}

func encodeVec(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return b
}

func decodeVec(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v
}

// WitnessesInRange lists the characters present for any message in [from, to] of a world:
// joined at or before to, and not gone before from. A presence that ended at index n covered
// messages before n.
func (s *Store) WitnessesInRange(ctx context.Context, worldID string, from, to int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT p.character_id FROM scene_presence p JOIN scenes sc ON sc.id = p.scene_id
		 WHERE sc.world_id = ? AND p.joined_idx <= ? AND (p.left_idx IS NULL OR p.left_idx > ?)`, worldID, to, from)
	if err != nil {
		return nil, fmt.Errorf("listing witnesses: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// LineWitnesses reports the NPCs allowed to read m as raw context. A
// whisper may be only one part of a window, but we have no per-line
// attribution within it. As for a story reply, require every event.
func (s *Store) LineWitnesses(ctx context.Context, m Message) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT p.character_id FROM scene_presence p
		 WHERE p.scene_id = ? AND p.joined_idx <= ? AND (p.left_idx IS NULL OR p.left_idx > ?)
		 AND NOT EXISTS (
		     SELECT 1 FROM events e
		     WHERE e.world_id = ? AND e.window_id IS NOT NULL AND e.to_idx >= ? AND e.from_idx <= ?
		     AND NOT EXISTS (
		         SELECT 1 FROM event_witnesses w
		         WHERE w.event_id = e.id AND w.character_id = p.character_id))`,
		m.SceneID, m.Idx, m.Idx, m.WorldID, m.Idx, m.Idx)
	if err != nil {
		return nil, fmt.Errorf("reading line witnesses: %w", err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		seen[id] = true
	}
	return seen, rows.Err()
}

// Suggestion is somebody or somewhere the story mentioned with no card or map entry.
type Suggestion struct {
	ID string `json:"id"`
	// Kind is person, place, or group or creature (suggested as lore, never as a character).
	Kind string `json:"kind"`
	// Name is empty for a person known only by Role ("innkeeper") at LocationID.
	Name       string `json:"name"`
	Role       string `json:"role"`
	LocationID string `json:"locationId"`
	Note       string `json:"note"`
	MessageID  string `json:"messageId"`
	Status     string `json:"status"`
	// Mentions counts the memory windows that brought them up, Scenes the scenes; Nudged says
	// the chat has offered to make them a character.
	Mentions int  `json:"mentions"`
	Scenes   int  `json:"scenes"`
	Nudged   bool `json:"nudged"`
}

const suggestionColumns = `id, kind, name, role, location_id, note, message_id, status, mentions,
	(SELECT COUNT(*) FROM suggestion_scenes ss WHERE ss.suggestion_id = memory_suggestions.id), nudged`

func scanSuggestion(sc interface{ Scan(...any) error }, extra ...any) (Suggestion, error) {
	var g Suggestion
	err := sc.Scan(append([]any{&g.ID, &g.Kind, &g.Name, &g.Role, &g.LocationID, &g.Note, &g.MessageID, &g.Status,
		&g.Mentions, &g.Scenes, &g.Nudged}, extra...)...)
	return g, err
}

// AddSuggestion records a suggestion unless one with that name and kind exists (in any status:
// a dismissed suggestion stays dismissed).
func (s *Store) AddSuggestion(ctx context.Context, worldID, kind, name, note, messageID string) error {
	return addSuggestion(ctx, s.db, worldID, kind, name, "", "", note, messageID)
}

func addSuggestion(ctx context.Context, db execer, worldID, kind, name, role, locationID, note, messageID string) error {
	id, err := newID(prefixSuggestion)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx,
		`INSERT INTO memory_suggestions (id, world_id, kind, name, role, location_id, note, message_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		id, worldID, kind, name, role, locationID, note, messageID, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("adding suggestion: %w", err)
	}
	return nil
}

// PersonMention is one memory window bringing up somebody with no card: by Name, or, with no
// name, by Role at LocationID; or, with Kind group or creature, a band or a kind of creature
// by Name.
type PersonMention struct {
	WorldID    string
	Kind       string // "" is person
	Name       string
	Role       string
	LocationID string
	SceneID    string
	Note       string
	MessageID  string
	// Create makes a suggestion when none exists; without it only an existing one is counted.
	Create bool
	// Takes is an open role-only suggestion this named mention turns out to be (the caller
	// matched the role and the place); it is renamed when no suggestion has the name yet.
	Takes string
}

// MentionPerson records that a memory window brought up somebody with no card. An open
// suggestion for them counts one more mention, the scene, and points at the latest message;
// with Create, one is made when none exists. A named mention that Takes a role-only
// suggestion, while no suggestion has the name yet, renames it: the innkeeper turned out to
// be Bram. A dismissed or added suggestion is
// left alone. It returns the suggestion as it now stands, or ErrNotFound when there is none.
func (s *Store) MentionPerson(ctx context.Context, m PersonMention) (Suggestion, error) {
	m.Name, m.Role = strings.TrimSpace(m.Name), strings.TrimSpace(m.Role)
	if m.Kind == "" {
		m.Kind = "person"
	}
	if m.Kind != "person" {
		m.Role, m.Takes = "", ""
	}
	if m.Name == "" && (m.Kind != "person" || m.Role == "" || m.LocationID == "") {
		return Suggestion{}, ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Suggestion{}, err
	}
	defer tx.Rollback()
	find := func() (Suggestion, error) {
		if m.Name != "" {
			return scanSuggestion(tx.QueryRowContext(ctx, `SELECT `+suggestionColumns+` FROM memory_suggestions
				WHERE world_id = ? AND kind = ? AND lower(name) = lower(?)`, m.WorldID, m.Kind, m.Name))
		}
		return scanSuggestion(tx.QueryRowContext(ctx, `SELECT `+suggestionColumns+` FROM memory_suggestions
			WHERE world_id = ? AND kind = 'person' AND name = '' AND lower(role) = lower(?) AND location_id = ?`,
			m.WorldID, m.Role, m.LocationID))
	}
	g, err := find()
	if isNoRows(err) && m.Name != "" && m.Takes != "" {
		// Named at last: the role-only suggestion the caller matched becomes them.
		if _, err := tx.ExecContext(ctx, `UPDATE memory_suggestions SET name = ?,
			role = CASE WHEN ? = '' THEN role ELSE ? END
			WHERE id = ? AND world_id = ? AND name = '' AND status = 'open'`,
			m.Name, m.Role, m.Role, m.Takes, m.WorldID); err != nil {
			return Suggestion{}, fmt.Errorf("naming a role: %w", err)
		}
		g, err = find()
	}
	switch {
	case isNoRows(err) && m.Create:
		if err := addSuggestion(ctx, tx, m.WorldID, m.Kind, m.Name, m.Role, m.LocationID, m.Note, m.MessageID); err != nil {
			return Suggestion{}, err
		}
		if g, err = find(); err != nil {
			return Suggestion{}, err
		}
	case isNoRows(err):
		return Suggestion{}, ErrNotFound
	case err != nil:
		return Suggestion{}, err
	default:
		if g.Status == "open" {
			if _, err := tx.ExecContext(ctx, `UPDATE memory_suggestions SET mentions = mentions + 1, message_id = ?,
				role = CASE WHEN role = '' THEN ? ELSE role END,
				location_id = CASE WHEN location_id = '' THEN ? ELSE location_id END,
				note = CASE WHEN note = '' THEN ? ELSE note END WHERE id = ?`,
				m.MessageID, m.Role, m.LocationID, m.Note, g.ID); err != nil {
				return Suggestion{}, fmt.Errorf("counting a mention: %w", err)
			}
		}
	}
	if g.Status == "open" && m.SceneID != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO suggestion_scenes (suggestion_id, scene_id) VALUES (?, ?)
			ON CONFLICT DO NOTHING`, g.ID, m.SceneID); err != nil {
			return Suggestion{}, fmt.Errorf("counting a scene: %w", err)
		}
	}
	if g, err = find(); err != nil {
		return Suggestion{}, err
	}
	return g, tx.Commit()
}

// SetSuggestionNudged records that the chat has offered to make a suggested person a character.
func (s *Store) SetSuggestionNudged(ctx context.Context, id string) error {
	return s.affectOne(ctx, "updating suggestion", `UPDATE memory_suggestions SET nudged = 1 WHERE id = ?`, id)
}

// Suggestions lists a world's open suggestions.
func (s *Store) Suggestions(ctx context.Context, worldID string) ([]Suggestion, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+suggestionColumns+` FROM memory_suggestions
		 WHERE world_id = ? AND status = 'open' ORDER BY created_at, rowid`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing suggestions: %w", err)
	}
	defer rows.Close()
	out := []Suggestion{}
	for rows.Next() {
		g, err := scanSuggestion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// SuggestedNames are the names ever suggested of a kind, whatever became of them.
func (s *Store) SuggestedNames(ctx context.Context, worldID, kind string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT name FROM memory_suggestions WHERE world_id = ? AND kind = ? AND name <> ''`, worldID, kind)
	if err != nil {
		return nil, fmt.Errorf("listing suggested names: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Suggestion reads one suggestion with the world it belongs to.
func (s *Store) Suggestion(ctx context.Context, id string) (Suggestion, string, error) {
	var world string
	g, err := scanSuggestion(s.db.QueryRowContext(ctx,
		`SELECT `+suggestionColumns+`, world_id FROM memory_suggestions WHERE id = ?`, id), &world)
	if isNoRows(err) {
		return Suggestion{}, "", ErrNotFound
	}
	return g, world, err
}

// SetSuggestionStatus marks a suggestion dismissed or added.
func (s *Store) SetSuggestionStatus(ctx context.Context, id, status string) error {
	return s.affectOne(ctx, "updating suggestion", `UPDATE memory_suggestions SET status = ? WHERE id = ?`, status, id)
}

// EventWorld returns the world an event belongs to, or ErrNotFound.
func (s *Store) EventWorld(ctx context.Context, id string) (string, error) {
	var w string
	err := s.db.QueryRowContext(ctx, `SELECT world_id FROM events WHERE id = ?`, id).Scan(&w)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	return w, err
}

// DeleteSceneSummary drops a scene's summary unless the user edited it, and its arc pass;
// the background run writes them again.
func (s *Store) DeleteSceneSummary(ctx context.Context, worldID, sceneID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM events WHERE world_id = ? AND scene_id = ? AND origin = ?`,
		worldID, sceneID, OriginSummary)
	if err != nil {
		return fmt.Errorf("dropping summary: %w", err)
	}
	return deleteArcPasses(ctx, s.db, worldID, `scene_id = ?`, sceneID)
}

// EventOrigin is an event's scene and origin.
func (s *Store) EventOrigin(ctx context.Context, id string) (sceneID, origin string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT scene_id, origin FROM events WHERE id = ?`, id).Scan(&sceneID, &origin)
	if isNoRows(err) {
		return "", "", ErrNotFound
	}
	return sceneID, origin, err
}

// SetEventOrigin changes where an event says it came from (a summary edited by hand).
func (s *Store) SetEventOrigin(ctx context.Context, id, origin string) error {
	return s.affectOne(ctx, "setting event origin", `UPDATE events SET origin = ? WHERE id = ?`, origin, id)
}

// SceneSpan is an ended scene and the messages it holds.
type SceneSpan struct {
	ID         string
	LocationID string
	FromIdx    int
	ToIdx      int
}

// EndedScenes lists a world's ended scenes that have messages, oldest first.
func (s *Store) EndedScenes(ctx context.Context, worldID string) ([]SceneSpan, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT s.id, COALESCE(s.location_id, ''), MIN(m.idx), MAX(m.idx)
		 FROM scenes s JOIN messages m ON m.scene_id = s.id
		 WHERE s.world_id = ? AND s.ended_at IS NOT NULL
		 GROUP BY s.id ORDER BY MIN(m.idx)`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing ended scenes: %w", err)
	}
	defer rows.Close()
	var out []SceneSpan
	for rows.Next() {
		var sp SceneSpan
		if err := rows.Scan(&sp.ID, &sp.LocationID, &sp.FromIdx, &sp.ToIdx); err != nil {
			return nil, err
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

// AddWitness makes a character a witness of events of their world, as when somebody the story
// knew only by a role gets a card: they remember what they were there for. Events already
// witnessed by them are left as they are.
func (s *Store) AddWitness(ctx context.Context, characterID string, eventIDs []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range eventIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO event_witnesses (event_id, character_id)
			SELECT e.id, c.id FROM events e JOIN characters c ON c.world_id = e.world_id
			WHERE e.id = ? AND c.id = ? ON CONFLICT DO NOTHING`, id, characterID); err != nil {
			return fmt.Errorf("adding a witness: %w", err)
		}
	}
	return tx.Commit()
}
