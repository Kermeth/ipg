package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// PendingCheck is a check the player has been asked for and not yet rolled.
//
// The row exists between two halves of one beat. The referee has already decided the action
// kind, which tags apply and what each of the three bands costs; what has not happened is the
// dice. So everything here is a fact from before the roll, and nothing in it may be recomputed
// after the player has seen it — see the migration for why each column is written down rather
// than derived.
type PendingCheck struct {
	ID         string `json:"id"`
	CampaignID string `json:"campaignId"`
	SceneID    string `json:"sceneId"`
	// AtTurn is the turn index the roll will use, and the reason this table exists rather than
	// a recomputation. Rolls come from (seed, turn) with no persisted generator, so the dice
	// are already decided the moment this row is written — and the live counter cannot stand in
	// for it, because AppendTurn moves the counter and Travel appends a turn.
	AtTurn int `json:"atTurn"`
	// Input is what the player typed, kept for the second half's prompts. Their line is already
	// in the transcript by the time this row exists, but the beat that finishes the check reads
	// it as the thing being attempted rather than as history.
	Input string `json:"input"`
	// PlanJSON is the referee's CheckPlan verbatim: a ~6s generation, and the pre-committed
	// consequences for all three bands. Never re-asked for — a referee consulted after the
	// player has seen the odds is a referee that has seen them too.
	PlanJSON string `json:"planJson"`
	// PreviewJSON is rules.Preview at the moment the question was asked: the modifiers, their
	// sum, and the band thresholds.
	PreviewJSON string `json:"previewJson"`
	CreatedAt   int64  `json:"createdAt"`
}

// NewPendingCheck is one on its way in.
type NewPendingCheck struct {
	SceneID     string
	AtTurn      int
	Input       string
	PlanJSON    string
	PreviewJSON string
}

// SetPendingCheck records that a campaign is waiting for one roll.
//
// REPLACES any row already there rather than failing on the UNIQUE, and that is deliberate
// though it should never happen: the service refuses a second Submit while a check is pending,
// so a row here means the previous beat did not finish. Failing would leave the campaign stuck
// behind a check nobody can answer; replacing means the newest question is the live one. If
// this ever fires in practice the bug is upstream, in whatever let a second beat start.
func (s *Store) SetPendingCheck(ctx context.Context, campaignID string, p NewPendingCheck) (PendingCheck, error) {
	if campaignID == "" || p.SceneID == "" {
		return PendingCheck{}, fmt.Errorf("campaign and scene are required")
	}
	id, err := newID(prefixPending)
	if err != nil {
		return PendingCheck{}, err
	}
	row := PendingCheck{
		ID: id, CampaignID: campaignID, SceneID: p.SceneID, AtTurn: p.AtTurn,
		Input: p.Input, PlanJSON: p.PlanJSON, PreviewJSON: p.PreviewJSON,
		CreatedAt: time.Now().Unix(),
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO pending_checks
		   (id, campaign_id, scene_id, at_turn, input, plan_json, preview_json, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (campaign_id) DO UPDATE SET
		   id = excluded.id, scene_id = excluded.scene_id, at_turn = excluded.at_turn,
		   input = excluded.input, plan_json = excluded.plan_json,
		   preview_json = excluded.preview_json, created_at = excluded.created_at`,
		row.ID, row.CampaignID, row.SceneID, row.AtTurn,
		row.Input, row.PlanJSON, row.PreviewJSON, row.CreatedAt); err != nil {
		return PendingCheck{}, fmt.Errorf("recording pending check: %w", err)
	}
	return row, nil
}

// PendingCheck is the check this campaign is waiting on, if any.
//
// The bool is the answer to "is anything pending", which is a question asked on every PlayView
// read and on every method that has to refuse while a beat is unfinished. An error is reserved
// for a broken read; no row is not an error.
func (s *Store) PendingCheck(ctx context.Context, campaignID string) (PendingCheck, bool, error) {
	var p PendingCheck
	err := s.db.QueryRowContext(ctx,
		`SELECT id, campaign_id, scene_id, at_turn, input, plan_json, preview_json, created_at
		 FROM pending_checks WHERE campaign_id = ?`, campaignID).
		Scan(&p.ID, &p.CampaignID, &p.SceneID, &p.AtTurn,
			&p.Input, &p.PlanJSON, &p.PreviewJSON, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PendingCheck{}, false, nil
	}
	if err != nil {
		return PendingCheck{}, false, fmt.Errorf("reading pending check: %w", err)
	}
	return p, true, nil
}

// ClearPendingCheck removes the row, whether it was rolled or withdrawn.
//
// Deleted rather than flagged, unlike a proposal. A proposal keeps its history because a model
// re-suggesting the same tavern every scene should be visibly doing that; this is one question
// with one answer, and the answer is already in the transcript — the roll on the turn, or a
// beat in which the character did not go through with it. A status column here would be a
// second record of something the record already holds.
//
// Silent on a campaign with nothing pending, so the withdraw path and a double click are the
// same call.
func (s *Store) ClearPendingCheck(ctx context.Context, campaignID string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM pending_checks WHERE campaign_id = ?`, campaignID); err != nil {
		return fmt.Errorf("clearing pending check: %w", err)
	}
	return nil
}
