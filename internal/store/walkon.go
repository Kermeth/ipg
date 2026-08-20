package store

import (
	"context"
	"fmt"
	"strings"
)

// CreateWalkOn makes a character the story invented mid-scene.
//
// Mechanically identical to any other NPC — it holds tags, it can speak, it can be
// remembered — and marked ephemeral only because nothing has committed to keeping it yet.
func (s *Store) CreateWalkOn(ctx context.Context, campaignID, name string) (Character, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Character{}, fmt.Errorf("walk-on name is empty")
	}
	id, err := newID(prefixCharacter)
	if err != nil {
		return Character{}, err
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO characters (id, campaign_id, name, kind, persona, voice, ephemeral)
		 VALUES (?, ?, ?, ?, '', '', 1)`, id, campaignID, name, KindNPC); err != nil {
		return Character{}, fmt.Errorf("creating walk-on: %w", err)
	}
	return Character{
		ID: id, CampaignID: campaignID, Name: name, Kind: KindNPC, Ephemeral: true,
	}, nil
}

// KeepCharacter promotes a walk-on to a character the story is committed to.
//
// Idempotent, and harmless on a character that was never ephemeral.
func (s *Store) KeepCharacter(ctx context.Context, campaignID, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE characters SET ephemeral = 0 WHERE id = ? AND campaign_id = ?`, id, campaignID)
	if err != nil {
		return fmt.Errorf("keeping character: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ForgettableWalkOns lists the ephemeral characters the story left no trace of.
//
// The test for "did this matter" is the chronicler's own output: a walk-on who witnessed a
// fact, has an episode about them, or was given a goal has been written into the campaign's
// memory and must survive. One who has none of those appeared, was hit, and was never
// mentioned again.
//
// Deliberately a query rather than a delete, so the caller can name what it is about to
// forget and remove each properly — a character's tags and state do not go by cascade.
func (s *Store) ForgettableWalkOns(ctx context.Context, campaignID string) ([]Character, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, campaign_id, name, kind, persona, voice, portrait_mime <> '', portrait_version
		 FROM characters c
		 WHERE c.campaign_id = ? AND c.ephemeral = 1 AND c.kind = ?
		   AND NOT EXISTS (SELECT 1 FROM fact_witnesses w WHERE w.entity_id = c.id)
		   AND NOT EXISTS (SELECT 1 FROM episodes e WHERE e.entity_id = c.id)
		   AND NOT EXISTS (
		         SELECT 1 FROM npc_state n
		         WHERE n.entity_id = c.id
		           AND (n.long_term_goal <> '' OR n.short_term_goal <> ''
		                OR n.disposition <> 0 OR n.disposition_reason <> '')
		       )
		 ORDER BY c.name`, campaignID, KindNPC)
	if err != nil {
		return nil, fmt.Errorf("listing forgettable walk-ons: %w", err)
	}
	defer rows.Close()

	out := []Character{}
	for rows.Next() {
		var ch Character
		if err := rows.Scan(&ch.ID, &ch.CampaignID, &ch.Name, &ch.Kind, &ch.Persona, &ch.Voice,
			&ch.HasPortrait, &ch.PortraitVersion); err != nil {
			return nil, fmt.Errorf("scanning walk-on: %w", err)
		}
		ch.Ephemeral = true
		out = append(out, ch)
	}
	return out, rows.Err()
}

// ForgetWalkOns removes the walk-ons nothing kept, returning the names it forgot.
func (s *Store) ForgetWalkOns(ctx context.Context, campaignID string) ([]string, error) {
	doomed, err := s.ForgettableWalkOns(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	forgotten := make([]string, 0, len(doomed))
	for _, ch := range doomed {
		// DeleteCharacter rather than a bulk statement: it also clears the tags, state and
		// memberships that do not go by cascade, which for a wounded bandit is the point.
		if err := s.DeleteCharacter(ctx, campaignID, ch.ID); err != nil {
			return forgotten, fmt.Errorf("forgetting %s: %w", ch.Name, err)
		}
		forgotten = append(forgotten, ch.Name)
	}
	return forgotten, nil
}
