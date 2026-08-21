package store

import (
	"context"
	"fmt"
	"strings"
)

// Goal statuses, shared by factions and NPCs.
const (
	GoalActive    = "active"
	GoalBlocked   = "blocked"
	GoalAchieved  = "achieved"
	GoalAbandoned = "abandoned"
)

// ValidGoalStatuses lists the states a goal may be in.
func ValidGoalStatuses() []string {
	return []string{GoalActive, GoalBlocked, GoalAchieved, GoalAbandoned}
}

// StandingRange bounds the player's standing with a faction, mirroring NPC disposition.
const (
	StandingMin = -3
	StandingMax = 3
)

// Tenet is one article of a faction's code.
//
// Tenets are the leverage: they flow into every member's digest, so authoring a faction's
// code once shapes every member without writing a single NPC personality.
type Tenet struct {
	ID        string `json:"id"`
	FactionID string `json:"factionId"`
	Text      string `json:"text"`
	Weight    int    `json:"weight"`
}

// Faction is an organisation with a code, goals, and a standing toward the player.
type Faction struct {
	ID         string `json:"id"`
	CampaignID string `json:"campaignId"`
	Name       string `json:"name"`
	Summary    string `json:"summary"`
	Ideology   string `json:"ideology"`

	LongTermGoal  string `json:"longTermGoal"`
	ShortTermGoal string `json:"shortTermGoal"`
	GoalStatus    string `json:"goalStatus"`
	NextStep      string `json:"nextStep"`

	Tenets []Tenet `json:"tenets"`

	// Standing is the player's reputation with this faction, mirroring NPC disposition.
	// Members inherit it as a roll modifier.
	Standing       int    `json:"standing"`
	StandingReason string `json:"standingReason"`
}

// CreateFaction stores a new faction.
func (s *Store) CreateFaction(ctx context.Context, f Faction) (Faction, error) {
	if err := validateFaction(&f); err != nil {
		return Faction{}, err
	}
	id, err := newID(prefixFaction)
	if err != nil {
		return Faction{}, err
	}
	f.ID = id
	f.Tenets = []Tenet{}

	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO factions
		   (id, campaign_id, name, summary, ideology,
		    long_term_goal, short_term_goal, goal_status, next_step)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.CampaignID, f.Name, f.Summary, f.Ideology,
		f.LongTermGoal, f.ShortTermGoal, f.GoalStatus, f.NextStep,
	); err != nil {
		return Faction{}, fmt.Errorf("inserting faction: %w", err)
	}
	return f, nil
}

// Factions lists a campaign's factions with their tenets and standing.
func (s *Store) Factions(ctx context.Context, campaignID string) ([]Faction, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT f.id, f.campaign_id, f.name, f.summary, f.ideology,
		        f.long_term_goal, f.short_term_goal, f.goal_status, f.next_step,
		        COALESCE(st.value, 0), COALESCE(st.reason, '')
		 FROM factions f
		 LEFT JOIN faction_standing st
		   ON st.faction_id = f.id AND st.campaign_id = f.campaign_id
		 WHERE f.campaign_id = ?
		 ORDER BY f.name`, campaignID)
	if err != nil {
		return nil, fmt.Errorf("listing factions: %w", err)
	}
	defer rows.Close()

	out := []Faction{}
	for rows.Next() {
		var f Faction
		if err := rows.Scan(&f.ID, &f.CampaignID, &f.Name, &f.Summary, &f.Ideology,
			&f.LongTermGoal, &f.ShortTermGoal, &f.GoalStatus, &f.NextStep,
			&f.Standing, &f.StandingReason); err != nil {
			return nil, fmt.Errorf("scanning faction: %w", err)
		}
		f.Tenets = []Tenet{}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Tenets in one pass rather than per faction.
	byID := make(map[string]int, len(out))
	for i, f := range out {
		byID[f.ID] = i
	}
	tenetRows, err := s.db.QueryContext(ctx,
		`SELECT t.id, t.faction_id, t.text, t.weight
		 FROM faction_tenets t
		 JOIN factions f ON f.id = t.faction_id
		 WHERE f.campaign_id = ?
		 ORDER BY t.weight DESC, t.id`, campaignID)
	if err != nil {
		return nil, fmt.Errorf("listing tenets: %w", err)
	}
	defer tenetRows.Close()

	for tenetRows.Next() {
		var t Tenet
		if err := tenetRows.Scan(&t.ID, &t.FactionID, &t.Text, &t.Weight); err != nil {
			return nil, fmt.Errorf("scanning tenet: %w", err)
		}
		if i, ok := byID[t.FactionID]; ok {
			out[i].Tenets = append(out[i].Tenets, t)
		}
	}
	return out, tenetRows.Err()
}

// UpdateFaction saves an existing faction's editable fields. Tenets and standing have their
// own operations.
func (s *Store) UpdateFaction(ctx context.Context, f Faction) error {
	if err := validateFaction(&f); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE factions SET name = ?, summary = ?, ideology = ?,
		        long_term_goal = ?, short_term_goal = ?, goal_status = ?, next_step = ?
		 WHERE id = ?`,
		f.Name, f.Summary, f.Ideology,
		f.LongTermGoal, f.ShortTermGoal, f.GoalStatus, f.NextStep, f.ID)
	if err != nil {
		return fmt.Errorf("updating faction: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteFaction removes a faction; tenets, memberships and standing cascade.
func (s *Store) DeleteFaction(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM factions WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting faction: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AddTenet appends an article to a faction's code.
func (s *Store) AddTenet(ctx context.Context, factionID, text string, weight int) (Tenet, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Tenet{}, fmt.Errorf("tenet text is empty")
	}
	if weight < 1 || weight > 5 {
		return Tenet{}, fmt.Errorf("weight %d outside 1..5", weight)
	}
	id, err := newID("tnt")
	if err != nil {
		return Tenet{}, err
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO faction_tenets (id, faction_id, text, weight) VALUES (?, ?, ?, ?)`,
		id, factionID, text, weight); err != nil {
		return Tenet{}, fmt.Errorf("inserting tenet: %w", err)
	}
	return Tenet{ID: id, FactionID: factionID, Text: text, Weight: weight}, nil
}

// DeleteTenet removes one article.
func (s *Store) DeleteTenet(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM faction_tenets WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting tenet: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetStanding records the player's reputation with a faction, clamped to the allowed range.
//
// Clamping rather than rejecting matters because the chronicler will later propose deltas
// unattended: a runaway value must be impossible, not merely unlikely.
func (s *Store) SetStanding(ctx context.Context, campaignID, factionID string, value int, reason string) error {
	if value < StandingMin {
		value = StandingMin
	}
	if value > StandingMax {
		value = StandingMax
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO faction_standing (campaign_id, faction_id, value, reason)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(campaign_id, faction_id)
		 DO UPDATE SET value = excluded.value, reason = excluded.reason`,
		campaignID, factionID, value, strings.TrimSpace(reason)); err != nil {
		return fmt.Errorf("setting standing: %w", err)
	}
	return nil
}

// SetMembership records that an entity belongs to a faction, which is what pulls the
// faction's tenets and standing into that entity's digest.
func (s *Store) SetMembership(ctx context.Context, entityID, factionID, rank string) error {
	if entityID == "" || factionID == "" {
		return fmt.Errorf("membership needs both an entity and a faction")
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO memberships (entity_id, faction_id, rank) VALUES (?, ?, ?)
		 ON CONFLICT(entity_id, faction_id) DO UPDATE SET rank = excluded.rank`,
		entityID, factionID, strings.TrimSpace(rank)); err != nil {
		return fmt.Errorf("setting membership: %w", err)
	}
	return nil
}

// RemoveMembership detaches an entity from a faction.
func (s *Store) RemoveMembership(ctx context.Context, entityID, factionID string) error {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM memberships WHERE entity_id = ? AND faction_id = ?`, entityID, factionID)
	if err != nil {
		return fmt.Errorf("removing membership: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// FactionsOf returns the factions an entity belongs to, with tenets and standing — the exact
// shape an NPC digest needs.
// RankIn returns what an entity is called within a faction, or "" for a plain member.
//
// Separate from FactionsOf because a rank belongs to the MEMBERSHIP, not to the faction: two
// members of the same faction hold different ones, so it cannot live on the Faction struct.
func (s *Store) RankIn(ctx context.Context, entityID, factionID string) (string, error) {
	var rank string
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(rank, '') FROM memberships WHERE entity_id = ? AND faction_id = ?`,
		entityID, factionID).Scan(&rank)
	if isNoRows(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading rank: %w", err)
	}
	return rank, nil
}

func (s *Store) FactionsOf(ctx context.Context, campaignID, entityID string) ([]Faction, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT faction_id FROM memberships WHERE entity_id = ?`, entityID)
	if err != nil {
		return nil, fmt.Errorf("listing memberships: %w", err)
	}
	defer rows.Close()

	member := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		member[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(member) == 0 {
		return []Faction{}, nil
	}

	all, err := s.Factions(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	out := []Faction{}
	for _, f := range all {
		if member[f.ID] {
			out = append(out, f)
		}
	}
	return out, nil
}

// StandingWith returns the player's standing with a faction, zero when unset.
func (s *Store) StandingWith(ctx context.Context, campaignID, factionID string) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx,
		`SELECT value FROM faction_standing WHERE campaign_id = ? AND faction_id = ?`,
		campaignID, factionID).Scan(&v)
	if isNoRows(err) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("reading standing: %w", err)
	}
	return v, nil
}

func validateFaction(f *Faction) error {
	f.Name = strings.TrimSpace(f.Name)
	if f.Name == "" {
		return fmt.Errorf("faction name is empty")
	}
	if f.GoalStatus == "" {
		f.GoalStatus = GoalActive
	}
	if !validGoalStatus(f.GoalStatus) {
		return fmt.Errorf("unknown goal status %q", f.GoalStatus)
	}
	f.Summary = strings.TrimSpace(f.Summary)
	f.Ideology = strings.TrimSpace(f.Ideology)
	f.LongTermGoal = strings.TrimSpace(f.LongTermGoal)
	f.ShortTermGoal = strings.TrimSpace(f.ShortTermGoal)
	f.NextStep = strings.TrimSpace(f.NextStep)
	return nil
}

func validGoalStatus(s string) bool {
	for _, v := range ValidGoalStatuses() {
		if v == s {
			return true
		}
	}
	return false
}
