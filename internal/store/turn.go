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
	// PlanStep is the scene-plan step this beat advanced, empty when it advanced none — which
	// is most beats, and a campaign with no plan at all.
	//
	// Stored on the beat that ENACTED it, for Move's two reasons. Retry reuses the beat rather
	// than re-deciding it, so a retried narration must not re-pick which step it was about;
	// and after a plan has been revised out from under the scene, the transcript is the only
	// place left that says what each beat was building toward.
	PlanStep string `json:"planStep"`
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
	// Pace is how hard the world may press here: agents.PaceCalm, PaceEven or
	// PacePressing. Never empty — the column is NOT NULL with a default, and every scene
	// recorded before migration 023 reads as PaceEven, which is defined to be exactly the
	// behaviour it was played under.
	//
	// ON the struct, where place_id deliberately is not. A place id is a handle nothing on
	// a screen can read without a second query; a pace is the value itself, and
	// PlayView.Scene is this whole struct, so it reaches the rail for free.
	Pace string `json:"pace"`
}

// CurrentScene returns the campaign's open scene, creating one if none is open.
//
// A scene always exists during play: it is what `scene`-scoped tags expire against, and what
// the chronicler will later summarise.
func (s *Store) CurrentScene(ctx context.Context, campaignID string) (Scene, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, campaign_id, title, started_turn, COALESCE(ended_turn, 0), summary, pace
		 FROM scenes WHERE campaign_id = ? AND ended_turn IS NULL
		 ORDER BY started_turn DESC, id LIMIT 1`, campaignID)

	var sc Scene
	err := row.Scan(&sc.ID, &sc.CampaignID, &sc.Title, &sc.StartedTurn, &sc.EndedTurn,
		&sc.Summary, &sc.Pace)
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
	// Pace is set from the column's default rather than read back, so this literal has to
	// agree with migration 023. It is a hand-built struct and not a re-read of the row,
	// which makes it the easiest thing in this function to forget: every reader between
	// here and the next SELECT — openScene's own, on the very next line of the close —
	// sees what is written here and nothing else. Pinned by a test in the root package,
	// where the store writes a scene and the agents' vocabulary reads it back.
	return Scene{
		ID: id, CampaignID: campaignID, StartedTurn: c.TurnCounter, Pace: defaultPace,
	}, nil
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

// defaultPace is what migration 023 writes for a scene nobody has decided about.
//
// A literal rather than a reference to agents.PaceEven: internal/store does not import
// internal/agents and must not start — the store is where rows live, not where the meaning of
// a slug lives. The two are pinned together by a test in the root package, which is the same
// arrangement every other slug in this schema has with its catalog.
const defaultPace = "even"

// SetScenePace records how hard the world may press in one scene.
//
// SetScenePlace's shape, including its restraint: the value is written as given and never
// checked against a vocabulary, because the vocabulary is agents.ValidPaces and this package
// does not know it. The service validates at the door. An unrecognised value that got here
// anyway degrades to today's behaviour, since agents.NormalizePace answers PaceEven for
// anything it does not know.
func (s *Store) SetScenePace(ctx context.Context, campaignID, sceneID, pace string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE scenes SET pace = ? WHERE id = ? AND campaign_id = ?`,
		strings.TrimSpace(pace), sceneID, campaignID)
	if err != nil {
		return fmt.Errorf("setting scene pace: %w", err)
	}
	// A refusal rather than a silent no-op, so a stale scene id on a screen says so.
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

// RecentPaces lists the paces of the scenes that have CLOSED, most recent first.
//
// Its own query rather than Scenes(): that read carries every title and summary a campaign has
// ever held, and this wants four short strings on every scene close.
//
// Closed only. The scene still open is the one whose pace is about to be decided, and counting
// it would make the rhythm read its own answer back.
func (s *Store) RecentPaces(ctx context.Context, campaignID string, n int) ([]string, error) {
	if n <= 0 {
		return []string{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT pace FROM scenes WHERE campaign_id = ? AND ended_turn IS NOT NULL
		 ORDER BY ended_turn DESC, id DESC LIMIT ?`, campaignID, n)
	if err != nil {
		return nil, fmt.Errorf("listing scene paces: %w", err)
	}
	defer rows.Close()

	out := []string{}
	for rows.Next() {
		var pace string
		if err := rows.Scan(&pace); err != nil {
			return nil, fmt.Errorf("scanning scene pace: %w", err)
		}
		out = append(out, pace)
	}
	return out, rows.Err()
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
	PlanStep   string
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
		`INSERT INTO turns (id, campaign_id, scene_id, idx, role, speaker, content, outcome, effects, move, plan_step, roll, tokens)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, d.CampaignID, nullable(d.SceneID), idx, d.Role, speaker, content,
		outcome, effects, move, strings.TrimSpace(d.PlanStep), roll, d.Tokens); err != nil {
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
		Move: move, PlanStep: strings.TrimSpace(d.PlanStep), Roll: d.Roll, Tokens: d.Tokens,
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
		`SELECT id, campaign_id, COALESCE(scene_id, ''), idx, role, speaker, content, outcome, effects, move, plan_step, roll, tokens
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
		`SELECT id, campaign_id, COALESCE(scene_id, ''), idx, role, speaker, content, outcome, effects, move, plan_step, roll, tokens
		 FROM turns WHERE campaign_id = ? AND scene_id = ?
		 ORDER BY idx DESC, id DESC LIMIT ?`, campaignID, sceneID, n)
}

// RecentMoves lists the moves made in one scene, MOST RECENT FIRST.
//
// Newest-first is the order the pacing rule reads in — "were the last two hard?" — and the
// order the Director's prompt lists them in, so reversing it here would only make both
// callers reverse it back.
//
// Turns with no move are SKIPPED, and for one milestone they were not — which made the whole
// pacing rule inert, silently, in every campaign. The reasoning for keeping them was that a
// beat nobody chose a move for breaks a run of hard or quiet ones and dropping it would join
// two runs that were never consecutive. That is true of a beat. It is not true of the rows
// this actually returned: the player's own line is not a beat, it is the INPUT to one, and
// `Submit` appends it before the Director runs — so the newest row was always an empty string,
// `agents.runOf` stopped on it, and every run was length zero. `PatienceLimit` never once
// fired. Measured on a real campaign: 32 turns, 7 moves, all of them soft, the world signalling
// an approaching threat five times and never landing it.
//
// An NPC reply is skipped for the stronger version of the same argument. The fuse exists so
// that a scene where nobody rolls can still go wrong, and a scene carried by dialogue is
// exactly that scene — so counting each reply as a run-breaker disarmed the rule precisely
// where it was needed. What is left is what the name says: the last n BEATS the Director
// chose, consecutive among beats, which is the unit every run rule is phrased in.
func (s *Store) RecentMoves(ctx context.Context, campaignID, sceneID string, n int) ([]string, error) {
	if n <= 0 || sceneID == "" {
		return []string{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT move FROM turns WHERE campaign_id = ? AND scene_id = ? AND move != ''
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

// PacingMoves lists the last n BEATS of the CAMPAIGN, most recent first, across scene
// boundaries.
//
// RecentMoves is scene-scoped and stays that way: it feeds the Director's prompt, which says
// "already made in this scene" and means it. This one feeds the pacing RULE, and patience is
// not a property of a scene. A curtain is not a press.
//
// That distinction is the second half of the defect RecentMoves' own comment documents. The
// first half was blanks breaking every run; this one is the boundary resetting them. agents.
// AllowedMoves computes `patient` from a run of soft beats, and `patient` is the only route by
// which inflict-a-cost, separate-them, take-away-their-footing and turn-their-move-back-on-them
// reach a turn with no dice in it — so with a scene-scoped window those four were unreachable
// at the START of every scene in the game, and a scene rarely holds PatienceLimit beats before
// the curtain wipes them. The reported symptom was a monster foreshadowed across three scenes
// that never once arrived: three scenes of soft beats, and a fuse that never got past one.
//
// Same skip rule as RecentMoves and for its reasons: a turn with no move is not a beat. The
// scene opening's own narration carries no move either, so a curtain does not break a run —
// which is exactly what it should not do.
func (s *Store) PacingMoves(ctx context.Context, campaignID string, n int) ([]string, error) {
	if n <= 0 {
		return []string{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT move FROM turns WHERE campaign_id = ? AND move != ''
		 ORDER BY idx DESC, id DESC LIMIT ?`, campaignID, n)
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
			&t.Content, &t.Outcome, &t.Effects, &t.Move, &t.PlanStep, &roll, &t.Tokens); err != nil {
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
		`SELECT id, campaign_id, title, started_turn, COALESCE(ended_turn, 0), summary, pace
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
			&sc.EndedTurn, &sc.Summary, &sc.Pace); err != nil {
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
