package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/rules"
)

// When a combatant acts, relative to the player.
//
// Before or after, not a number. The enemy round is resolved as a batch, so there is nothing
// finer to honour and an initiative score would promise an ordering the engine does not
// implement.
const (
	ActsBefore = "before"
	ActsAfter  = "after"
)

// Fight is an open or closed engagement.
//
// No round column: one player input is one round is one campaign turn is one exchange, and
// turn_counter already counts it. A second clock would drift from the one tag lifetimes are
// measured against.
type Fight struct {
	ID          string `json:"id"`
	CampaignID  string `json:"campaignId"`
	SceneID     string `json:"sceneId"`
	StartedTurn int    `json:"startedTurn"`
	EndedTurn   int    `json:"endedTurn"`
	// Zones are ordered; range is index distance.
	Zones   []string `json:"zones"`
	Outcome string   `json:"outcome"`
}

// Open reports whether the fight is still running.
func (f Fight) Open() bool { return f.ID != "" && f.EndedTurn == 0 }

// Combatant is one participant's position in a fight.
//
// No wound track. A rung is a tag on the character, so it survives the fight, shows on their
// sheet and heals by the ordinary path; duplicating it here would give a fight its own idea
// of how hurt somebody is.
type Combatant struct {
	FightID  string `json:"fightId"`
	EntityID string `json:"entityId"`
	Side     string `json:"side"`
	Zone     int    `json:"zone"`
	Stance   string `json:"stance"`
	Acts     string `json:"acts"`
}

// NewCombatant is one on the way in.
type NewCombatant struct {
	EntityID string
	Side     string
	Zone     int
	Stance   string
	Acts     string
}

// OpenFight starts one, refusing if the campaign already has a fight running.
//
// Refused rather than closing the old one: two boards claiming the same round is a bug, and
// silently resolving it by discarding whichever came first would lose a fight the player was
// in the middle of.
func (s *Store) OpenFight(ctx context.Context, campaignID, sceneID string, zones []string, combatants []NewCombatant, at int) (Fight, error) {
	if len(zones) == 0 {
		zones = []string{"here"}
	}
	// A fight needs somebody on each side. One with no enemies is not a fight, it is a scene
	// with a board bolted to it, and it would never end because nothing could resolve it.
	friends, foes := 0, 0
	for _, c := range combatants {
		switch c.Side {
		case rules.SideFriend:
			friends++
		case rules.SideFoe:
			foes++
		}
	}
	if friends == 0 || foes == 0 {
		return Fight{}, fmt.Errorf("a fight needs at least one on each side")
	}
	if open, err := s.OpenFightOf(ctx, campaignID); err != nil {
		return Fight{}, err
	} else if open.Open() {
		return Fight{}, fmt.Errorf("a fight is already running")
	}

	encoded, err := json.Marshal(zones)
	if err != nil {
		return Fight{}, fmt.Errorf("encoding zones: %w", err)
	}
	id, err := newID(prefixFight)
	if err != nil {
		return Fight{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Fight{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO fights (id, campaign_id, scene_id, started_turn, zones)
		 VALUES (?, ?, ?, ?, ?)`,
		id, campaignID, nullable(sceneID), at, string(encoded)); err != nil {
		return Fight{}, fmt.Errorf("opening fight: %w", err)
	}
	for _, c := range combatants {
		if c.EntityID == "" || (c.Side != rules.SideFriend && c.Side != rules.SideFoe) {
			continue
		}
		zone := c.Zone
		if zone < 0 || zone >= len(zones) {
			zone = 0
		}
		acts := c.Acts
		if acts != ActsBefore {
			acts = ActsAfter
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO combatants (fight_id, entity_id, side, zone, stance, acts)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			id, c.EntityID, c.Side, zone, string(rules.NormalizeStance(c.Stance)), acts); err != nil {
			return Fight{}, fmt.Errorf("adding combatant: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Fight{}, fmt.Errorf("commit: %w", err)
	}
	return Fight{
		ID: id, CampaignID: campaignID, SceneID: sceneID,
		StartedTurn: at, Zones: zones,
	}, nil
}

// OpenFightOf returns the campaign's running fight, or a zero Fight when there is none.
//
// Absence is a value rather than an error: most turns are not in a fight, and every caller
// would otherwise have to distinguish "no fight" from "storage broke" on the hot path.
func (s *Store) OpenFightOf(ctx context.Context, campaignID string) (Fight, error) {
	found, err := s.queryFights(ctx,
		`SELECT id, campaign_id, COALESCE(scene_id, ''), started_turn,
		        COALESCE(ended_turn, 0), zones, outcome
		 FROM fights WHERE campaign_id = ? AND ended_turn IS NULL LIMIT 1`, campaignID)
	if err != nil {
		return Fight{}, err
	}
	if len(found) == 0 {
		return Fight{}, nil
	}
	return found[0], nil
}

// EndFight closes the running fight with an outcome in the player's own words, or the
// engine's. Safe to call when nothing is running.
func (s *Store) EndFight(ctx context.Context, campaignID, outcome string, at int) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE fights SET ended_turn = ?, outcome = ?
		  WHERE campaign_id = ? AND ended_turn IS NULL`,
		at, strings.TrimSpace(outcome), campaignID); err != nil {
		return fmt.Errorf("ending fight: %w", err)
	}
	return nil
}

// Combatants lists who is in a fight, friends first and then by zone, so a rendered board
// reads left to right the way the zones do.
func (s *Store) Combatants(ctx context.Context, fightID string) ([]Combatant, error) {
	if fightID == "" {
		return []Combatant{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT fight_id, entity_id, side, zone, stance, acts FROM combatants
		 WHERE fight_id = ? ORDER BY side DESC, zone, entity_id`, fightID)
	if err != nil {
		return nil, fmt.Errorf("listing combatants: %w", err)
	}
	defer rows.Close()

	out := []Combatant{}
	for rows.Next() {
		var c Combatant
		if err := rows.Scan(&c.FightID, &c.EntityID, &c.Side, &c.Zone, &c.Stance, &c.Acts); err != nil {
			return nil, fmt.Errorf("scanning combatant: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// MoveCombatant records a new zone and stance after a round.
func (s *Store) MoveCombatant(ctx context.Context, fightID, entityID string, zone int, stance string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE combatants SET zone = ?, stance = ? WHERE fight_id = ? AND entity_id = ?`,
		zone, string(rules.NormalizeStance(stance)), fightID, entityID); err != nil {
		return fmt.Errorf("moving combatant: %w", err)
	}
	return nil
}

// SetCombatant adds someone to a running fight or corrects where they are.
//
// The manual path, and it is what makes the skirmish agent optional: if the call that opens a
// fight fails, the player ticks the board in by hand rather than being unable to fight at all.
func (s *Store) SetCombatant(ctx context.Context, fightID string, c NewCombatant) error {
	if c.EntityID == "" {
		return fmt.Errorf("combatant has no entity")
	}
	if c.Side != rules.SideFriend && c.Side != rules.SideFoe {
		return fmt.Errorf("unknown side %q", c.Side)
	}
	acts := c.Acts
	if acts != ActsBefore {
		acts = ActsAfter
	}
	if c.Zone < 0 {
		c.Zone = 0
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO combatants (fight_id, entity_id, side, zone, stance, acts)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(fight_id, entity_id) DO UPDATE SET
		     side = excluded.side, zone = excluded.zone,
		     stance = excluded.stance, acts = excluded.acts`,
		fightID, c.EntityID, c.Side, c.Zone, string(rules.NormalizeStance(c.Stance)), acts); err != nil {
		return fmt.Errorf("setting combatant: %w", err)
	}
	return nil
}

// RemoveCombatant takes somebody out of a fight entirely — not the same as being down, which
// is a tag on them and leaves them on the board to be described.
func (s *Store) RemoveCombatant(ctx context.Context, fightID, entityID string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM combatants WHERE fight_id = ? AND entity_id = ?`, fightID, entityID); err != nil {
		return fmt.Errorf("removing combatant: %w", err)
	}
	return nil
}

func (s *Store) queryFights(ctx context.Context, query string, args ...any) ([]Fight, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing fights: %w", err)
	}
	defer rows.Close()

	out := []Fight{}
	for rows.Next() {
		var f Fight
		var zones string
		if err := rows.Scan(&f.ID, &f.CampaignID, &f.SceneID, &f.StartedTurn,
			&f.EndedTurn, &zones, &f.Outcome); err != nil {
			return nil, fmt.Errorf("scanning fight: %w", err)
		}
		// A board that will not parse leaves one zone rather than none: with no zones every
		// index is out of range and nobody can stand anywhere, which would make the fight
		// unresolvable instead of merely flat.
		f.Zones = []string{"here"}
		if zones != "" {
			var parsed []string
			if err := json.Unmarshal([]byte(zones), &parsed); err == nil && len(parsed) > 0 {
				f.Zones = parsed
			}
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
