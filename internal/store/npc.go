package store

import (
	"context"
	"fmt"
	"strings"
)

// DispositionRange bounds an NPC's feeling toward the player, mirroring faction standing.
const (
	DispositionMin = -3
	DispositionMax = 3
)

// NPCState is what an NPC wants and how they feel about the player.
//
// Goals are a state machine rather than prose: a long-term drive that rarely changes, plus a
// short-term objective with a status and an explicit next step. That shape is what lets the
// chronicler advance them mechanically at M7 instead of rewriting a paragraph and hoping.
type NPCState struct {
	EntityID          string `json:"entityId"`
	LongTermGoal      string `json:"longTermGoal"`
	ShortTermGoal     string `json:"shortTermGoal"`
	GoalStatus        string `json:"goalStatus"`
	NextStep          string `json:"nextStep"`
	Disposition       int    `json:"disposition"`
	DispositionReason string `json:"dispositionReason"`
}

// CreateNPC adds a non-player character to a campaign.
func (s *Store) CreateNPC(ctx context.Context, campaignID, name, persona, voice string) (Character, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Character{}, fmt.Errorf("npc name is empty")
	}
	id, err := newID(prefixCharacter)
	if err != nil {
		return Character{}, err
	}
	ch := Character{
		ID: id, CampaignID: campaignID, Name: name, Kind: KindNPC,
		Persona: strings.TrimSpace(persona), Voice: strings.TrimSpace(voice),
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO characters (id, campaign_id, name, kind, persona, voice)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		ch.ID, ch.CampaignID, ch.Name, ch.Kind, ch.Persona, ch.Voice); err != nil {
		return Character{}, fmt.Errorf("inserting npc: %w", err)
	}
	return ch, nil
}

// NPCs lists a campaign's non-player characters.
func (s *Store) NPCs(ctx context.Context, campaignID string) ([]Character, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, campaign_id, name, kind, persona, voice, portrait_mime <> '', portrait_version, ephemeral
		 FROM characters WHERE campaign_id = ? AND kind = ? ORDER BY name`,
		campaignID, KindNPC)
	if err != nil {
		return nil, fmt.Errorf("listing npcs: %w", err)
	}
	defer rows.Close()

	out := []Character{}
	for rows.Next() {
		var ch Character
		if err := rows.Scan(&ch.ID, &ch.CampaignID, &ch.Name, &ch.Kind, &ch.Persona, &ch.Voice,
			&ch.HasPortrait, &ch.PortraitVersion, &ch.Ephemeral); err != nil {
			return nil, fmt.Errorf("scanning npc: %w", err)
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

// Character loads one character of either kind.
func (s *Store) Character(ctx context.Context, id string) (Character, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, campaign_id, name, kind, persona, voice, portrait_mime <> '', portrait_version, ephemeral
		 FROM characters WHERE id = ?`, id)
	var ch Character
	err := row.Scan(&ch.ID, &ch.CampaignID, &ch.Name, &ch.Kind, &ch.Persona, &ch.Voice,
		&ch.HasPortrait, &ch.PortraitVersion, &ch.Ephemeral)
	if isNoRows(err) {
		return Character{}, ErrNotFound
	}
	if err != nil {
		return Character{}, fmt.Errorf("loading character: %w", err)
	}
	return ch, nil
}

// DeleteCharacter removes a character. Their tags go with them by campaign cascade only, so
// this clears them explicitly to avoid leaving state attached to a name nobody remembers.
func (s *Store) DeleteCharacter(ctx context.Context, campaignID, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `DELETE FROM characters WHERE id = ? AND campaign_id = ?`, id, campaignID)
	if err != nil {
		return fmt.Errorf("deleting character: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	for _, q := range []string{
		`DELETE FROM tags WHERE campaign_id = ? AND owner_id = ?`,
		`DELETE FROM npc_state WHERE entity_id = ?`,
		`DELETE FROM memberships WHERE entity_id = ?`,
	} {
		args := []any{campaignID, id}
		if strings.Count(q, "?") == 1 {
			args = []any{id}
		}
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("clearing character state: %w", err)
		}
	}
	return tx.Commit()
}

// NPCState loads an NPC's goals and disposition. A character with no row yet reads as a
// neutral, goalless default rather than an error: an NPC can exist before anyone decides
// what they want.
func (s *Store) NPCState(ctx context.Context, entityID string) (NPCState, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT entity_id, long_term_goal, short_term_goal, goal_status, next_step,
		        disposition, disposition_reason
		 FROM npc_state WHERE entity_id = ?`, entityID)

	var st NPCState
	err := row.Scan(&st.EntityID, &st.LongTermGoal, &st.ShortTermGoal, &st.GoalStatus,
		&st.NextStep, &st.Disposition, &st.DispositionReason)
	if isNoRows(err) {
		return NPCState{EntityID: entityID, GoalStatus: GoalActive}, nil
	}
	if err != nil {
		return NPCState{}, fmt.Errorf("loading npc state: %w", err)
	}
	return st, nil
}

// SetNPCState saves goals and disposition, clamping the disposition.
//
// Clamped rather than rejected because the chronicler will move it unattended from M7: a
// runaway value must be impossible, not merely unlikely.
func (s *Store) SetNPCState(ctx context.Context, st NPCState) error {
	if st.EntityID == "" {
		return fmt.Errorf("npc state has no entity")
	}
	if st.GoalStatus == "" {
		st.GoalStatus = GoalActive
	}
	if !validGoalStatus(st.GoalStatus) {
		return fmt.Errorf("unknown goal status %q", st.GoalStatus)
	}
	if st.Disposition < DispositionMin {
		st.Disposition = DispositionMin
	}
	if st.Disposition > DispositionMax {
		st.Disposition = DispositionMax
	}

	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO npc_state
		   (entity_id, long_term_goal, short_term_goal, goal_status, next_step,
		    disposition, disposition_reason)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(entity_id) DO UPDATE SET
		   long_term_goal = excluded.long_term_goal,
		   short_term_goal = excluded.short_term_goal,
		   goal_status = excluded.goal_status,
		   next_step = excluded.next_step,
		   disposition = excluded.disposition,
		   disposition_reason = excluded.disposition_reason`,
		st.EntityID, strings.TrimSpace(st.LongTermGoal), strings.TrimSpace(st.ShortTermGoal),
		st.GoalStatus, strings.TrimSpace(st.NextStep),
		st.Disposition, strings.TrimSpace(st.DispositionReason)); err != nil {
		return fmt.Errorf("saving npc state: %w", err)
	}
	return nil
}

// AdjustDisposition moves an NPC's feeling by a delta, clamped. Used by the chronicler,
// which proposes changes it must not be able to apply without bound.
func (s *Store) AdjustDisposition(ctx context.Context, entityID string, delta int, reason string) error {
	st, err := s.NPCState(ctx, entityID)
	if err != nil {
		return err
	}
	st.Disposition += delta
	if reason != "" {
		st.DispositionReason = reason
	}
	return s.SetNPCState(ctx, st)
}
