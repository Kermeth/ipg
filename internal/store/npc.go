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

// ClosenessRange bounds how close an NPC has become to the player.
//
// Unsigned, unlike disposition, because it measures a distance rather than a feeling: there is
// no negative amount of having been through something together, and somebody who hates the
// player can still be close to them. That combination is the point — the two axes are read as
// two separate sentences in the digest, and a scene where a warm stranger and a hostile
// intimate behave identically is the scene this column exists to stop.
const (
	ClosenessMin = 0
	ClosenessMax = 3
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
	// Closeness is 0..3 and reaches the dice through rules.BondRiders, worth at most +1 and only
	// on an advance or a persuasion. A column rather than a tag, and rules.BondRiders carries the
	// argument for why — the short version is that a target's tags invert, so a relationship
	// stored as one would make its own subject harder to reach.
	//
	// No reason field beside it. DispositionReason already says why somebody feels what they
	// feel, and the episodes the chronicler writes are the history of how they got here.
	Closeness int `json:"closeness"`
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
		`SELECT `+characterColumns+`
		 FROM characters WHERE campaign_id = ? AND kind = ? ORDER BY name`,
		campaignID, KindNPC)
	if err != nil {
		return nil, fmt.Errorf("listing npcs: %w", err)
	}
	defer rows.Close()

	out := []Character{}
	for rows.Next() {
		ch, err := scanCharacter(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

// Character loads one character of either kind.
func (s *Store) Character(ctx context.Context, id string) (Character, error) {
	ch, err := scanCharacter(s.db.QueryRowContext(ctx,
		`SELECT `+characterColumns+` FROM characters WHERE id = ?`, id))
	if isNoRows(err) {
		return Character{}, ErrNotFound
	}
	if err != nil {
		return Character{}, err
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
		        disposition, disposition_reason, closeness
		 FROM npc_state WHERE entity_id = ?`, entityID)

	var st NPCState
	err := row.Scan(&st.EntityID, &st.LongTermGoal, &st.ShortTermGoal, &st.GoalStatus,
		&st.NextStep, &st.Disposition, &st.DispositionReason, &st.Closeness)
	if isNoRows(err) {
		return NPCState{EntityID: entityID, GoalStatus: GoalActive}, nil
	}
	if err != nil {
		return NPCState{}, fmt.Errorf("loading npc state: %w", err)
	}
	return st, nil
}

// AllNPCStates loads every character's state for a campaign, keyed by entity.
//
// ONE query for the whole cast rather than one per character, which is AllEffectiveTags'
// pattern and AllEffectiveTags' reason: the two callers that want this want everyone at once —
// the play screen's rail, on every refresh, and the pressure block — and a per-owner loop turns
// one read into sixty on a pool that is deliberately one connection wide.
//
// A character with no row is ABSENT from the map rather than present as a default, so the
// caller decides. NPCState answers a neutral default for a missing row because its caller asked
// about one specific person; here a missing key is the honest shape, and StateOf is the helper
// that applies the same default over it.
//
// Joined onto characters because npc_state is keyed by entity alone and carries no campaign of
// its own — the same reason AllEffectiveTags cannot simply filter.
func (s *Store) AllNPCStates(ctx context.Context, campaignID string) (map[string]NPCState, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT n.entity_id, n.long_term_goal, n.short_term_goal, n.goal_status, n.next_step,
		        n.disposition, n.disposition_reason, n.closeness
		 FROM npc_state n
		 JOIN characters c ON c.id = n.entity_id
		 WHERE c.campaign_id = ?`, campaignID)
	if err != nil {
		return nil, fmt.Errorf("loading npc states: %w", err)
	}
	defer rows.Close()

	out := map[string]NPCState{}
	for rows.Next() {
		var st NPCState
		if err := rows.Scan(&st.EntityID, &st.LongTermGoal, &st.ShortTermGoal, &st.GoalStatus,
			&st.NextStep, &st.Disposition, &st.DispositionReason, &st.Closeness); err != nil {
			return nil, fmt.Errorf("scanning npc state: %w", err)
		}
		out[st.EntityID] = st
	}
	return out, rows.Err()
}

// StateOf reads one entity out of an AllNPCStates map, applying NPCState's own default for a
// character nobody has decided anything about yet. One definition of that default, so a batched
// read and a single read cannot drift apart on what "no row" means.
func StateOf(states map[string]NPCState, entityID string) NPCState {
	if st, ok := states[entityID]; ok {
		return st
	}
	return NPCState{EntityID: entityID, GoalStatus: GoalActive}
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
	st.Disposition = min(max(st.Disposition, DispositionMin), DispositionMax)
	st.Closeness = min(max(st.Closeness, ClosenessMin), ClosenessMax)

	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO npc_state
		   (entity_id, long_term_goal, short_term_goal, goal_status, next_step,
		    disposition, disposition_reason, closeness)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(entity_id) DO UPDATE SET
		   long_term_goal = excluded.long_term_goal,
		   short_term_goal = excluded.short_term_goal,
		   goal_status = excluded.goal_status,
		   next_step = excluded.next_step,
		   disposition = excluded.disposition,
		   disposition_reason = excluded.disposition_reason,
		   closeness = excluded.closeness`,
		st.EntityID, strings.TrimSpace(st.LongTermGoal), strings.TrimSpace(st.ShortTermGoal),
		st.GoalStatus, strings.TrimSpace(st.NextStep),
		st.Disposition, strings.TrimSpace(st.DispositionReason), st.Closeness); err != nil {
		return fmt.Errorf("saving npc state: %w", err)
	}
	return nil
}

// AdjustDisposition moves an NPC's feeling by a delta, clamped. Used by the chronicler,
// which proposes changes it must not be able to apply without bound.
func (s *Store) AdjustDisposition(ctx context.Context, entityID string, delta int, reason string) error {
	return s.AdjustFeelings(ctx, entityID, delta, 0, reason)
}

// AdjustFeelings moves BOTH of an NPC's feelings about the player at once, clamped, leaving a
// zero delta's column untouched.
//
// One call because a resolved roll moves both — rules.Result reports DispositionShift and
// ClosenessShift together under one guard — and two calls were two read-modify-writes on the
// same row, the second re-reading what the first had just written. It is also the only way the
// pair lands atomically: between two separate upserts the row could be read half-moved.
//
// No reason argument for closeness, unlike disposition. Nothing writes a sentence about it: Go
// moves it from a resolved roll and the sheet edits it by hand, and inventing prose for either
// would mean writing it in the campaign's narrative language, which Go does nowhere in this app.
func (s *Store) AdjustFeelings(ctx context.Context, entityID string, disposition, closeness int, reason string) error {
	if disposition == 0 && closeness == 0 && reason == "" {
		return nil
	}
	return s.adjustNPCState(ctx, entityID, func(st *NPCState) {
		st.Disposition += disposition
		st.Closeness += closeness
		if reason != "" {
			st.DispositionReason = reason
		}
	})
}

// AdjustCloseness moves how close an NPC has become by a delta, clamped. AdjustFeelings is what
// a resolved roll calls; this is for a caller that has only the one number.
func (s *Store) AdjustCloseness(ctx context.Context, entityID string, delta int) error {
	return s.AdjustFeelings(ctx, entityID, 0, delta, "")
}

// adjustNPCState is the read-modify-write the Adjust helpers are. SetNPCState does the
// clamping, so a mutator may move a field past a bound without checking.
func (s *Store) adjustNPCState(ctx context.Context, entityID string, mut func(*NPCState)) error {
	st, err := s.NPCState(ctx, entityID)
	if err != nil {
		return err
	}
	mut(&st)
	return s.SetNPCState(ctx, st)
}
