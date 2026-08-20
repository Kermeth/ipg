package store

import (
	"context"
	"fmt"
	"strings"
)

// Turn roles.
const (
	RolePlayer   = "player"
	RoleNarrator = "narrator"
	RoleNPC      = "npc"
	RoleSystem   = "system"
)

// Turn is one entry in the transcript.
type Turn struct {
	ID         string `json:"id"`
	CampaignID string `json:"campaignId"`
	SceneID    string `json:"sceneId"`
	Idx        int    `json:"idx"`
	Role       string `json:"role"`
	// Speaker is the NPC's name for an npc turn, empty otherwise.
	//
	// Stored with the turn because the transcript outlives the session: without it, reopening
	// a campaign turned every past NPC line into an anonymous one.
	Speaker string `json:"speaker"`
	Content string `json:"content"`
	Tokens  int    `json:"tokens"`
}

// Scene groups turns and bounds tag expiry.
type Scene struct {
	ID          string `json:"id"`
	CampaignID  string `json:"campaignId"`
	Title       string `json:"title"`
	StartedTurn int    `json:"startedTurn"`
	EndedTurn   int    `json:"endedTurn"`
	Summary     string `json:"summary"`
}

// CurrentScene returns the campaign's open scene, creating one if none is open.
//
// A scene always exists during play: it is what `scene`-scoped tags expire against, and what
// the chronicler will later summarise.
func (s *Store) CurrentScene(ctx context.Context, campaignID string) (Scene, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, campaign_id, title, started_turn, COALESCE(ended_turn, 0), summary
		 FROM scenes WHERE campaign_id = ? AND ended_turn IS NULL
		 ORDER BY started_turn DESC, id LIMIT 1`, campaignID)

	var sc Scene
	err := row.Scan(&sc.ID, &sc.CampaignID, &sc.Title, &sc.StartedTurn, &sc.EndedTurn, &sc.Summary)
	if err == nil {
		return sc, nil
	}
	if !isNoRows(err) {
		return Scene{}, fmt.Errorf("loading current scene: %w", err)
	}

	c, err := s.Campaign(ctx, campaignID)
	if err != nil {
		return Scene{}, err
	}
	id, err := newID(prefixScene)
	if err != nil {
		return Scene{}, err
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO scenes (id, campaign_id, title, started_turn, summary)
		 VALUES (?, ?, '', ?, '')`, id, campaignID, c.TurnCounter); err != nil {
		return Scene{}, fmt.Errorf("creating scene: %w", err)
	}
	return Scene{ID: id, CampaignID: campaignID, StartedTurn: c.TurnCounter}, nil
}

// EndScene closes the open scene and expires its scene-scoped tags.
func (s *Store) EndScene(ctx context.Context, campaignID string) error {
	c, err := s.Campaign(ctx, campaignID)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE scenes SET ended_turn = ? WHERE campaign_id = ? AND ended_turn IS NULL`,
		c.TurnCounter, campaignID); err != nil {
		return fmt.Errorf("ending scene: %w", err)
	}
	return nil
}

// AppendTurn records a turn and advances the campaign's turn counter.
//
// Both happen in one transaction: the counter seeds the RNG for every roll, so a turn that
// landed without advancing it would replay the previous turn's dice.
func (s *Store) AppendTurn(ctx context.Context, campaignID, sceneID, role, speaker, content string, tokens int) (Turn, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return Turn{}, fmt.Errorf("turn content is empty")
	}
	id, err := newID(prefixTurn)
	if err != nil {
		return Turn{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Turn{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	var idx int
	if err := tx.QueryRowContext(ctx,
		`SELECT turn_counter FROM campaigns WHERE id = ?`, campaignID).Scan(&idx); err != nil {
		if isNoRows(err) {
			return Turn{}, ErrNotFound
		}
		return Turn{}, fmt.Errorf("reading turn counter: %w", err)
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO turns (id, campaign_id, scene_id, idx, role, speaker, content, tokens)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, campaignID, nullable(sceneID), idx, role, strings.TrimSpace(speaker), content, tokens); err != nil {
		return Turn{}, fmt.Errorf("inserting turn: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE campaigns SET turn_counter = turn_counter + 1 WHERE id = ?`, campaignID); err != nil {
		return Turn{}, fmt.Errorf("advancing turn counter: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Turn{}, fmt.Errorf("commit: %w", err)
	}

	return Turn{
		ID: id, CampaignID: campaignID, SceneID: sceneID,
		Idx: idx, Role: role, Speaker: strings.TrimSpace(speaker),
		Content: content, Tokens: tokens,
	}, nil
}

// RecentTurns returns the last n turns in chronological order — the shape a prompt needs.
func (s *Store) RecentTurns(ctx context.Context, campaignID string, n int) ([]Turn, error) {
	if n <= 0 {
		return []Turn{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, campaign_id, COALESCE(scene_id, ''), idx, role, speaker, content, tokens
		 FROM turns WHERE campaign_id = ?
		 ORDER BY idx DESC, id DESC LIMIT ?`, campaignID, n)
	if err != nil {
		return nil, fmt.Errorf("listing turns: %w", err)
	}
	defer rows.Close()

	out := []Turn{}
	for rows.Next() {
		var t Turn
		if err := rows.Scan(&t.ID, &t.CampaignID, &t.SceneID, &t.Idx, &t.Role, &t.Speaker, &t.Content, &t.Tokens); err != nil {
			return nil, fmt.Errorf("scanning turn: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Queried newest-first to use the index; reverse for chronological reading.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
