package store

import (
	"context"
	"fmt"
	"strings"
)

// Progress is a coarse ladder, not a percentage.
//
// Four rungs on purpose. A number invites a model to do arithmetic on a story — "the player is
// 40% of the way to clearing their name" is a sentence nobody should have to read — and the
// value is rendered to every agent as WORDS anyway, for the reason dispositions are.
const (
	ProgressMin = 0
	ProgressMax = 3
)

// Who moved an objective. Recorded on every movement, because "I do not remember marking that
// done" is the question objective_log exists to answer.
const (
	MovedByPlayer     = "player"
	MovedByChronicler = "chronicler"
)

// Objective is something somebody is working on.
//
// Status reuses the goal vocabulary of npc_state and factions verbatim — a fifth vocabulary
// meaning the same four things is how a codebase acquires two words for one state.
type Objective struct {
	ID          string `json:"id"`
	CampaignID  string `json:"campaignId"`
	OwnerID     string `json:"ownerId"`
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	Status      string `json:"status"`
	Progress    int    `json:"progress"`
	NextStep    string `json:"nextStep"`
	PlaceID     string `json:"placeId"`
	CreatedTurn int    `json:"createdTurn"`
	ClosedTurn  int    `json:"closedTurn"`
}

// Open reports whether this objective is still being worked on.
func (o Objective) Open() bool {
	return o.Status == GoalActive || o.Status == GoalBlocked
}

// NewObjective is one on its way in.
type NewObjective struct {
	OwnerID     string
	Title       string
	Detail      string
	NextStep    string
	PlaceID     string
	CreatedTurn int
}

// CreateObjective records something to work on. It starts active and at nothing.
func (s *Store) CreateObjective(ctx context.Context, campaignID string, in NewObjective) (Objective, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return Objective{}, fmt.Errorf("objective has no title")
	}
	owner := strings.TrimSpace(in.OwnerID)
	if owner == "" {
		return Objective{}, fmt.Errorf("objective has no owner")
	}
	id, err := newID(prefixObjective)
	if err != nil {
		return Objective{}, err
	}
	o := Objective{
		ID: id, CampaignID: campaignID, OwnerID: owner, Title: title,
		Detail: strings.TrimSpace(in.Detail), Status: GoalActive, Progress: ProgressMin,
		NextStep: strings.TrimSpace(in.NextStep), PlaceID: strings.TrimSpace(in.PlaceID),
		CreatedTurn: in.CreatedTurn,
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO objectives (id, campaign_id, owner_id, title, detail, status, progress,
		                         next_step, place_id, created_turn)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.ID, campaignID, o.OwnerID, o.Title, o.Detail, o.Status, o.Progress,
		o.NextStep, nullable(o.PlaceID), o.CreatedTurn); err != nil {
		return Objective{}, fmt.Errorf("creating objective: %w", err)
	}
	return o, nil
}

// UpdateObjective rewrites an objective and records the movement.
//
// The turn and source are taken rather than inferred, so a chronicler pass and a player edit
// are distinguishable in the log — which is the only thing that makes a bad pass diagnosable.
// `proposed` is what was asked for before clamping; the caller supplies it because only the
// caller knows what it originally wanted.
func (s *Store) UpdateObjective(ctx context.Context, campaignID string, o Objective, at int, source, proposed string) error {
	o.Title = strings.TrimSpace(o.Title)
	if o.Title == "" {
		return fmt.Errorf("objective has no title")
	}
	if !validGoalStatus(o.Status) {
		return fmt.Errorf("unknown status %q", o.Status)
	}
	// Clamped rather than refused. The ladder has four rungs and a caller asking for a fifth
	// means "as far as it goes", which is the top one — refusing would lose a movement that
	// was directionally right over an off-by-one.
	if o.Progress < ProgressMin {
		o.Progress = ProgressMin
	}
	if o.Progress > ProgressMax {
		o.Progress = ProgressMax
	}
	// Closing stamps the turn; reopening clears it. Neither should need a second call, and a
	// closed_turn left behind on a reopened objective would make the journal lie.
	closed := any(nil)
	if !o.Open() {
		if o.ClosedTurn == 0 {
			o.ClosedTurn = at
		}
		closed = o.ClosedTurn
	} else {
		o.ClosedTurn = 0
	}

	res, err := s.db.ExecContext(ctx,
		`UPDATE objectives SET title = ?, detail = ?, status = ?, progress = ?,
		                       next_step = ?, place_id = ?, closed_turn = ?
		  WHERE id = ? AND campaign_id = ?`,
		o.Title, strings.TrimSpace(o.Detail), o.Status, o.Progress,
		strings.TrimSpace(o.NextStep), nullable(strings.TrimSpace(o.PlaceID)), closed,
		o.ID, campaignID)
	if err != nil {
		return fmt.Errorf("updating objective: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	applied := fmt.Sprintf("status=%s progress=%d", o.Status, o.Progress)
	return s.logObjective(ctx, campaignID, o.ID, at, source, proposed, applied)
}

// DeleteObjective removes one. Its log entries stay: they are the record of what happened to
// it, and that record outliving the row is the point of keeping one.
func (s *Store) DeleteObjective(ctx context.Context, campaignID, objectiveID string) error {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM objectives WHERE id = ? AND campaign_id = ?`, objectiveID, campaignID)
	if err != nil {
		return fmt.Errorf("deleting objective: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Objectives lists one owner's, open ones first and newest within that.
func (s *Store) Objectives(ctx context.Context, campaignID, ownerID string) ([]Objective, error) {
	return s.queryObjectives(ctx,
		`SELECT id, campaign_id, owner_id, title, detail, status, progress, next_step,
		        COALESCE(place_id, ''), created_turn, COALESCE(closed_turn, 0)
		 FROM objectives WHERE campaign_id = ? AND owner_id = ?
		 ORDER BY (status IN ('achieved','abandoned')), created_turn DESC, id DESC`,
		campaignID, ownerID)
}

// OpenObjectives lists only what is still being worked on, which is what a prompt wants: a
// finished quest is not a want, and an abandoned one is the opposite of one.
func (s *Store) OpenObjectives(ctx context.Context, campaignID, ownerID string) ([]Objective, error) {
	return s.queryObjectives(ctx,
		`SELECT id, campaign_id, owner_id, title, detail, status, progress, next_step,
		        COALESCE(place_id, ''), created_turn, COALESCE(closed_turn, 0)
		 FROM objectives WHERE campaign_id = ? AND owner_id = ? AND status IN ('active','blocked')
		 ORDER BY created_turn DESC, id DESC`, campaignID, ownerID)
}

// Objective reads one back.
func (s *Store) Objective(ctx context.Context, campaignID, objectiveID string) (Objective, error) {
	found, err := s.queryObjectives(ctx,
		`SELECT id, campaign_id, owner_id, title, detail, status, progress, next_step,
		        COALESCE(place_id, ''), created_turn, COALESCE(closed_turn, 0)
		 FROM objectives WHERE campaign_id = ? AND id = ?`, campaignID, objectiveID)
	if err != nil {
		return Objective{}, err
	}
	if len(found) == 0 {
		return Objective{}, ErrNotFound
	}
	return found[0], nil
}

// ObjectiveMovement is one line of the audit trail.
type ObjectiveMovement struct {
	ObjectiveID string `json:"objectiveId"`
	AtTurn      int    `json:"atTurn"`
	Source      string `json:"source"`
	Proposed    string `json:"proposed"`
	Applied     string `json:"applied"`
}

// ObjectiveLog returns the last n movements in the campaign, newest first.
func (s *Store) ObjectiveLog(ctx context.Context, campaignID string, n int) ([]ObjectiveMovement, error) {
	if n <= 0 {
		return []ObjectiveMovement{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT objective_id, at_turn, source, proposed, applied FROM objective_log
		 WHERE campaign_id = ? ORDER BY at_turn DESC, id DESC LIMIT ?`, campaignID, n)
	if err != nil {
		return nil, fmt.Errorf("reading objective log: %w", err)
	}
	defer rows.Close()

	out := []ObjectiveMovement{}
	for rows.Next() {
		var m ObjectiveMovement
		if err := rows.Scan(&m.ObjectiveID, &m.AtTurn, &m.Source, &m.Proposed, &m.Applied); err != nil {
			return nil, fmt.Errorf("scanning movement: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// logObjective records a movement. Best-effort by design: failing to write the audit line must
// not undo the change it was auditing, which has already landed.
func (s *Store) logObjective(ctx context.Context, campaignID, objectiveID string, at int, source, proposed, applied string) error {
	id, err := newID(prefixObjective)
	if err != nil {
		return nil
	}
	_, _ = s.db.ExecContext(ctx,
		`INSERT INTO objective_log (id, campaign_id, objective_id, at_turn, source, proposed, applied)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, campaignID, objectiveID, at, source, proposed, applied)
	return nil
}

func (s *Store) queryObjectives(ctx context.Context, query string, args ...any) ([]Objective, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing objectives: %w", err)
	}
	defer rows.Close()

	out := []Objective{}
	for rows.Next() {
		var o Objective
		if err := rows.Scan(&o.ID, &o.CampaignID, &o.OwnerID, &o.Title, &o.Detail, &o.Status,
			&o.Progress, &o.NextStep, &o.PlaceID, &o.CreatedTurn, &o.ClosedTurn); err != nil {
			return nil, fmt.Errorf("scanning objective: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
