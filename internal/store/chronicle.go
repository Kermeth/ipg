package store

import (
	"context"
	"fmt"
	"strings"
	"unicode"
)

// Summary levels, coarsest last.
const (
	LevelScene   = "scene"
	LevelSession = "session"
	LevelArc     = "arc"
)

// Fact is something that happened, recorded with who witnessed it.
//
// Witnesses are the whole trick behind NPC knowledge: retrieval for an entity returns only
// facts they saw or were told, so secrets and dramatic irony fall out of the data model
// rather than relying on the model to pretend it does not know something.
type Fact struct {
	ID          string   `json:"id"`
	CampaignID  string   `json:"campaignId"`
	Text        string   `json:"text"`
	SceneID     string   `json:"sceneId"`
	CreatedTurn int      `json:"createdTurn"`
	Salience    int      `json:"salience"`
	Witnesses   []string `json:"witnesses"`
}

// Episode is a specific event as one entity remembers it.
type Episode struct {
	ID          string `json:"id"`
	CampaignID  string `json:"campaignId"`
	EntityID    string `json:"entityId"`
	Text        string `json:"text"`
	Salience    int    `json:"salience"`
	CreatedTurn int    `json:"createdTurn"`
}

// Summary is a rolled-up account of a stretch of play.
type Summary struct {
	ID         string `json:"id"`
	CampaignID string `json:"campaignId"`
	Level      string `json:"level"`
	CoversFrom int    `json:"coversFrom"`
	CoversTo   int    `json:"coversTo"`
	Text       string `json:"text"`
}

// AddFact records a fact and who witnessed it, keeping the search index in step.
func (s *Store) AddFact(ctx context.Context, f Fact) (Fact, error) {
	f.Text = strings.TrimSpace(f.Text)
	if f.Text == "" {
		return Fact{}, fmt.Errorf("fact text is empty")
	}
	f.Salience = clampSalience(f.Salience)

	id, err := newID(prefixFact)
	if err != nil {
		return Fact{}, err
	}
	f.ID = id

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Fact{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO facts (id, campaign_id, text, scene_id, created_turn, salience)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		f.ID, f.CampaignID, f.Text, nullable(f.SceneID), f.CreatedTurn, f.Salience)
	if err != nil {
		return Fact{}, fmt.Errorf("inserting fact: %w", err)
	}
	// facts_fts is an external-content table, so the index is populated explicitly rather
	// than by trigger. rowid must match the row it mirrors.
	rowid, err := res.LastInsertId()
	if err != nil {
		return Fact{}, fmt.Errorf("fact rowid: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO facts_fts (rowid, text) VALUES (?, ?)`, rowid, f.Text); err != nil {
		return Fact{}, fmt.Errorf("indexing fact: %w", err)
	}

	for _, w := range dedupe(f.Witnesses) {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO fact_witnesses (fact_id, entity_id) VALUES (?, ?)`,
			f.ID, w); err != nil {
			return Fact{}, fmt.Errorf("recording witness: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Fact{}, fmt.Errorf("commit: %w", err)
	}
	return f, nil
}

// AddWitness records that an entity now knows a fact.
//
// This is what makes "who told whom" playable: telling an NPC something is an insert here,
// and rumour spreading is nothing more than witness propagation.
func (s *Store) AddWitness(ctx context.Context, factID, entityID string) error {
	if factID == "" || entityID == "" {
		return fmt.Errorf("witness needs both a fact and an entity")
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO fact_witnesses (fact_id, entity_id) VALUES (?, ?)`,
		factID, entityID); err != nil {
		return fmt.Errorf("adding witness: %w", err)
	}
	return nil
}

// FactsKnownBy returns facts the entity witnessed, most salient and recent first.
//
// query filters by keyword when non-empty; an empty query returns their most significant
// memories regardless of topic.
func (s *Store) FactsKnownBy(ctx context.Context, campaignID, entityID, query string, limit int) ([]Fact, error) {
	if limit <= 0 {
		limit = 5
	}

	sql := `SELECT f.id, f.campaign_id, f.text, COALESCE(f.scene_id, ''), f.created_turn, f.salience
	        FROM facts f
	        JOIN fact_witnesses w ON w.fact_id = f.id
	        WHERE f.campaign_id = ? AND w.entity_id = ?`
	args := []any{campaignID, entityID}

	if match := ftsQuery(query); match != "" {
		sql += ` AND f.rowid IN (SELECT rowid FROM facts_fts WHERE facts_fts MATCH ?)`
		args = append(args, match)
	}
	sql += ` ORDER BY f.salience DESC, f.created_turn DESC LIMIT ?`
	args = append(args, limit)

	return s.queryFacts(ctx, sql, args...)
}

// AllFacts returns every fact in the campaign, for the plot checker and for debugging.
func (s *Store) AllFacts(ctx context.Context, campaignID string, limit int) ([]Fact, error) {
	if limit <= 0 {
		limit = 100
	}
	return s.queryFacts(ctx,
		`SELECT id, campaign_id, text, COALESCE(scene_id, ''), created_turn, salience
		 FROM facts WHERE campaign_id = ?
		 ORDER BY created_turn DESC LIMIT ?`, campaignID, limit)
}

func (s *Store) queryFacts(ctx context.Context, sql string, args ...any) ([]Fact, error) {
	rows, err := s.db.QueryContext(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("querying facts: %w", err)
	}
	defer rows.Close()

	out := []Fact{}
	for rows.Next() {
		var f Fact
		if err := rows.Scan(&f.ID, &f.CampaignID, &f.Text, &f.SceneID, &f.CreatedTurn, &f.Salience); err != nil {
			return nil, fmt.Errorf("scanning fact: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// AddEpisode records an event as one entity remembers it.
func (s *Store) AddEpisode(ctx context.Context, e Episode) (Episode, error) {
	e.Text = strings.TrimSpace(e.Text)
	if e.Text == "" {
		return Episode{}, fmt.Errorf("episode text is empty")
	}
	if e.EntityID == "" {
		return Episode{}, fmt.Errorf("episode has no entity")
	}
	e.Salience = clampSalience(e.Salience)

	id, err := newID(prefixEpisode)
	if err != nil {
		return Episode{}, err
	}
	e.ID = id

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Episode{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO episodes (id, campaign_id, entity_id, text, salience, created_turn)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		e.ID, e.CampaignID, e.EntityID, e.Text, e.Salience, e.CreatedTurn)
	if err != nil {
		return Episode{}, fmt.Errorf("inserting episode: %w", err)
	}
	rowid, err := res.LastInsertId()
	if err != nil {
		return Episode{}, fmt.Errorf("episode rowid: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO episodes_fts (rowid, text) VALUES (?, ?)`, rowid, e.Text); err != nil {
		return Episode{}, fmt.Errorf("indexing episode: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Episode{}, fmt.Errorf("commit: %w", err)
	}
	return e, nil
}

// EpisodesFor returns an entity's memories, most salient and recent first.
func (s *Store) EpisodesFor(ctx context.Context, campaignID, entityID string, limit int) ([]Episode, error) {
	if limit <= 0 {
		limit = 5
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, campaign_id, entity_id, text, salience, created_turn
		 FROM episodes WHERE campaign_id = ? AND entity_id = ?
		 ORDER BY salience DESC, created_turn DESC LIMIT ?`,
		campaignID, entityID, limit)
	if err != nil {
		return nil, fmt.Errorf("querying episodes: %w", err)
	}
	defer rows.Close()

	out := []Episode{}
	for rows.Next() {
		var e Episode
		if err := rows.Scan(&e.ID, &e.CampaignID, &e.EntityID, &e.Text, &e.Salience, &e.CreatedTurn); err != nil {
			return nil, fmt.Errorf("scanning episode: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AddSummary stores a rolled-up account of a stretch of play.
func (s *Store) AddSummary(ctx context.Context, sum Summary) (Summary, error) {
	sum.Text = strings.TrimSpace(sum.Text)
	if sum.Text == "" {
		return Summary{}, fmt.Errorf("summary text is empty")
	}
	switch sum.Level {
	case LevelScene, LevelSession, LevelArc:
	default:
		return Summary{}, fmt.Errorf("unknown summary level %q", sum.Level)
	}

	id, err := newID("sum")
	if err != nil {
		return Summary{}, err
	}
	sum.ID = id
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO summaries (id, campaign_id, level, covers_from, covers_to, text)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		sum.ID, sum.CampaignID, sum.Level, sum.CoversFrom, sum.CoversTo, sum.Text); err != nil {
		return Summary{}, fmt.Errorf("inserting summary: %w", err)
	}
	return sum, nil
}

// SummariesAfter returns a campaign's summaries at one level covering turns after `turn`,
// oldest first.
//
// This is what makes a rollup idempotent without a "folded" column: a session summary records
// the turn range it covers, so the scene summaries still waiting to be folded are exactly the
// ones starting past the newest session summary's CoversTo. Pass -1 for everything, since turn
// zero is a real turn.
//
// It is also what stops the same events reaching a prompt twice, once folded and once raw —
// the layered read hands over the arcs, then the sessions after the last arc, then the scenes
// after the last session.
func (s *Store) SummariesAfter(ctx context.Context, campaignID, level string, turn, limit int) ([]Summary, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, campaign_id, level, covers_from, covers_to, text
		 FROM summaries WHERE campaign_id = ? AND level = ? AND covers_from > ?
		 ORDER BY covers_from DESC LIMIT ?`, campaignID, level, turn, limit)
	if err != nil {
		return nil, fmt.Errorf("querying summaries after %d: %w", turn, err)
	}
	defer rows.Close()

	out := []Summary{}
	for rows.Next() {
		var sum Summary
		if err := rows.Scan(&sum.ID, &sum.CampaignID, &sum.Level, &sum.CoversFrom, &sum.CoversTo, &sum.Text); err != nil {
			return nil, fmt.Errorf("scanning summary: %w", err)
		}
		out = append(out, sum)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Queried newest-first so LIMIT keeps the RECENT ones; reversed for chronological reading.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// Summaries returns a campaign's summaries at one level, oldest first.
func (s *Store) Summaries(ctx context.Context, campaignID, level string, limit int) ([]Summary, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, campaign_id, level, covers_from, covers_to, text
		 FROM summaries WHERE campaign_id = ? AND level = ?
		 ORDER BY covers_from DESC LIMIT ?`, campaignID, level, limit)
	if err != nil {
		return nil, fmt.Errorf("querying summaries: %w", err)
	}
	defer rows.Close()

	out := []Summary{}
	for rows.Next() {
		var sum Summary
		if err := rows.Scan(&sum.ID, &sum.CampaignID, &sum.Level, &sum.CoversFrom, &sum.CoversTo, &sum.Text); err != nil {
			return nil, fmt.Errorf("scanning summary: %w", err)
		}
		out = append(out, sum)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Queried newest-first to use the ordering; reverse for chronological reading.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// LogChronicle records what the chronicler proposed and what actually landed.
//
// The chronicler rewrites world state unattended, so without an audit trail a bad extraction
// pass is undiagnosable after the fact — you would see a corrupted campaign with no way to
// tell which pass did it.
func (s *Store) LogChronicle(ctx context.Context, campaignID string, turn int, payload, applied string) error {
	id, err := newID("chr-log")
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO chronicle_log (id, campaign_id, at_turn, payload, applied)
		 VALUES (?, ?, ?, ?, ?)`, id, campaignID, turn, payload, applied); err != nil {
		return fmt.Errorf("logging chronicle pass: %w", err)
	}
	return nil
}

// stopwords are words too common to carry meaning, in both supported narrative languages.
//
// Without these, retrieval is actively harmful rather than merely imprecise: a query for
// "what about the caravan?" matched an unrelated memory purely on the word "the", which
// would then occupy budget in an NPC's digest and invite them to bring it up.
var stopwords = map[string]bool{
	// English
	"the": true, "and": true, "for": true, "was": true, "were": true, "what": true,
	"about": true, "with": true, "that": true, "this": true, "you": true, "your": true,
	"they": true, "them": true, "their": true, "have": true, "has": true, "had": true,
	"are": true, "but": true, "not": true, "from": true, "who": true, "why": true,
	"how": true, "when": true, "where": true, "would": true, "could": true, "should": true,
	"tell": true, "say": true, "said": true, "ask": true, "asked": true, "know": true,
	// Spanish
	"que": true, "los": true, "las": true, "del": true, "por": true, "con": true,
	"para": true, "una": true, "unos": true, "unas": true, "sobre": true, "como": true,
	"esto": true, "esta": true, "este": true, "eso": true, "esa": true, "ese": true,
	"sus": true, "muy": true, "pero": true, "cuando": true, "donde": true, "quien": true,
	"dime": true, "sabes": true, "hay": true, "son": true, "era": true, "fue": true,
}

// ftsQuery turns free text into a safe FTS5 MATCH expression.
//
// FTS5 treats punctuation and bare operators as syntax, so an unescaped player sentence can
// fail the whole query outright. Each meaningful word is quoted and ORed, which is right for
// recall: any overlapping term should surface a memory.
func ftsQuery(text string) string {
	var terms []string
	for _, word := range strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		lower := strings.ToLower(word)
		if len([]rune(lower)) < 3 || stopwords[lower] {
			continue
		}
		terms = append(terms, `"`+word+`"`)
		if len(terms) == 8 {
			break // a long sentence would otherwise match everything
		}
	}
	return strings.Join(terms, " OR ")
}

func clampSalience(v int) int {
	if v < 1 {
		return 1
	}
	if v > 5 {
		return 5
	}
	return v
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// Contradiction is a continuity problem the plot checker raised.
//
// Always a suggestion, never an action: a checker that cites canon will sometimes flag a
// legitimate development, and silently rewriting or blocking established play is far worse
// than showing the player a note they can dismiss.
type Contradiction struct {
	ID         string `json:"id"`
	CampaignID string `json:"campaignId"`
	RuleID     string `json:"ruleId"`
	Detail     string `json:"detail"`
	AtTurn     int    `json:"atTurn"`
	Dismissed  bool   `json:"dismissed"`
}

// AddContradiction records a flagged continuity problem.
func (s *Store) AddContradiction(ctx context.Context, c Contradiction) (Contradiction, error) {
	c.Detail = strings.TrimSpace(c.Detail)
	if c.Detail == "" {
		return Contradiction{}, fmt.Errorf("contradiction detail is empty")
	}
	id, err := newID("con")
	if err != nil {
		return Contradiction{}, err
	}
	c.ID = id
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO contradictions (id, campaign_id, rule_id, detail, at_turn, dismissed)
		 VALUES (?, ?, ?, ?, ?, 0)`,
		c.ID, c.CampaignID, c.RuleID, c.Detail, c.AtTurn); err != nil {
		return Contradiction{}, fmt.Errorf("inserting contradiction: %w", err)
	}
	return c, nil
}

// OpenContradictions returns the problems still awaiting review, newest first.
func (s *Store) OpenContradictions(ctx context.Context, campaignID string) ([]Contradiction, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, campaign_id, rule_id, detail, at_turn, dismissed
		 FROM contradictions WHERE campaign_id = ? AND dismissed = 0
		 ORDER BY at_turn DESC, id`, campaignID)
	if err != nil {
		return nil, fmt.Errorf("listing contradictions: %w", err)
	}
	defer rows.Close()

	out := []Contradiction{}
	for rows.Next() {
		var c Contradiction
		var dismissed int
		if err := rows.Scan(&c.ID, &c.CampaignID, &c.RuleID, &c.Detail, &c.AtTurn, &dismissed); err != nil {
			return nil, fmt.Errorf("scanning contradiction: %w", err)
		}
		c.Dismissed = dismissed != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// DismissContradiction marks a flagged problem as reviewed.
func (s *Store) DismissContradiction(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE contradictions SET dismissed = 1 WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("dismissing contradiction: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
