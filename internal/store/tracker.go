package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// CharacterState is a character's tracked state. A character with no row has the zero state.
type CharacterState struct {
	CharacterID string   `json:"characterId"`
	Outfit      string   `json:"outfit"`
	Inventory   []string `json:"inventory"`
	Mood        string   `json:"mood"`
	Relation    string   `json:"relation"`
	Closeness   int      `json:"closeness"`
	// Position is where they are in the scene's place and how. It belongs to one presence:
	// PositionScene is the scene and PositionIdx the message counter when it was set.
	Position      string `json:"position"`
	PositionScene string `json:"positionScene"`
	PositionIdx   int    `json:"positionIdx"`
	// Spot is which named part of the place they are in ("bar"), under the position's stamp.
	Spot string `json:"spot"`
	// Garments are what they wear piece by piece; GarmentsScene is the scene they were last
	// written in, where the garments that came off show. Outfit is then derived from them.
	Garments      []Garment `json:"garments"`
	GarmentsScene string    `json:"garmentsScene"`
	// Not part of the tracker snapshot. Undo always uses the live boundaries.
	EditedFrom StateEdits `json:"-"`
}

// StateEdits holds the first message index that can change each corrected
// field. Zero permits all messages, including on pre-existing campaigns.
type StateEdits struct {
	Inventory int `json:"inventory,omitempty"`
	Outfit    int `json:"outfit,omitempty"`
	Position  int `json:"position,omitempty"`
	Mood      int `json:"mood,omitempty"`
	Relation  int `json:"relation,omitempty"`
	Closeness int `json:"closeness,omitempty"`
}

// Garment is one piece of clothing: state is worn, open or off; where says where an "off"
// garment is.
type Garment struct {
	Item  string `json:"item"`
	State string `json:"state"`
	Where string `json:"where,omitempty"`
}

// States returns the tracked state of every character in a world that has one, by id.
func (s *Store) States(ctx context.Context, worldID string) (map[string]CharacterState, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT cs.character_id, cs.outfit, cs.inventory, cs.mood, cs.relation, cs.closeness,
		     cs.position, cs.position_scene, cs.position_idx, cs.spot, cs.garments, cs.garments_scene, cs.edited_from
		 FROM character_state cs JOIN characters c ON c.id = cs.character_id
		 WHERE c.world_id = ?`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing states: %w", err)
	}
	defer rows.Close()
	out := map[string]CharacterState{}
	for rows.Next() {
		var st CharacterState
		var inv, garments, edits string
		if err := rows.Scan(&st.CharacterID, &st.Outfit, &inv, &st.Mood, &st.Relation, &st.Closeness,
			&st.Position, &st.PositionScene, &st.PositionIdx, &st.Spot, &garments, &st.GarmentsScene, &edits); err != nil {
			return nil, err
		}
		if edits != "{}" {
			if err := json.Unmarshal([]byte(edits), &st.EditedFrom); err != nil {
				return nil, fmt.Errorf("reading state edits: %w", err)
			}
		}
		if json.Unmarshal([]byte(garments), &st.Garments) != nil || st.Garments == nil {
			st.Garments = []Garment{}
		}
		if json.Unmarshal([]byte(inv), &st.Inventory) != nil || st.Inventory == nil {
			st.Inventory = []string{}
		}
		out[st.CharacterID] = st
	}
	return out, rows.Err()
}

// SetState writes tracked fields, leaving the user's edit boundaries intact.
// It returns ErrNotFound when the character does not exist.
func (s *Store) SetState(ctx context.Context, st CharacterState) error {
	if st.Inventory == nil {
		st.Inventory = []string{}
	}
	inv, _ := json.Marshal(st.Inventory)
	if st.Garments == nil {
		st.Garments = []Garment{}
	}
	garments, _ := json.Marshal(st.Garments)
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO character_state (character_id, outfit, inventory, mood, relation, closeness,
		     position, position_scene, position_idx, spot, garments, garments_scene, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (character_id) DO UPDATE SET outfit = excluded.outfit, inventory = excluded.inventory,
		     mood = excluded.mood, relation = excluded.relation, closeness = excluded.closeness,
		     position = excluded.position, position_scene = excluded.position_scene,
		     position_idx = excluded.position_idx, spot = excluded.spot, garments = excluded.garments,
		     garments_scene = excluded.garments_scene, updated_at = excluded.updated_at`,
		st.CharacterID, st.Outfit, string(inv), st.Mood, st.Relation, st.Closeness,
		st.Position, st.PositionScene, st.PositionIdx, st.Spot, string(garments), st.GarmentsScene, time.Now().Unix())
	if err != nil {
		// The character is gone, e.g. deleted since the tracker pass that is now undone.
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return ErrNotFound
		}
		return fmt.Errorf("writing state: %w", err)
	}
	return nil
}

// SetEditedState commits a manual correction with its field boundaries.
func (s *Store) SetEditedState(ctx context.Context, st CharacterState) error {
	return s.Atomic(ctx, func(tx *Store) error {
		if err := tx.SetState(ctx, st); err != nil {
			return err
		}
		b, err := json.Marshal(st.EditedFrom)
		if err != nil {
			return err
		}
		return tx.affectOne(ctx, "recording state edits",
			`UPDATE character_state SET edited_from = ? WHERE character_id = ?`, string(b), st.CharacterID)
	})
}

// TrackedIdx is the last message index the tracker pass has read (-1 for none).
func (s *Store) TrackedIdx(ctx context.Context, worldID string) (int, error) {
	var idx int
	err := s.db.QueryRowContext(ctx, `SELECT tracked_idx FROM worlds WHERE id = ?`, worldID).Scan(&idx)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return idx, err
}

// SetTrackedIdx moves the tracker's read position.
func (s *Store) SetTrackedIdx(ctx context.Context, worldID string, idx int) error {
	return s.affectOne(ctx, "setting tracked index", `UPDATE worlds SET tracked_idx = ? WHERE id = ?`, idx, worldID)
}

// TrackerUpdate is one recorded tracker pass.
type TrackerUpdate struct {
	ID        string `json:"id"`
	WorldID   string `json:"worldId"`
	MessageID string `json:"messageId"`
	Delta     string `json:"delta"`
	Before    string `json:"-"`
	CreatedAt int64  `json:"createdAt"`
}

// AddTrackerUpdate records a pass.
func (s *Store) AddTrackerUpdate(ctx context.Context, worldID, messageID, delta, before string) (TrackerUpdate, error) {
	id, err := newID(prefixTracker)
	if err != nil {
		return TrackerUpdate{}, err
	}
	u := TrackerUpdate{ID: id, WorldID: worldID, MessageID: messageID, Delta: delta, Before: before, CreatedAt: time.Now().UnixNano()}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO tracker_updates (id, world_id, message_id, delta, before, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		u.ID, u.WorldID, u.MessageID, u.Delta, u.Before, u.CreatedAt); err != nil {
		return TrackerUpdate{}, fmt.Errorf("recording tracker update: %w", err)
	}
	return u, nil
}

// TrackerUpdates lists a world's most recent passes, newest first.
func (s *Store) TrackerUpdates(ctx context.Context, worldID string, limit int) ([]TrackerUpdate, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, world_id, message_id, delta, before, created_at FROM tracker_updates
		 WHERE world_id = ? ORDER BY created_at DESC, rowid DESC LIMIT ?`, worldID, limit)
	if err != nil {
		return nil, fmt.Errorf("listing tracker updates: %w", err)
	}
	defer rows.Close()
	out := []TrackerUpdate{}
	for rows.Next() {
		var u TrackerUpdate
		if err := rows.Scan(&u.ID, &u.WorldID, &u.MessageID, &u.Delta, &u.Before, &u.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// DeleteTrackerUpdate forgets a pass (after undoing it).
func (s *Store) DeleteTrackerUpdate(ctx context.Context, id string) error {
	return s.affectOne(ctx, "deleting tracker update", `DELETE FROM tracker_updates WHERE id = ?`, id)
}
