package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// What a scene is FOR, and the steps the world means to take in it.
//
// Shaped after objective.go and threat.go, down to the status vocabulary and the audit log:
// this is the third thing in the app that is an intention somebody wrote and something else
// then moves unattended, and the first two settled what that shape is.

// Where a change to a plan came from. Free text rather than a CHECK, following objective_log
// and threat_log — the value is for the audit trail and for reading back why a scene believed
// what it believed, never for logic.
const (
	// PlannedByAgent is the planner writing the scene's plan at the close before it.
	PlannedByAgent = "planner"
	// PlannedByRevision is the same agent rewriting a plan the scene walked away from.
	PlannedByRevision = "replan"
	// PlannedByDirector is a step advanced by the beat that enacted it.
	PlannedByDirector = "director"
	// PlannedByEngine is Go closing a step off nobody asked about: an actor who left the room,
	// a scene that moved somewhere else.
	PlannedByEngine = "engine"
)

// ScenePlan is one scene's intention.
type ScenePlan struct {
	ID         string `json:"id"`
	CampaignID string `json:"campaignId"`
	SceneID    string `json:"sceneId"`
	// Intent is one sentence about what this scene is for, from the world's side.
	Intent string `json:"intent"`
	// EndsWhen is one sentence about what would make it over. A hint, never a trigger: scenes
	// are ended by the player, and taking that away is the mode change this app keeps removing.
	EndsWhen string `json:"endsWhen"`
	Status   string `json:"status"`
	// Revision counts rewrites, so the log can say which plan a step belonged to.
	Revision    int    `json:"revision"`
	CreatedTurn int    `json:"createdTurn"`
	RevisedTurn *int   `json:"revisedTurn"`
	Steps       []Step `json:"steps"`
}

// Step is one thing the world means to do.
type Step struct {
	ID      string `json:"id"`
	PlanID  string `json:"planId"`
	Ord     int    `json:"ord"`
	ActorID string `json:"actorId"`
	Intent  string `json:"intent"`
	// Attempt marks a step that can FAIL — something somebody tries, rather than something
	// that simply happens. Meaningless without an actor.
	Attempt   bool   `json:"attempt"`
	Status    string `json:"status"`
	SpentTurn *int   `json:"spentTurn"`
}

// Open reports whether this step is still available to be advanced.
//
// A blocked step is open in the sense that matters here — its actor may walk back in — but it
// is not offered to the Director, which is the caller's decision and not this one's. See
// app.stepHandles.
func (s Step) Open() bool { return s.Status == GoalActive }

// NewPlan is a plan on its way in, from the planner or from a revision.
type NewPlan struct {
	SceneID  string
	Intent   string
	EndsWhen string
	AtTurn   int
	Steps    []NewStep
}

// NewStep is one step on its way in.
type NewStep struct {
	ActorID string
	Intent  string
	Attempt bool
}

// SetPlan writes a scene's plan, replacing whatever was there.
//
// One plan per scene is enforced by the schema, so a revision REPLACES rather than adding: two
// plans would be two opinions about what the scene is for and nothing downstream could choose.
// The steps go with it — a revision that kept the old steps beside new ones would be a plan
// that only ever grew, and the reason to revise is usually that the old ones stopped making
// sense.
//
// Spent steps are lost on a revision, deliberately. What they did is in the transcript, on the
// beats that enacted them (turns.plan_step), which is the record that outlives the plan.
//
// One transaction: a plan whose steps failed to land would be an intention with nothing to do.
func (s *Store) SetPlan(ctx context.Context, campaignID string, p NewPlan) (ScenePlan, error) {
	if campaignID == "" || p.SceneID == "" {
		return ScenePlan{}, fmt.Errorf("campaign and scene are required")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ScenePlan{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	// The revision carries over, so a plan rewritten three times says so even though the row
	// is replaced each time.
	revision := 1
	var existing string
	err = tx.QueryRowContext(ctx,
		`SELECT id, revision FROM scene_plans WHERE scene_id = ?`, p.SceneID).Scan(&existing, &revision)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		revision = 1
	case err != nil:
		return ScenePlan{}, fmt.Errorf("reading plan: %w", err)
	default:
		revision++
		if _, err := tx.ExecContext(ctx, `DELETE FROM scene_plans WHERE id = ?`, existing); err != nil {
			return ScenePlan{}, fmt.Errorf("replacing plan: %w", err)
		}
	}

	id, err := newID(prefixPlan)
	if err != nil {
		return ScenePlan{}, err
	}
	out := ScenePlan{
		ID: id, CampaignID: campaignID, SceneID: p.SceneID,
		Intent: strings.TrimSpace(p.Intent), EndsWhen: strings.TrimSpace(p.EndsWhen),
		Status: GoalActive, Revision: revision, CreatedTurn: p.AtTurn,
		Steps: []Step{},
	}
	if revision > 1 {
		at := p.AtTurn
		out.RevisedTurn = &at
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO scene_plans (id, campaign_id, scene_id, intent, ends_when, status, revision, created_turn, revised_turn)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		out.ID, campaignID, p.SceneID, out.Intent, out.EndsWhen, out.Status,
		out.Revision, out.CreatedTurn, out.RevisedTurn); err != nil {
		return ScenePlan{}, fmt.Errorf("inserting plan: %w", err)
	}

	for i, step := range p.Steps {
		intent := strings.TrimSpace(step.Intent)
		if intent == "" {
			continue // a step with nothing in it is not a step
		}
		stepID, err := newID(prefixStep)
		if err != nil {
			return ScenePlan{}, err
		}
		// There has to be somebody to hold the dice. Enforced here as well as in the app layer
		// because this is the column M11 branches on, and a true with no actor would be a
		// check with no one attempting it.
		attempt := step.Attempt && strings.TrimSpace(step.ActorID) != ""
		row := Step{
			ID: stepID, PlanID: out.ID, Ord: i,
			ActorID: strings.TrimSpace(step.ActorID), Intent: intent,
			Attempt: attempt, Status: GoalActive,
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO plan_steps (id, campaign_id, plan_id, ord, actor_id, intent, attempt, status)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			row.ID, campaignID, out.ID, row.Ord, row.ActorID, row.Intent,
			boolToInt(row.Attempt), row.Status); err != nil {
			return ScenePlan{}, fmt.Errorf("inserting step: %w", err)
		}
		out.Steps = append(out.Steps, row)
	}

	if err := tx.Commit(); err != nil {
		return ScenePlan{}, fmt.Errorf("commit: %w", err)
	}
	return out, nil
}

// Plan is a scene's plan, with its steps in intended order.
//
// The bool answers "is there one", which is asked on every narrated beat and on every read of
// the play screen. A scene with no plan is the ordinary state of every campaign written before
// this existed and of any close where the model was unreachable, so it is not an error.
func (s *Store) Plan(ctx context.Context, sceneID string) (ScenePlan, bool, error) {
	if sceneID == "" {
		return ScenePlan{}, false, nil
	}
	var p ScenePlan
	err := s.db.QueryRowContext(ctx,
		`SELECT id, campaign_id, scene_id, intent, ends_when, status, revision, created_turn, revised_turn
		 FROM scene_plans WHERE scene_id = ?`, sceneID).
		Scan(&p.ID, &p.CampaignID, &p.SceneID, &p.Intent, &p.EndsWhen,
			&p.Status, &p.Revision, &p.CreatedTurn, &p.RevisedTurn)
	if errors.Is(err, sql.ErrNoRows) {
		return ScenePlan{}, false, nil
	}
	if err != nil {
		return ScenePlan{}, false, fmt.Errorf("reading plan: %w", err)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT id, plan_id, ord, actor_id, intent, attempt, status, spent_turn
		 FROM plan_steps WHERE plan_id = ? ORDER BY ord, id`, p.ID)
	if err != nil {
		return ScenePlan{}, false, fmt.Errorf("listing steps: %w", err)
	}
	defer rows.Close()

	p.Steps = []Step{}
	for rows.Next() {
		var step Step
		var attempt int
		if err := rows.Scan(&step.ID, &step.PlanID, &step.Ord, &step.ActorID,
			&step.Intent, &attempt, &step.Status, &step.SpentTurn); err != nil {
			return ScenePlan{}, false, fmt.Errorf("scanning step: %w", err)
		}
		step.Attempt = attempt == 1
		p.Steps = append(p.Steps, step)
	}
	if err := rows.Err(); err != nil {
		return ScenePlan{}, false, err
	}
	return p, true, nil
}

// SetStepStatus moves one step, stamping the turn it was spent on.
//
// spent_turn is written only when the step is leaving the open state, and only if it has not
// been stamped already: a step blocked at turn 9 and abandoned at turn 14 was spent at 9, when
// the thing that ended it happened.
func (s *Store) SetStepStatus(ctx context.Context, stepID, status string, atTurn int) error {
	if !validGoalStatus(status) {
		return fmt.Errorf("unknown step status %q", status)
	}
	if status == GoalActive {
		// Reopening clears the stamp, so a step that comes back is genuinely open again rather
		// than open-but-already-spent.
		if _, err := s.db.ExecContext(ctx,
			`UPDATE plan_steps SET status = ?, spent_turn = NULL WHERE id = ?`,
			status, stepID); err != nil {
			return fmt.Errorf("reopening step: %w", err)
		}
		return nil
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE plan_steps SET status = ?, spent_turn = COALESCE(spent_turn, ?) WHERE id = ?`,
		status, atTurn, stepID); err != nil {
		return fmt.Errorf("moving step: %w", err)
	}
	return nil
}

// SetPlanStatus moves the plan itself.
func (s *Store) SetPlanStatus(ctx context.Context, planID, status string, atTurn int) error {
	if !validGoalStatus(status) {
		return fmt.Errorf("unknown plan status %q", status)
	}
	revised := sql.NullInt64{Int64: int64(atTurn), Valid: true}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE scene_plans SET status = ?, revised_turn = ? WHERE id = ?`,
		status, revised, planID); err != nil {
		return fmt.Errorf("moving plan: %w", err)
	}
	return nil
}

// LogPlan records what was proposed beside what landed.
//
// Best-effort at every call site: an audit row that fails to write must not cost a beat the
// step it just advanced. Same contract as threat_log and objective_log.
func (s *Store) LogPlan(ctx context.Context, campaignID, planID, source, proposed, applied string, atTurn int) error {
	id, err := newID(prefixPlanLog)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO plan_log (id, campaign_id, plan_id, at_turn, source, proposed, applied, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, campaignID, planID, atTurn, source,
		strings.TrimSpace(proposed), strings.TrimSpace(applied), time.Now().Unix()); err != nil {
		return fmt.Errorf("logging plan: %w", err)
	}
	return nil
}

// PlanLog is what has happened to a plan, oldest first.
func (s *Store) PlanLog(ctx context.Context, planID string) ([]PlanEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, plan_id, at_turn, source, proposed, applied
		 FROM plan_log WHERE plan_id = ? ORDER BY at_turn, id`, planID)
	if err != nil {
		return nil, fmt.Errorf("listing plan log: %w", err)
	}
	defer rows.Close()

	out := []PlanEvent{}
	for rows.Next() {
		var e PlanEvent
		if err := rows.Scan(&e.ID, &e.PlanID, &e.AtTurn, &e.Source, &e.Proposed, &e.Applied); err != nil {
			return nil, fmt.Errorf("scanning plan event: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PlanEvent is one line of a plan's history.
type PlanEvent struct {
	ID       string `json:"id"`
	PlanID   string `json:"planId"`
	AtTurn   int    `json:"atTurn"`
	Source   string `json:"source"`
	Proposed string `json:"proposed"`
	Applied  string `json:"applied"`
}
