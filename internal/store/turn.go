package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/rules"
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
	// Move is the Director's beat for this turn, empty when nobody chose one: a slug from
	// the move catalog, stored for the same two reasons Outcome is. The pacing rule reads the
	// last few from the transcript, so holding them in memory would reset how hard the world
	// has been pushing every time the app restarts; and a retry reuses the move verbatim,
	// because a beat whose move was re-picked is a different beat.
	Move string `json:"move"`
	// Outcome is the roll readout that produced this reply, empty when no dice were thrown.
	//
	// Stored rather than recomputed: rolls derive from (seed, turn) and resolving a check
	// applies tags as it goes, so re-deriving it later would change the dice and apply the
	// consequences a second time.
	Outcome string `json:"outcome"`
	// Effects is what the dice CHANGED, as one rendered line naming the people it changed —
	// "Trancos is wounded. The Guard has drawn a weapon." Empty when no dice were thrown and
	// when they threw but changed nothing.
	//
	// Outcome says what the roll WAS; this says what it DID, and the two are not recoverable
	// from each other. A player once had to ask why they were carrying a wound, because the
	// beat describing the miss that caused it never mentioned being hurt: the Narrator is
	// handed the readout, and the readout is arithmetic. See migration 016.
	//
	// Rendered rather than structured, like Outcome and for the same reason — a prompt wants a
	// sentence — and carrying names resolved at the time, like Speaker and for the same
	// reason: the walk-on it names may be gone by the time anyone reads it back.
	Effects string `json:"effects"`
	// Roll is the same throw as a structure, nil when no dice were thrown or when the turn
	// predates migration 010.
	//
	// A pointer rather than a zero value, because a Detail full of zeroes is a legible roll —
	// snake eyes, no modifiers, a MISS — and the screen must be able to tell "there was no
	// check here" from "the check went badly". Outcome stays beside it: that line is what the
	// Narrator's prompt receives, and a prompt wants a sentence, not a tree.
	Roll *rules.Detail `json:"roll,omitempty"`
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
	// The new scene inherits where the last one was. Ending a scene is a transition, not a
	// journey: the player is still in the tavern unless they walk out of it, and a scene that
	// silently began nowhere would take the Narrator's only statement of place away at exactly
	// the moment the transcript was cleared and nothing else remembered it.
	//
	// Done here rather than in EndScene so it holds for every path that opens a scene,
	// including the one where the model was unreachable and no opening beat was written.
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO scenes (id, campaign_id, title, started_turn, summary, place_id)
		 VALUES (?, ?, '', ?, '',
		         (SELECT place_id FROM scenes
		           WHERE campaign_id = ? AND ended_turn IS NOT NULL
		           ORDER BY ended_turn DESC, id DESC LIMIT 1))`,
		id, campaignID, c.TurnCounter, campaignID); err != nil {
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

// TurnDraft is one entry on its way into the transcript.
//
// A struct rather than a ninth positional parameter: seven of them would be strings, and a
// call reading `"", "", ""` is a mistake no compiler and no reviewer catches. It became worth
// the churn when the Director gave a turn a move to remember beside its outcome.
type TurnDraft struct {
	CampaignID string
	SceneID    string
	Role       string
	Speaker    string
	Content    string
	Outcome    string
	Effects    string
	Move       string
	Tokens     int
	// Roll is the structured throw behind Outcome, nil when there were no dice.
	Roll *rules.Detail
}

// AppendTurn records a turn and advances the campaign's turn counter.
//
// Both happen in one transaction: the counter seeds the RNG for every roll, so a turn that
// landed without advancing it would replay the previous turn's dice.
func (s *Store) AppendTurn(ctx context.Context, d TurnDraft) (Turn, error) {
	content := strings.TrimSpace(d.Content)
	if content == "" {
		return Turn{}, fmt.Errorf("turn content is empty")
	}
	speaker, outcome, move := strings.TrimSpace(d.Speaker), strings.TrimSpace(d.Outcome), strings.TrimSpace(d.Move)
	effects := strings.TrimSpace(d.Effects)
	id, err := newID(prefixTurn)
	if err != nil {
		return Turn{}, err
	}
	// A roll that will not marshal is a bug in rules.Detail, not a reason to lose the turn:
	// the prose the player just watched arrive matters more than the arithmetic beside it,
	// and Outcome still carries the same numbers as a line of text.
	roll := ""
	if d.Roll != nil {
		if encoded, err := json.Marshal(d.Roll); err == nil {
			roll = string(encoded)
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Turn{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	var idx int
	if err := tx.QueryRowContext(ctx,
		`SELECT turn_counter FROM campaigns WHERE id = ?`, d.CampaignID).Scan(&idx); err != nil {
		if isNoRows(err) {
			return Turn{}, ErrNotFound
		}
		return Turn{}, fmt.Errorf("reading turn counter: %w", err)
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO turns (id, campaign_id, scene_id, idx, role, speaker, content, outcome, effects, move, roll, tokens)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, d.CampaignID, nullable(d.SceneID), idx, d.Role, speaker, content,
		outcome, effects, move, roll, d.Tokens); err != nil {
		return Turn{}, fmt.Errorf("inserting turn: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE campaigns SET turn_counter = turn_counter + 1 WHERE id = ?`, d.CampaignID); err != nil {
		return Turn{}, fmt.Errorf("advancing turn counter: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Turn{}, fmt.Errorf("commit: %w", err)
	}

	return Turn{
		ID: id, CampaignID: d.CampaignID, SceneID: d.SceneID,
		Idx: idx, Role: d.Role, Speaker: speaker,
		Content: content, Outcome: outcome, Effects: effects,
		Move: move, Roll: d.Roll, Tokens: d.Tokens,
	}, nil
}

// UpdateTurn rewrites one turn's prose, and nothing else.
//
// Content only, deliberately. idx anchors the roll's (seed, turn) point and every tag lifetime
// measured against it; role and speaker are what the transcript remembers about who was
// talking after the session that knew is gone; and outcome, effects, move and roll are the
// record of what the engine already decided and already applied. A screen that let any of those be typed
// over would be offering to edit history rather than to fix a sentence.
func (s *Store) UpdateTurn(ctx context.Context, campaignID, turnID, content string) error {
	content = strings.TrimSpace(content)
	if content == "" {
		return fmt.Errorf("turn content is empty")
	}
	// Tokens are left as they were. The count fed a budget at the moment the turn was
	// generated; recomputing it here would need the model's tokeniser, and guessing would be
	// worse than a slightly stale number on a turn a person shortened by hand.
	res, err := s.db.ExecContext(ctx,
		`UPDATE turns SET content = ? WHERE id = ? AND campaign_id = ?`, content, turnID, campaignID)
	if err != nil {
		return fmt.Errorf("updating turn: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteTurn removes one turn.
//
// The campaign's turn counter is deliberately NOT rewound. Rolls derive from (seed, turn), so
// reusing a turn number would mean two different generations sharing one point in the
// sequence, and tag lifetimes are measured against the same counter. A gap in idx costs
// nothing: every read orders by it rather than counting.
func (s *Store) DeleteTurn(ctx context.Context, campaignID, turnID string) error {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM turns WHERE id = ? AND campaign_id = ?`, turnID, campaignID)
	if err != nil {
		return fmt.Errorf("deleting turn: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RecentTurns returns the last n turns of the campaign in chronological order — the shape a
// prompt needs.
//
// Campaign-wide, so it crosses scene boundaries. Use SceneTurns for anything the player reads
// or the model is prompted with; this one is for the few callers that genuinely mean "the last
// thing that happened", such as finding the reply a retry is about to rewrite.
func (s *Store) RecentTurns(ctx context.Context, campaignID string, n int) ([]Turn, error) {
	if n <= 0 {
		return []Turn{}, nil
	}
	return s.queryTurns(ctx,
		`SELECT id, campaign_id, COALESCE(scene_id, ''), idx, role, speaker, content, outcome, effects, move, roll, tokens
		 FROM turns WHERE campaign_id = ?
		 ORDER BY idx DESC, id DESC LIMIT ?`, campaignID, n)
}

// SceneTurns returns the last n turns of one scene, in chronological order.
//
// A scene is the unit the player reads and the model is prompted with. Carrying the previous
// scene's turns past its ending would mean the transcript never visibly closes and the Narrator
// keeps answering a situation that is over — what the scene summary exists to replace.
func (s *Store) SceneTurns(ctx context.Context, campaignID, sceneID string, n int) ([]Turn, error) {
	if n <= 0 || sceneID == "" {
		return []Turn{}, nil
	}
	return s.queryTurns(ctx,
		`SELECT id, campaign_id, COALESCE(scene_id, ''), idx, role, speaker, content, outcome, effects, move, roll, tokens
		 FROM turns WHERE campaign_id = ? AND scene_id = ?
		 ORDER BY idx DESC, id DESC LIMIT ?`, campaignID, sceneID, n)
}

// RecentMoves lists the moves made in one scene, MOST RECENT FIRST.
//
// Newest-first is the order the pacing rule reads in — "were the last two hard?" — and the
// order the Director's prompt lists them in, so reversing it here would only make both
// callers reverse it back.
//
// Turns with no move (the player's own lines, NPC replies, and everything recorded before the
// Director existed) are included as empty strings rather than skipped: a beat nobody chose a
// move for breaks a run of hard or quiet ones, and dropping it would silently join two runs
// that were never consecutive.
func (s *Store) RecentMoves(ctx context.Context, campaignID, sceneID string, n int) ([]string, error) {
	if n <= 0 || sceneID == "" {
		return []string{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT move FROM turns WHERE campaign_id = ? AND scene_id = ?
		 ORDER BY idx DESC, id DESC LIMIT ?`, campaignID, sceneID, n)
	if err != nil {
		return nil, fmt.Errorf("listing moves: %w", err)
	}
	defer rows.Close()

	out := []string{}
	for rows.Next() {
		var move string
		if err := rows.Scan(&move); err != nil {
			return nil, fmt.Errorf("scanning move: %w", err)
		}
		out = append(out, move)
	}
	return out, rows.Err()
}

// queryTurns runs a newest-first query and hands back the rows oldest-first.
func (s *Store) queryTurns(ctx context.Context, query string, args ...any) ([]Turn, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing turns: %w", err)
	}
	defer rows.Close()

	out := []Turn{}
	for rows.Next() {
		var t Turn
		var roll string
		if err := rows.Scan(&t.ID, &t.CampaignID, &t.SceneID, &t.Idx, &t.Role, &t.Speaker,
			&t.Content, &t.Outcome, &t.Effects, &t.Move, &roll, &t.Tokens); err != nil {
			return nil, fmt.Errorf("scanning turn: %w", err)
		}
		// Unreadable JSON leaves Roll nil, which is what every turn written before migration
		// 010 looks like anyway. The transcript renders without it; refusing to load the
		// scene over one malformed blob would lose the prose as well.
		if roll != "" {
			var d rules.Detail
			if err := json.Unmarshal([]byte(roll), &d); err == nil {
				t.Roll = &d
			}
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

// Scenes lists every scene of a campaign, newest first.
//
// EndedTurn is 0 for the scene still open, which is also the value a scene that ended on turn
// zero would carry — a scene with no turns in it at all. The distinction has no consequence
// for any reader, since both are equally empty.
func (s *Store) Scenes(ctx context.Context, campaignID string) ([]Scene, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, campaign_id, title, started_turn, COALESCE(ended_turn, 0), summary
		 FROM scenes WHERE campaign_id = ?
		 ORDER BY started_turn DESC, id DESC`, campaignID)
	if err != nil {
		return nil, fmt.Errorf("listing scenes: %w", err)
	}
	defer rows.Close()

	out := []Scene{}
	for rows.Next() {
		var sc Scene
		if err := rows.Scan(&sc.ID, &sc.CampaignID, &sc.Title, &sc.StartedTurn,
			&sc.EndedTurn, &sc.Summary); err != nil {
			return nil, fmt.Errorf("scanning scene: %w", err)
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

// SetSceneRecord names a scene and stores the account of it.
//
// Both fields are left alone when the incoming value is empty, so a chronicler pass that
// produced a summary but no title cannot blank a title an earlier pass wrote.
func (s *Store) SetSceneRecord(ctx context.Context, sceneID, title, summary string) error {
	title, summary = strings.TrimSpace(title), strings.TrimSpace(summary)
	if title == "" && summary == "" {
		return nil
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE scenes
		    SET title   = CASE WHEN ? = '' THEN title   ELSE ? END,
		        summary = CASE WHEN ? = '' THEN summary ELSE ? END
		  WHERE id = ?`, title, title, summary, summary, sceneID); err != nil {
		return fmt.Errorf("recording scene: %w", err)
	}
	return nil
}

// FactsInScene returns what was recorded during one scene, most salient first.
func (s *Store) FactsInScene(ctx context.Context, campaignID, sceneID string) ([]Fact, error) {
	if sceneID == "" {
		return []Fact{}, nil
	}
	return s.queryFacts(ctx,
		`SELECT id, campaign_id, text, COALESCE(scene_id, ''), created_turn, salience
		 FROM facts WHERE campaign_id = ? AND scene_id = ?
		 ORDER BY salience DESC, created_turn DESC`, campaignID, sceneID)
}

// TurnsPerScene counts the turns recorded in each scene of a campaign.
func (s *Store) TurnsPerScene(ctx context.Context, campaignID string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT COALESCE(scene_id, ''), COUNT(*) FROM turns
		 WHERE campaign_id = ? GROUP BY scene_id`, campaignID)
	if err != nil {
		return nil, fmt.Errorf("counting turns per scene: %w", err)
	}
	defer rows.Close()

	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("scanning scene count: %w", err)
		}
		out[id] = n
	}
	return out, rows.Err()
}
