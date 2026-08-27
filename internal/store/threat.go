package store

import (
	"context"
	"fmt"
	"strings"
)

// How many segments a clock may be given.
//
// The default is six, which at the winding rates the session applies — one every scene close,
// two when the closing scene was calm, one per foreshadowing beat — lands a threat in three or
// four scenes. That is the span the reported complaint was about: a monster that lurked for
// three scenes and never arrived.
//
// The bounds exist because this is authored by hand. Two is the smallest clock that is still a
// clock rather than a switch; twelve is far enough out that a threat set to it is a campaign
// arc rather than a scene, which is a legitimate thing to want and the point at which somebody
// has plainly typed a wrong number.
const (
	MinSegments     = 2
	MaxSegments     = 12
	DefaultSegments = 6
)

// What wound a clock. Recorded on every movement, because "why did that scene open with a
// disaster" is the question threat_log exists to answer.
const (
	WoundByMove      = "move"
	WoundByScene     = "scene-close"
	WoundByCalmScene = "calm-scene"
	WoundByPlayer    = "player"
)

// Threat is something coming for the player, and how close it is.
//
// An objective the WORLD holds — see migration 024 — so Status reuses the goal vocabulary of
// npc_state and factions verbatim rather than inventing a fifth list meaning the same four
// things.
type Threat struct {
	ID         string `json:"id"`
	CampaignID string `json:"campaignId"`
	Name       string `json:"name"`
	Detail     string `json:"detail"`
	// EntityID is the character this threat is, when it is one. Empty otherwise — a flood, a
	// deadline and a fever are all threats and none of them is in the cast.
	EntityID    string `json:"entityId"`
	Status      string `json:"status"`
	Filled      int    `json:"filled"`
	Segments    int    `json:"segments"`
	CreatedTurn int    `json:"createdTurn"`
	// ArrivedTurn and AnnouncedTurn are nil until each happens, and they are POINTERS for the
	// reason store.Turn.Roll is: turn zero is a real turn, so "arrived on turn 0" has to be
	// tellable from "has not arrived".
	//
	// Two columns rather than a fifth status word. The gap between them is the window in which
	// a clock has filled and no opening has said so yet — which is a real state with a real
	// consumer, because the opening beat is best-effort and can fail. While Arrived is set and
	// Announced is not, the next scene close announces it instead. The pass retries itself,
	// which is the property the historian's fold has for the same reason.
	ArrivedTurn   *int `json:"arrivedTurn,omitempty"`
	AnnouncedTurn *int `json:"announcedTurn,omitempty"`
}

// Looming reports whether this threat is still coming.
func (t Threat) Looming() bool { return t.Status == GoalActive }

// Arrived reports whether the clock has filled.
func (t Threat) Arrived() bool { return t.Status == GoalAchieved }

// NewThreat is one on its way in.
type NewThreat struct {
	Name        string
	Detail      string
	EntityID    string
	Segments    int
	CreatedTurn int
}

// ThreatMovement is one row of the audit log.
type ThreatMovement struct {
	ID         string `json:"id"`
	ThreatID   string `json:"threatId"`
	ThreatName string `json:"threatName"`
	AtTurn     int    `json:"atTurn"`
	Source     string `json:"source"`
	Proposed   string `json:"proposed"`
	Applied    string `json:"applied"`
}

// CreateThreat records something coming.
func (s *Store) CreateThreat(ctx context.Context, campaignID string, in NewThreat) (Threat, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Threat{}, fmt.Errorf("threat has no name")
	}
	id, err := newID(prefixThreat)
	if err != nil {
		return Threat{}, err
	}
	t := Threat{
		ID: id, CampaignID: campaignID, Name: name,
		Detail: strings.TrimSpace(in.Detail), EntityID: strings.TrimSpace(in.EntityID),
		Status: GoalActive, Segments: clampSegments(in.Segments), CreatedTurn: in.CreatedTurn,
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO threats (id, campaign_id, name, detail, entity_id, status, filled,
		                      segments, created_turn)
		 VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		t.ID, t.CampaignID, t.Name, t.Detail, nullable(t.EntityID), t.Status,
		t.Segments, t.CreatedTurn); err != nil {
		return Threat{}, fmt.Errorf("creating threat: %w", err)
	}
	return t, nil
}

// UpdateThreat writes an authored change and logs it.
//
// The clock is written here too, so the one path that edits a threat by hand is the same one
// that logs it. Winding on its own goes through WindThreat, which is where the arrival lives.
func (s *Store) UpdateThreat(ctx context.Context, campaignID string, t Threat, at int) error {
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		return fmt.Errorf("threat has no name")
	}
	if !validGoalStatus(t.Status) {
		return fmt.Errorf("unknown status %q", t.Status)
	}
	t.Segments = clampSegments(t.Segments)
	t.Filled = clampFilled(t.Filled, t.Segments)

	// Arriving stamps the turn and un-arriving clears it, so neither needs a second call and a
	// reopened threat cannot keep an arrival date the journal would then lie about. The
	// announcement is cleared with it: a threat put back on the clock has not been announced,
	// and leaving the stamp would mean it never gets to arrive again.
	arrived, announced := any(nil), any(nil)
	if t.Status == GoalAchieved {
		if t.ArrivedTurn == nil {
			t.ArrivedTurn = &at
		}
		arrived = *t.ArrivedTurn
		if t.AnnouncedTurn != nil {
			announced = *t.AnnouncedTurn
		}
	} else {
		t.ArrivedTurn, t.AnnouncedTurn = nil, nil
	}

	res, err := s.db.ExecContext(ctx,
		`UPDATE threats SET name = ?, detail = ?, entity_id = ?, status = ?, filled = ?,
		                    segments = ?, arrived_turn = ?, announced_turn = ?
		  WHERE id = ? AND campaign_id = ?`,
		t.Name, strings.TrimSpace(t.Detail), nullable(strings.TrimSpace(t.EntityID)),
		t.Status, t.Filled, t.Segments, arrived, announced, t.ID, campaignID)
	if err != nil {
		return fmt.Errorf("updating threat: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return s.logThreat(ctx, campaignID, t.ID, at, WoundByPlayer, "",
		fmt.Sprintf("status=%s clock=%d/%d", t.Status, t.Filled, t.Segments))
}

// DeleteThreat removes one. Its log entries stay, objective_log's rule: they are the record of
// what happened, and outliving the row is the point of keeping one.
func (s *Store) DeleteThreat(ctx context.Context, campaignID, threatID string) error {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM threats WHERE id = ? AND campaign_id = ?`, threatID, campaignID)
	if err != nil {
		return fmt.Errorf("deleting threat: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Threats lists a campaign's threats, nearest to arriving first.
func (s *Store) Threats(ctx context.Context, campaignID string) ([]Threat, error) {
	return s.queryThreats(ctx,
		`SELECT id, campaign_id, name, detail, COALESCE(entity_id, ''), status, filled,
		        segments, created_turn, arrived_turn, announced_turn
		   FROM threats WHERE campaign_id = ?
		  ORDER BY CASE status WHEN 'active' THEN 0 WHEN 'blocked' THEN 1 ELSE 2 END,
		           filled DESC, created_turn, id`, campaignID)
}

// Threat loads one.
func (s *Store) Threat(ctx context.Context, campaignID, threatID string) (Threat, error) {
	out, err := s.queryThreats(ctx,
		`SELECT id, campaign_id, name, detail, COALESCE(entity_id, ''), status, filled,
		        segments, created_turn, arrived_turn, announced_turn
		   FROM threats WHERE id = ? AND campaign_id = ?`, threatID, campaignID)
	if err != nil {
		return Threat{}, err
	}
	if len(out) == 0 {
		return Threat{}, ErrNotFound
	}
	return out[0], nil
}

// NearestThreat returns the active threat closest to arriving, and whether there is one.
//
// Nearest rather than all of them, and that is a design decision rather than an optimisation.
// Nothing in a beat says which threat it was about, and asking a model would be a second call
// on the commonest turn in the game. Winding EVERY active threat spreads the pressure so four
// things sit three-quarters ready forever and none of them ever lands — which is the reported
// complaint with more bookkeeping behind it. Concentrating it means one thing arrives.
//
// It also happens to be true in the fiction: the thing closest to arriving is the thing the
// foreshadowing is about.
//
// A BLOCKED threat is skipped, which is what makes blocking one worth doing.
func (s *Store) NearestThreat(ctx context.Context, campaignID string) (Threat, bool, error) {
	out, err := s.queryThreats(ctx,
		`SELECT id, campaign_id, name, detail, COALESCE(entity_id, ''), status, filled,
		        segments, created_turn, arrived_turn, announced_turn
		   FROM threats WHERE campaign_id = ? AND status = ?
		  ORDER BY filled DESC, created_turn, id LIMIT 1`, campaignID, GoalActive)
	if err != nil || len(out) == 0 {
		return Threat{}, false, err
	}
	return out[0], true, nil
}

// WindThreat turns the screw, clamped, and logs what was asked beside what landed.
//
// The ARRIVAL happens here, in the same call, rather than in the caller. ApplyEffects' rule:
// something else decides what should change, and the store is the only thing that knows what
// did. The returned Threat is what landed, so a caller reads Arrived() off it rather than
// recomputing a comparison it just asked the store to make.
func (s *Store) WindThreat(
	ctx context.Context, campaignID, threatID string, by, at int, source string,
) (Threat, error) {
	t, err := s.Threat(ctx, campaignID, threatID)
	if err != nil {
		return Threat{}, err
	}
	// Only a threat that is still coming can get closer. Silently, because every caller here
	// is best-effort bookkeeping on a path that must not fail for it.
	if !t.Looming() {
		return t, nil
	}

	proposed := fmt.Sprintf("+%d", by)
	t.Filled = clampFilled(t.Filled+by, t.Segments)
	if t.Filled >= t.Segments {
		t.Status = GoalAchieved
		stamp := at
		t.ArrivedTurn = &stamp
	}
	arrived := any(nil)
	if t.ArrivedTurn != nil {
		arrived = *t.ArrivedTurn
	}

	if _, err := s.db.ExecContext(ctx,
		`UPDATE threats SET filled = ?, status = ?, arrived_turn = ?
		  WHERE id = ? AND campaign_id = ?`,
		t.Filled, t.Status, arrived, t.ID, campaignID); err != nil {
		return Threat{}, fmt.Errorf("winding threat: %w", err)
	}
	applied := fmt.Sprintf("clock=%d/%d", t.Filled, t.Segments)
	if t.Arrived() {
		applied += " arrived"
	}
	return t, s.logThreat(ctx, campaignID, t.ID, at, source, proposed, applied)
}

// ArrivedThreat returns the threat whose clock has filled and which no opening has been told
// about yet, newest arrival first.
//
// The gap between arrived_turn and announced_turn is what this reads. An opening is
// best-effort and can fail with no model reachable; while the second stamp is missing the next
// close picks the same threat up again, so the announcement retries itself rather than being
// lost on exactly the closes where the app was already degraded.
func (s *Store) ArrivedThreat(ctx context.Context, campaignID string) (Threat, bool, error) {
	out, err := s.queryThreats(ctx,
		`SELECT id, campaign_id, name, detail, COALESCE(entity_id, ''), status, filled,
		        segments, created_turn, arrived_turn, announced_turn
		   FROM threats
		  WHERE campaign_id = ? AND status = ? AND arrived_turn IS NOT NULL
		    AND announced_turn IS NULL
		  ORDER BY arrived_turn DESC, id LIMIT 1`, campaignID, GoalAchieved)
	if err != nil || len(out) == 0 {
		return Threat{}, false, err
	}
	return out[0], true, nil
}

// MarkThreatAnnounced records that an opening beat has put this threat in the room.
func (s *Store) MarkThreatAnnounced(ctx context.Context, campaignID, threatID string, at int) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE threats SET announced_turn = ? WHERE id = ? AND campaign_id = ?`,
		at, threatID, campaignID); err != nil {
		return fmt.Errorf("marking threat announced: %w", err)
	}
	return nil
}

// ThreatLog lists recent movements, newest first, with the threat's name resolved.
//
// The name comes from the join rather than being stored on the row, unlike turns.effects which
// resolves names at write time. The reason the two differ: an effects line is prose the model
// will read back after the walk-on it names has been pruned, whereas this is a table on a
// screen beside the threat itself — and a movement whose threat has been deleted is a row the
// author is looking at precisely to find out what happened to something that is gone.
func (s *Store) ThreatLog(ctx context.Context, campaignID string, n int) ([]ThreatMovement, error) {
	if n <= 0 {
		return []ThreatMovement{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT l.id, l.threat_id, COALESCE(t.name, ''), l.at_turn, l.source, l.proposed, l.applied
		   FROM threat_log l LEFT JOIN threats t ON t.id = l.threat_id
		  WHERE l.campaign_id = ? ORDER BY l.at_turn DESC, l.id DESC LIMIT ?`, campaignID, n)
	if err != nil {
		return nil, fmt.Errorf("listing threat log: %w", err)
	}
	defer rows.Close()

	out := []ThreatMovement{}
	for rows.Next() {
		var m ThreatMovement
		if err := rows.Scan(&m.ID, &m.ThreatID, &m.ThreatName, &m.AtTurn,
			&m.Source, &m.Proposed, &m.Applied); err != nil {
			return nil, fmt.Errorf("scanning threat movement: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) logThreat(
	ctx context.Context, campaignID, threatID string, at int, source, proposed, applied string,
) error {
	id, err := newID(prefixThreat)
	if err != nil {
		return nil
	}
	_, _ = s.db.ExecContext(ctx,
		`INSERT INTO threat_log (id, campaign_id, threat_id, at_turn, source, proposed, applied)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, campaignID, threatID, at, source, proposed, applied)
	return nil
}

func (s *Store) queryThreats(ctx context.Context, query string, args ...any) ([]Threat, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing threats: %w", err)
	}
	defer rows.Close()

	out := []Threat{}
	for rows.Next() {
		var t Threat
		var arrived, announced *int
		if err := rows.Scan(&t.ID, &t.CampaignID, &t.Name, &t.Detail, &t.EntityID, &t.Status,
			&t.Filled, &t.Segments, &t.CreatedTurn, &arrived, &announced); err != nil {
			return nil, fmt.Errorf("scanning threat: %w", err)
		}
		t.ArrivedTurn, t.AnnouncedTurn = arrived, announced
		out = append(out, t)
	}
	return out, rows.Err()
}

func clampSegments(n int) int {
	if n < MinSegments {
		return DefaultSegments
	}
	if n > MaxSegments {
		return MaxSegments
	}
	return n
}

func clampFilled(n, segments int) int {
	if n < 0 {
		return 0
	}
	if n > segments {
		return segments
	}
	return n
}
