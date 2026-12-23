package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Thread statuses.
const (
	// ThreadSeed is a rumour the off-screen world planted; the player has not heard it yet.
	ThreadSeed     = "seed"
	ThreadOpen     = "open"
	ThreadResolved = "resolved"
	ThreadFaded    = "faded"
)

// Thread origins.
const (
	ThreadFromStory = "story"
	ThreadByHand    = "hand"
	ThreadFromSeed  = "seed"
)

// Thread is an open story thread: a hook the player knows about.
type Thread struct {
	ID      string `json:"id"`
	WorldID string `json:"worldId"`
	Text    string `json:"text"`
	Note    string `json:"note"`
	Status  string `json:"status"`
	Origin  string `json:"origin"`
	// LocationID is the place it points at, or "".
	LocationID string `json:"locationId"`
	OpenedIdx  int    `json:"openedIdx"`
	TouchedIdx int    `json:"touchedIdx"`
	ClosedIdx  int    `json:"closedIdx"`
	CreatedAt  int64  `json:"createdAt"`
	UpdatedAt  int64  `json:"updatedAt"`
	// First message that may update a hand edit. Never copied into undo snapshots.
	EditedFrom int `json:"-"`
}

const threadColumns = `id, world_id, text, note, status, origin, location_id, opened_idx, touched_idx, closed_idx, created_at, updated_at, edited_from`

func scanThread(row interface{ Scan(...any) error }) (Thread, error) {
	var t Thread
	var loc sql.NullString
	err := row.Scan(&t.ID, &t.WorldID, &t.Text, &t.Note, &t.Status, &t.Origin, &loc, &t.OpenedIdx, &t.TouchedIdx, &t.ClosedIdx, &t.CreatedAt, &t.UpdatedAt, &t.EditedFrom)
	t.LocationID = loc.String
	return t, err
}

// Threads lists a world's threads, the most recently touched first.
func (s *Store) Threads(ctx context.Context, worldID string) ([]Thread, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+threadColumns+` FROM threads WHERE world_id = ? ORDER BY touched_idx DESC, created_at DESC, rowid DESC`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing threads: %w", err)
	}
	defer rows.Close()
	out := []Thread{}
	for rows.Next() {
		t, err := scanThread(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Thread reads one thread, or ErrNotFound.
func (s *Store) Thread(ctx context.Context, id string) (Thread, error) {
	t, err := scanThread(s.db.QueryRowContext(ctx, `SELECT `+threadColumns+` FROM threads WHERE id = ?`, id))
	if isNoRows(err) {
		return Thread{}, ErrNotFound
	}
	if err != nil {
		return Thread{}, fmt.Errorf("reading thread: %w", err)
	}
	return t, nil
}

// AddThread inserts a thread with a fresh id and returns it.
func (s *Store) AddThread(ctx context.Context, t Thread) (Thread, error) {
	t.Text = strings.TrimSpace(t.Text)
	if t.Text == "" {
		return Thread{}, fmt.Errorf("thread text is empty")
	}
	id, err := newID(prefixThread)
	if err != nil {
		return Thread{}, err
	}
	t.ID = id
	if t.Status == "" {
		t.Status = ThreadOpen
	}
	if t.Origin == "" {
		t.Origin = ThreadFromStory
	}
	if t.Origin == ThreadByHand {
		t.EditedFrom, err = s.NextIdx(ctx, t.WorldID)
		if err != nil {
			return Thread{}, err
		}
	}
	now := time.Now().UnixNano()
	t.CreatedAt, t.UpdatedAt = now, now
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO threads (`+threadColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.WorldID, t.Text, t.Note, t.Status, t.Origin, nullable(t.LocationID),
		t.OpenedIdx, t.TouchedIdx, t.ClosedIdx, t.CreatedAt, t.UpdatedAt, t.EditedFrom); err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return Thread{}, ErrNotFound
		}
		return Thread{}, fmt.Errorf("adding thread: %w", err)
	}
	return t, nil
}

// SetThread updates a thread without moving its hand-edit boundary.
func (s *Store) SetThread(ctx context.Context, t Thread) error {
	return s.setThread(ctx, t, false)
}

// SetEditedThread protects the current entry from earlier passes and their undo.
func (s *Store) SetEditedThread(ctx context.Context, t Thread) error {
	return s.setThread(ctx, t, true)
}

func (s *Store) setThread(ctx context.Context, t Thread, edited bool) error {
	err := s.affectOne(ctx, "writing thread",
		`UPDATE threads SET text = ?, note = ?, status = ?, origin = ?, location_id = ?, opened_idx = ?,
		     touched_idx = ?, closed_idx = ?, updated_at = ?,
		     edited_from = CASE WHEN ? THEN (SELECT message_counter FROM worlds WHERE id = threads.world_id)
		                        ELSE edited_from END WHERE id = ?`,
		t.Text, t.Note, t.Status, t.Origin, nullable(t.LocationID), t.OpenedIdx, t.TouchedIdx, t.ClosedIdx,
		time.Now().UnixNano(), edited, t.ID)
	if err != nil && strings.Contains(err.Error(), "FOREIGN KEY") {
		return ErrNotFound
	}
	return err
}

// DeleteThread removes a thread.
func (s *Store) DeleteThread(ctx context.Context, id string) error {
	return s.affectOne(ctx, "deleting thread", `DELETE FROM threads WHERE id = ?`, id)
}

// LatestIdx is the index of the world's latest message (-1 for an empty transcript).
func (s *Store) LatestIdx(ctx context.Context, worldID string) (int, error) {
	var counter int
	err := s.db.QueryRowContext(ctx, `SELECT message_counter FROM worlds WHERE id = ?`, worldID).Scan(&counter)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return counter - 1, err
}
