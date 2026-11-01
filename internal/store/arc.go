package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// The campaign's spine: what it is about, and the stages it moves through.
//
// Authored canon, not chronicle. It is proposed by a model and accepted by a player, exactly as
// a world rule is, so it never decays and is never summarised away — and like canon it is a
// statement about the world rather than a record of play.
//
// The one rule worth carrying: A STAGE CITES AND DOES NOT RESTATE. It has no clock, no ladder
// and no counters, because `objectives` and `threats` already are "an intention with a ladder"
// read from the player's side and the world's. A stage's intent NAMES them; they move on their
// own, and the stage is the sentence saying what their moving amounts to.

// StoryArc is what a campaign is about.
type StoryArc struct {
	ID         string `json:"id"`
	CampaignID string `json:"campaignId"`
	Title      string `json:"title"`
	Premise    string `json:"premise"`
	Status     string `json:"status"`
	// CurrentStageID is the stage the campaign is in, empty before one has been set. It is what
	// makes an arc LIVE: a spine with no current stage tells the planner nothing, which is the
	// state every campaign written before this existed is in.
	CurrentStageID string     `json:"currentStageId"`
	CreatedTurn    int        `json:"createdTurn"`
	Stages         []ArcStage `json:"stages"`
}

// ArcStage is one stretch of the campaign.
type ArcStage struct {
	ID       string `json:"id"`
	ArcID    string `json:"arcId"`
	Ord      int    `json:"ord"`
	Intent   string `json:"intent"`
	EndsWhen string `json:"endsWhen"`
	Status   string `json:"status"`
	// SpentTurn is when the campaign moved past it, nil while it has not.
	SpentTurn *int `json:"spentTurn"`
}

// Current reports whether this stage is the one the campaign is in.
func (a StoryArc) Current() (ArcStage, bool) {
	for _, stage := range a.Stages {
		if stage.ID == a.CurrentStageID {
			return stage, true
		}
	}
	return ArcStage{}, false
}

// NewArc is an arc on its way in.
type NewArc struct {
	Title   string
	Premise string
	AtTurn  int
	Stages  []NewArcStage
}

// NewArcStage is one stage on its way in.
type NewArcStage struct {
	Intent   string
	EndsWhen string
}

// SetArc writes a campaign's spine, replacing whatever was there.
//
// Replacing rather than adding, for `SetPlan`'s reason: two arcs would be two opinions about
// what the campaign is about and nothing downstream could choose between them. The migration
// deliberately does not enforce one per campaign — that is for a campaign that FINISHES an arc
// and begins another, which nothing does today — but the write path does, because the button
// that produces one is "compose this world's notes" and pressing it twice must not leave the
// campaign with two spines.
//
// The first stage becomes current. A spine whose stages nobody has entered is a spine the
// planner cannot use, and "which one are we in" is not a question worth asking a player about
// a thing they have just accepted in order.
func (s *Store) SetArc(ctx context.Context, campaignID string, a NewArc) (StoryArc, error) {
	if campaignID == "" {
		return StoryArc{}, fmt.Errorf("campaign is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return StoryArc{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM story_arcs WHERE campaign_id = ?`, campaignID); err != nil {
		return StoryArc{}, fmt.Errorf("replacing arc: %w", err)
	}

	id, err := newID(prefixArc)
	if err != nil {
		return StoryArc{}, err
	}
	out := StoryArc{
		ID: id, CampaignID: campaignID,
		Title: strings.TrimSpace(a.Title), Premise: strings.TrimSpace(a.Premise),
		Status: GoalActive, CreatedTurn: a.AtTurn, Stages: []ArcStage{},
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO story_arcs (id, campaign_id, title, premise, status, current_stage_id, created_turn)
		 VALUES (?, ?, ?, ?, ?, NULL, ?)`,
		out.ID, campaignID, out.Title, out.Premise, out.Status, out.CreatedTurn); err != nil {
		return StoryArc{}, fmt.Errorf("inserting arc: %w", err)
	}

	for i, stage := range a.Stages {
		intent := strings.TrimSpace(stage.Intent)
		if intent == "" {
			continue // a stage with nothing in it is not a stage
		}
		stageID, err := newID(prefixArcStage)
		if err != nil {
			return StoryArc{}, err
		}
		row := ArcStage{
			ID: stageID, ArcID: out.ID, Ord: i, Intent: intent,
			EndsWhen: strings.TrimSpace(stage.EndsWhen), Status: GoalActive,
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO arc_stages (id, campaign_id, arc_id, ord, intent, ends_when, status)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			row.ID, campaignID, out.ID, row.Ord, row.Intent, row.EndsWhen, row.Status); err != nil {
			return StoryArc{}, fmt.Errorf("inserting stage: %w", err)
		}
		out.Stages = append(out.Stages, row)
	}

	if len(out.Stages) > 0 {
		out.CurrentStageID = out.Stages[0].ID
		if _, err := tx.ExecContext(ctx,
			`UPDATE story_arcs SET current_stage_id = ? WHERE id = ?`,
			out.CurrentStageID, out.ID); err != nil {
			return StoryArc{}, fmt.Errorf("setting the first stage: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return StoryArc{}, fmt.Errorf("commit: %w", err)
	}
	return out, nil
}

// Arc is a campaign's spine, with its stages in order.
//
// The bool answers "is there one", which is asked on every scene close and on every read of the
// world screen. A campaign with no arc is the ordinary state of everything written before this
// existed and of any campaign whose author never pressed the compose button, so it is not an
// error.
func (s *Store) Arc(ctx context.Context, campaignID string) (StoryArc, bool, error) {
	var a StoryArc
	var current sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, campaign_id, title, premise, status, current_stage_id, created_turn
		 FROM story_arcs WHERE campaign_id = ? ORDER BY created_turn DESC, id LIMIT 1`, campaignID).
		Scan(&a.ID, &a.CampaignID, &a.Title, &a.Premise, &a.Status, &current, &a.CreatedTurn)
	if errors.Is(err, sql.ErrNoRows) {
		return StoryArc{}, false, nil
	}
	if err != nil {
		return StoryArc{}, false, fmt.Errorf("reading arc: %w", err)
	}
	a.CurrentStageID = current.String

	rows, err := s.db.QueryContext(ctx,
		`SELECT id, arc_id, ord, intent, ends_when, status, spent_turn
		 FROM arc_stages WHERE arc_id = ? ORDER BY ord, id`, a.ID)
	if err != nil {
		return StoryArc{}, false, fmt.Errorf("listing stages: %w", err)
	}
	defer rows.Close()

	a.Stages = []ArcStage{}
	for rows.Next() {
		var stage ArcStage
		if err := rows.Scan(&stage.ID, &stage.ArcID, &stage.Ord, &stage.Intent,
			&stage.EndsWhen, &stage.Status, &stage.SpentTurn); err != nil {
			return StoryArc{}, false, fmt.Errorf("scanning stage: %w", err)
		}
		a.Stages = append(a.Stages, stage)
	}
	if err := rows.Err(); err != nil {
		return StoryArc{}, false, err
	}
	return a, true, nil
}

// AdvanceArc marks the current stage finished and moves to the next one.
//
// One transaction, because a stage closed without the campaign moving on is a spine with
// nothing live in it — an arc that has silently ended, which is the state this whole table
// exists to avoid.
//
// Reaching the end leaves `current_stage_id` empty and the ARC achieved. It does not invent a
// further stage: a campaign that has played out its spine is a real thing, and what happens
// next is a decision for the person playing rather than a row the engine writes.
func (s *Store) AdvanceArc(ctx context.Context, campaignID, stageID string, atTurn int) (StoryArc, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return StoryArc{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	var arcID string
	var ord int
	err = tx.QueryRowContext(ctx,
		`SELECT arc_id, ord FROM arc_stages WHERE id = ? AND campaign_id = ?`,
		stageID, campaignID).Scan(&arcID, &ord)
	if errors.Is(err, sql.ErrNoRows) {
		return StoryArc{}, ErrNotFound
	}
	if err != nil {
		return StoryArc{}, fmt.Errorf("reading stage: %w", err)
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE arc_stages SET status = ?, spent_turn = COALESCE(spent_turn, ?) WHERE id = ?`,
		GoalAchieved, atTurn, stageID); err != nil {
		return StoryArc{}, fmt.Errorf("finishing stage: %w", err)
	}

	// The next OPEN stage in order. Skipping over ones already spent means advancing twice in
	// one scene — which a player can do by accepting two proposals — lands where it should
	// rather than on a stage that is already behind them.
	var next string
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM arc_stages WHERE arc_id = ? AND ord > ? AND status = ?
		 ORDER BY ord, id LIMIT 1`, arcID, ord, GoalActive).Scan(&next)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// The spine has played out.
		if _, err := tx.ExecContext(ctx,
			`UPDATE story_arcs SET current_stage_id = NULL, status = ? WHERE id = ?`,
			GoalAchieved, arcID); err != nil {
			return StoryArc{}, fmt.Errorf("closing arc: %w", err)
		}
	case err != nil:
		return StoryArc{}, fmt.Errorf("finding the next stage: %w", err)
	default:
		if _, err := tx.ExecContext(ctx,
			`UPDATE story_arcs SET current_stage_id = ? WHERE id = ?`, next, arcID); err != nil {
			return StoryArc{}, fmt.Errorf("moving to the next stage: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return StoryArc{}, fmt.Errorf("commit: %w", err)
	}
	arc, _, err := s.Arc(ctx, campaignID)
	return arc, err
}

// SetArcStage rewrites one stage's prose, which is the player editing their own spine.
func (s *Store) SetArcStage(ctx context.Context, campaignID, stageID, intent, endsWhen string) error {
	if strings.TrimSpace(intent) == "" {
		return fmt.Errorf("a stage needs an intent")
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE arc_stages SET intent = ?, ends_when = ? WHERE id = ? AND campaign_id = ?`,
		strings.TrimSpace(intent), strings.TrimSpace(endsWhen), stageID, campaignID)
	if err != nil {
		return fmt.Errorf("updating stage: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetArcPremise rewrites the arc's own two fields.
func (s *Store) SetArcPremise(ctx context.Context, campaignID, arcID, title, premise string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE story_arcs SET title = ?, premise = ? WHERE id = ? AND campaign_id = ?`,
		strings.TrimSpace(title), strings.TrimSpace(premise), arcID, campaignID)
	if err != nil {
		return fmt.Errorf("updating arc: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
