package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// WorldTick is one pass of the world moving on its own.
type WorldTick struct {
	ID         string `json:"id"`
	CampaignID string `json:"campaignId"`
	AtTurn     int    `json:"atTurn"`
	SceneID    string `json:"sceneId"`
	Elapsed    string `json:"elapsed"`
	Moved      int    `json:"moved"`
	Skipped    int    `json:"skipped"`
	ErrorCode  string `json:"errorCode"`
}

// NoWorldTick is the sentinel for a campaign whose world has never moved on its own.
//
// -1 rather than 0, and rollup.go's lastCovered is where that number comes from and why: turn
// zero is a real turn, so `> 0` would silently skip the first scene of every campaign.
const NoWorldTick = -1

// LogWorldTick records a pass, including one that failed.
//
// A failure is logged and does not move the counter — see LastWorldTick — so the record says
// what happened while the budget behaves as though it had not run. That is the fold's property:
// a pass that loses nothing should retry itself rather than raise an alarm.
func (s *Store) LogWorldTick(ctx context.Context, t WorldTick) error {
	id, err := newID(prefixTurn)
	if err != nil {
		return nil
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO world_tick_log (id, campaign_id, at_turn, scene_id, elapsed, moved,
		                             skipped, error_code)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, t.CampaignID, t.AtTurn, t.SceneID, t.Elapsed, t.Moved, t.Skipped, t.ErrorCode,
	); err != nil {
		return fmt.Errorf("logging world tick: %w", err)
	}
	return nil
}

// LastWorldTick is the turn of the newest pass that actually RAN, or NoWorldTick.
//
// `error_code = ”` in the WHERE clause is the whole design. A close where the model was
// unreachable leaves a row for the record and leaves the counter where it was, so the next close
// fires rather than the campaign silently skipping its turn in the rotation.
func (s *Store) LastWorldTick(ctx context.Context, campaignID string) (int, error) {
	var at sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT MAX(at_turn) FROM world_tick_log WHERE campaign_id = ? AND error_code = ''`,
		campaignID).Scan(&at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return NoWorldTick, fmt.Errorf("reading last world tick: %w", err)
	}
	if !at.Valid {
		return NoWorldTick, nil
	}
	return int(at.Int64), nil
}

// ClosedScenesSince counts the scenes that ended after a given turn.
//
// The trigger is derived from stored state rather than kept as a running count, which is what
// makes it idempotent with nothing to migrate and nothing to drift: the scenes are already
// there, the last successful tick is already there, and the difference is the answer.
//
// Strictly after, so the close that a tick ran on does not count towards the next one.
func (s *Store) ClosedScenesSince(ctx context.Context, campaignID string, afterTurn int) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM scenes
		  WHERE campaign_id = ? AND ended_turn IS NOT NULL AND ended_turn > ?`,
		campaignID, afterTurn).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting closed scenes: %w", err)
	}
	return n, nil
}

// WorldTicks lists recent passes, newest first, for the audit trail.
func (s *Store) WorldTicks(ctx context.Context, campaignID string, n int) ([]WorldTick, error) {
	if n <= 0 {
		return []WorldTick{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, campaign_id, at_turn, scene_id, elapsed, moved, skipped, error_code
		   FROM world_tick_log WHERE campaign_id = ?
		  ORDER BY at_turn DESC, id DESC LIMIT ?`, campaignID, n)
	if err != nil {
		return nil, fmt.Errorf("listing world ticks: %w", err)
	}
	defer rows.Close()

	out := []WorldTick{}
	for rows.Next() {
		var t WorldTick
		if err := rows.Scan(&t.ID, &t.CampaignID, &t.AtTurn, &t.SceneID, &t.Elapsed,
			&t.Moved, &t.Skipped, &t.ErrorCode); err != nil {
			return nil, fmt.Errorf("scanning world tick: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
