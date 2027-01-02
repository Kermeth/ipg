package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Character arcs (migration 027): growth kept beside the card, written by one pass per ended
// scene. A pass row marks its scene done; deleting it deletes what it wrote (rows, rolls,
// reflections) and, through replaced_by's ON DELETE SET NULL, brings back what it replaced.

// Arc row kinds.
const (
	ArcChange  = "change"
	ArcOpinion = "opinion"
	ArcKnack   = "knack"
	ArcScar    = "scar"
	ArcWant    = "want"
	// A goal that ended: a row of the pass that ended it, holding the goal's text, while the
	// want itself is replaced by that pass. Deleting the pass then brings the goal back.
	ArcAchieved = "achieved"
	ArcLost     = "lost"
)

// Arc row statuses. Offered and declined are the player's earned tags only.
const (
	ArcLive     = "live"
	ArcOffered  = "offered"
	ArcDeclined = "declined"
)

// OriginReflection is a conclusion a character drew from what they witnessed, written by an
// arc pass and witnessed by them alone.
const OriginReflection = "reflection"

const prefixArc = "arc"
const prefixArcPass = "arp"

// ArcRow is one change, opinion, earned tag or want.
type ArcRow struct {
	ID          string `json:"id"`
	CharacterID string `json:"characterId"`
	Kind        string `json:"kind"`
	Text        string `json:"text"`
	// AboutID identifies the subject of an opinion, or the player for a
	// change recording how this character now sees them. A change about the
	// character themselves came from a goal ending, and is private to them.
	AboutID string `json:"aboutId"`
	// DecisionBasis is a prompt hint for player views only. The panel
	// shows the character's own words and the events behind them.
	DecisionBasis string `json:"-"`
	Closeness     int    `json:"closeness"`
	// Note is what an earned tag came from, in words (the roll), or the change an ended
	// goal left.
	Note string `json:"note"`
	// PassID is the pass that wrote it, "" for the user's own.
	PassID     string `json:"passId"`
	ReplacedBy string `json:"replacedBy"`
	Status     string `json:"status"`
	Pinned     bool   `json:"pinned"`
	// Causes are the event ids it was drawn from.
	Causes    []string `json:"causes"`
	CreatedAt int64    `json:"createdAt"`
}

// Live reports whether the row is in force: not replaced, and not an unanswered or declined offer.
func (r ArcRow) Live() bool { return r.ReplacedBy == "" && r.Status == ArcLive }

// Private reports whether a change is its owner's alone: how they see the player, or what a
// goal's ending did to them. Every other change has no AboutID.
func (r ArcRow) Private() bool { return r.Kind == ArcChange && r.AboutID != "" }

// Toward reports whether a change is how its owner sees that player.
func (r ArcRow) Toward(playerID string) bool { return r.Private() && r.AboutID == playerID }

// NewArcRow is an arc row to write.
type NewArcRow struct {
	CharacterID   string
	Kind          string
	Text          string
	AboutID       string
	DecisionBasis string
	Closeness     int
	Note          string
	Status        string // "" is live
	Pinned        bool
	Causes        []string
}

// ArcRoll is one roll a pass read.
type ArcRoll struct {
	CharacterID string `json:"characterId"`
	Action      string `json:"action"`
	Band        string `json:"band"`
}

// ArcPassWrite is everything one pass writes, in one transaction.
type ArcPassWrite struct {
	SceneID string
	Rolls   []ArcRoll
	Rows    []NewArcRow
	// Replaces are the ids of rows this pass supersedes.
	Replaces    []string
	Reflections []NewEvent
}

// SaveArcPass writes a pass. A scene already passed is replaced (its old pass deleted first).
func (s *Store) SaveArcPass(ctx context.Context, worldID string, w ArcPassWrite) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if err := deleteArcPasses(ctx, tx, worldID, `scene_id = ?`, w.SceneID); err != nil {
		return "", err
	}
	id, err := newID(prefixArcPass)
	if err != nil {
		return "", err
	}
	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `INSERT INTO arc_passes (id, world_id, scene_id, created_at) VALUES (?, ?, ?, ?)`,
		id, worldID, w.SceneID, now); err != nil {
		return "", fmt.Errorf("writing arc pass: %w", err)
	}
	for _, r := range w.Rolls {
		if _, err := tx.ExecContext(ctx, `INSERT INTO arc_rolls (pass_id, character_id, action, band) VALUES (?, ?, ?, ?)`,
			id, r.CharacterID, r.Action, r.Band); err != nil {
			return "", fmt.Errorf("writing arc roll: %w", err)
		}
	}
	for _, r := range w.Rows {
		if _, err := insertArcRow(ctx, tx, worldID, id, r, now); err != nil {
			return "", err
		}
	}
	for _, rid := range w.Replaces {
		if _, err := tx.ExecContext(ctx, `UPDATE character_arc SET replaced_by = ? WHERE id = ? AND world_id = ?`,
			id, rid, worldID); err != nil {
			return "", fmt.Errorf("replacing arc row: %w", err)
		}
	}
	for _, e := range w.Reflections {
		e.Origin = OriginReflection
		eid, err := insertEvent(ctx, tx, worldID, "", e, now)
		if err != nil {
			return "", err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE events SET arc_pass = ? WHERE id = ?`, id, eid); err != nil {
			return "", fmt.Errorf("linking reflection: %w", err)
		}
	}
	return id, tx.Commit()
}

func insertArcRow(ctx context.Context, tx *sql.Tx, worldID, passID string, r NewArcRow, now int64) (string, error) {
	id, err := newID(prefixArc)
	if err != nil {
		return "", err
	}
	if r.Status == "" {
		r.Status = ArcLive
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO character_arc (id, world_id, character_id, kind, text, about_id, closeness, note, pass_id, status, pinned, created_at, decision_basis)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, worldID, r.CharacterID, r.Kind, r.Text, nullable(r.AboutID), r.Closeness, r.Note, nullable(passID),
		r.Status, r.Pinned, now, r.DecisionBasis); err != nil {
		return "", fmt.Errorf("writing arc row: %w", err)
	}
	for _, e := range r.Causes {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO arc_causes (arc_id, event_id) SELECT ?, id FROM events WHERE id = ?`, id, e); err != nil {
			return "", fmt.Errorf("writing arc cause: %w", err)
		}
	}
	return id, nil
}

// execer is a *sql.DB or a *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// deleteArcPasses deletes the world's passes whose scene matches cond (a condition on
// arc_passes.scene_id) and the reflections they wrote; the rest goes by cascade.
func deleteArcPasses(ctx context.Context, ex execer, worldID, cond string, args ...any) error {
	all := append([]any{worldID}, args...)
	// If A was revised by B, then B by C, dropping B must leave A
	// superseded until C goes too. Match both people, since a single pass
	// can revise several views and retire unrelated changes at the cap.
	// A goal has one slot per person, so its chain needs no subject.
	if _, err := ex.ExecContext(ctx,
		`UPDATE character_arc AS prior SET replaced_by = middle.replaced_by
		 FROM character_arc AS middle
		 WHERE middle.pass_id IN (SELECT id FROM arc_passes WHERE world_id = ? AND `+cond+`)
		   AND middle.kind IN ('change', 'want') AND middle.replaced_by IS NOT NULL
		   AND prior.replaced_by = middle.pass_id AND prior.kind = middle.kind
		   AND prior.character_id = middle.character_id
		   AND (middle.kind = 'want' OR prior.about_id = middle.about_id)`, all...); err != nil {
		return fmt.Errorf("preserving later character views: %w", err)
	}
	if _, err := ex.ExecContext(ctx,
		`DELETE FROM events WHERE arc_pass IN (SELECT id FROM arc_passes WHERE world_id = ? AND `+cond+`)`, all...); err != nil {
		return fmt.Errorf("dropping stale reflections: %w", err)
	}
	if _, err := ex.ExecContext(ctx, `DELETE FROM arc_passes WHERE world_id = ? AND `+cond, all...); err != nil {
		return fmt.Errorf("dropping stale arc pass: %w", err)
	}
	return nil
}

// DeleteArcPass deletes a scene's pass; the background run reads the scene again.
func (s *Store) DeleteArcPass(ctx context.Context, worldID, sceneID string) error {
	return deleteArcPasses(ctx, s.db, worldID, `scene_id = ?`, sceneID)
}

// ArcPassScenes are the scenes a pass has read.
func (s *Store) ArcPassScenes(ctx context.Context, worldID string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT scene_id FROM arc_passes WHERE world_id = ?`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing arc passes: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// LiveWants reads just the active goal per owner, in the same order as
// ArcRows. A long-running world can have many unrelated changes and causes.
func (s *Store) LiveWants(ctx context.Context, worldID string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT character_id, text FROM character_arc
		WHERE world_id = ? AND kind = ? AND status = ? AND replaced_by IS NULL ORDER BY created_at, rowid`,
		worldID, ArcWant, ArcLive)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	wants := map[string]string{}
	for rows.Next() {
		var owner, text string
		if err := rows.Scan(&owner, &text); err != nil {
			return nil, err
		}
		wants[owner] = text
	}
	return wants, rows.Err()
}

// ArcRows lists a world's arc rows, oldest first, with their causes.
func (s *Store) ArcRows(ctx context.Context, worldID string) ([]ArcRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, character_id, kind, text, COALESCE(about_id, ''), closeness, note, COALESCE(pass_id, ''),
		        COALESCE(replaced_by, ''), status, pinned, created_at, decision_basis
		 FROM character_arc WHERE world_id = ? ORDER BY created_at, rowid`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing arc rows: %w", err)
	}
	defer rows.Close()
	out := []ArcRow{}
	index := map[string]int{}
	for rows.Next() {
		var r ArcRow
		if err := rows.Scan(&r.ID, &r.CharacterID, &r.Kind, &r.Text, &r.AboutID, &r.Closeness, &r.Note, &r.PassID,
			&r.ReplacedBy, &r.Status, &r.Pinned, &r.CreatedAt, &r.DecisionBasis); err != nil {
			return nil, err
		}
		r.Causes = []string{}
		index[r.ID] = len(out)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	cr, err := s.db.QueryContext(ctx,
		`SELECT c.arc_id, c.event_id FROM arc_causes c JOIN character_arc a ON a.id = c.arc_id
		 JOIN events e ON e.id = c.event_id WHERE a.world_id = ? ORDER BY e.to_idx, e.rowid`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing arc causes: %w", err)
	}
	defer cr.Close()
	for cr.Next() {
		var a, e string
		if err := cr.Scan(&a, &e); err != nil {
			return nil, err
		}
		if i, ok := index[a]; ok {
			out[i].Causes = append(out[i].Causes, e)
		}
	}
	return out, cr.Err()
}

// ArcRolls lists the rolls every live pass of a world read.
func (s *Store) ArcRolls(ctx context.Context, worldID string) ([]ArcRoll, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.character_id, r.action, r.band FROM arc_rolls r JOIN arc_passes p ON p.id = r.pass_id
		 WHERE p.world_id = ? ORDER BY p.created_at, r.rowid`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing arc rolls: %w", err)
	}
	defer rows.Close()
	var out []ArcRoll
	for rows.Next() {
		var r ArcRoll
		if err := rows.Scan(&r.CharacterID, &r.Action, &r.Band); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AddArcRow writes a row by hand: the user's own, which no pass replaces or deletes.
func (s *Store) AddArcRow(ctx context.Context, worldID string, r NewArcRow) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	id, err := insertArcRow(ctx, tx, worldID, "", r, time.Now().Unix())
	if err != nil {
		return "", err
	}
	return id, tx.Commit()
}

// EditArcRow makes the row the user's own. Pinning keeps the basis, but
// rewritten text must not be steered by a decision the user just changed.
func (s *Store) EditArcRow(ctx context.Context, id, text string, closeness int, pinned bool) error {
	return s.affectOne(ctx, "editing arc row",
		`UPDATE character_arc SET decision_basis = CASE WHEN text = ? THEN decision_basis ELSE '' END,
		 text = ?, closeness = ?, pinned = ?, pass_id = NULL WHERE id = ?`,
		text, text, closeness, pinned, id)
}

// ReopenWant undoes a goal's ending: the goal is the character's current one again, as the
// user's own row, in place of any unpinned one they have. The change the ending left goes too,
// unless the user has edited it.
func (s *Store) ReopenWant(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var world, owner, kind, text, note, pass string
	err = tx.QueryRowContext(ctx, `SELECT world_id, character_id, kind, text, note, COALESCE(pass_id, '')
		FROM character_arc WHERE id = ?`, id).Scan(&world, &owner, &kind, &text, &note, &pass)
	if isNoRows(err) || (err == nil && kind != ArcAchieved && kind != ArcLost) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("reading ended goal: %w", err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM character_arc WHERE id = ?`, []any{id}},
		{`DELETE FROM character_arc WHERE character_id = ? AND kind = ? AND pass_id = ? AND about_id = character_id AND text = ?`,
			[]any{owner, ArcChange, pass, note}},
		// The goal as it was: kept, a later re-read of the scene would bring back a second copy.
		{`DELETE FROM character_arc WHERE character_id = ? AND kind = ? AND replaced_by = ? AND text = ?`,
			[]any{owner, ArcWant, pass, text}},
		{`DELETE FROM character_arc WHERE character_id = ? AND kind = ? AND replaced_by IS NULL AND pinned = 0`,
			[]any{owner, ArcWant}},
	} {
		if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
			return fmt.Errorf("reopening goal: %w", err)
		}
	}
	if _, err := insertArcRow(ctx, tx, world, "", NewArcRow{CharacterID: owner, Kind: ArcWant, Text: text}, time.Now().Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

// SetArcStatus answers an offer. Accepting may supersede rows (replace), in the name of the
// offer's own pass.
func (s *Store) SetArcStatus(ctx context.Context, id, status string, replace []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var pass sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT pass_id FROM character_arc WHERE id = ?`, id).Scan(&pass); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE character_arc SET status = ? WHERE id = ?`, status, id); err != nil {
		return fmt.Errorf("answering offer: %w", err)
	}
	for _, r := range replace {
		if r == id {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE character_arc SET replaced_by = ? WHERE id = ?`, nullable(pass.String), r); err != nil {
			return fmt.Errorf("replacing arc row: %w", err)
		}
	}
	return tx.Commit()
}

// DeleteArcRow deletes one row.
func (s *Store) DeleteArcRow(ctx context.Context, id string) error {
	return s.affectOne(ctx, "deleting arc row", `DELETE FROM character_arc WHERE id = ?`, id)
}

// ArcRowOwner is the world and character an arc row belongs to.
func (s *Store) ArcRowOwner(ctx context.Context, id string) (worldID, characterID string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT world_id, character_id FROM character_arc WHERE id = ?`, id).
		Scan(&worldID, &characterID)
	if isNoRows(err) {
		return "", "", ErrNotFound
	}
	return worldID, characterID, err
}

// ResetArc deletes a character's growth: their arc rows (every kind, theirs or a pass's) and
// their reflections. With keepPinned, pinned rows stay. Pass rows stay, so nothing is read
// again.
func (s *Store) ResetArc(ctx context.Context, characterID string, keepPinned bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := `DELETE FROM character_arc WHERE character_id = ?`
	if keepPinned {
		q += ` AND pinned = 0`
	}
	if _, err := tx.ExecContext(ctx, q, characterID); err != nil {
		return fmt.Errorf("resetting arc: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM events WHERE origin = ? AND id IN (SELECT event_id FROM event_witnesses WHERE character_id = ?)`,
		OriginReflection, characterID); err != nil {
		return fmt.Errorf("resetting reflections: %w", err)
	}
	return tx.Commit()
}

// DisownReflection makes a reflection the user's own (edited by hand): no pass deletes it.
func (s *Store) DisownReflection(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE events SET arc_pass = NULL WHERE id = ?`, id)
	return err
}

// WitnessedBy reports which of eventIDs any of characterIDs witnessed.
func (s *Store) WitnessedBy(ctx context.Context, characterIDs, eventIDs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(characterIDs) == 0 || len(eventIDs) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(characterIDs)+len(eventIDs))
	for _, c := range characterIDs {
		args = append(args, c)
	}
	for _, e := range eventIDs {
		args = append(args, e)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT event_id FROM event_witnesses WHERE character_id IN (`+marks(len(characterIDs))+`)
		 AND event_id IN (`+marks(len(eventIDs))+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("checking witnesses: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out[e] = true
	}
	return out, rows.Err()
}

func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }
