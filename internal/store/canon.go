package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/rules"
)

// World rule kinds.
const (
	KindPremise    = "premise"
	KindLaw        = "law"
	KindTone       = "tone"
	KindConstraint = "constraint"
)

// ValidRuleKinds lists the kinds a world rule may take.
func ValidRuleKinds() []string {
	return []string{KindPremise, KindLaw, KindTone, KindConstraint}
}

// WorldRule is one entry of authored canon.
//
// Canon is the opposite of the chronicle: written by the player, never decaying, never
// summarised away. Weight drives which entries survive the prompt budget.
type WorldRule struct {
	ID         string       `json:"id"`
	CampaignID string       `json:"campaignId"`
	Kind       string       `json:"kind"`
	Text       string       `json:"text"`
	Weight     int          `json:"weight"`
	Active     bool         `json:"active"`
	Rider      *rules.Rider `json:"rider,omitempty"` // nil means pure flavour
}

// CreateWorldRule stores a new rule.
func (s *Store) CreateWorldRule(ctx context.Context, r WorldRule) (WorldRule, error) {
	if err := validateRule(&r); err != nil {
		return WorldRule{}, err
	}
	id, err := newID(prefixRule)
	if err != nil {
		return WorldRule{}, err
	}
	r.ID = id

	riderJSON, err := marshalRider(r.Rider)
	if err != nil {
		return WorldRule{}, err
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO world_rules (id, campaign_id, kind, text, weight, active, rider_json)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.CampaignID, r.Kind, r.Text, r.Weight, boolToInt(r.Active), riderJSON,
	); err != nil {
		return WorldRule{}, fmt.Errorf("inserting world rule: %w", err)
	}
	return r, nil
}

// WorldRules lists a campaign's rules, heaviest first — the order they enter a prompt.
func (s *Store) WorldRules(ctx context.Context, campaignID string) ([]WorldRule, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, campaign_id, kind, text, weight, active, rider_json
		 FROM world_rules WHERE campaign_id = ?
		 ORDER BY weight DESC, id`, campaignID)
	if err != nil {
		return nil, fmt.Errorf("listing world rules: %w", err)
	}
	defer rows.Close()

	out := []WorldRule{}
	for rows.Next() {
		var r WorldRule
		var active int
		var riderJSON sql.NullString
		if err := rows.Scan(&r.ID, &r.CampaignID, &r.Kind, &r.Text, &r.Weight, &active, &riderJSON); err != nil {
			return nil, fmt.Errorf("scanning world rule: %w", err)
		}
		r.Active = active != 0
		if r.Rider, err = unmarshalRider(riderJSON); err != nil {
			return nil, fmt.Errorf("rule %s: %w", r.ID, err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpdateWorldRule saves an existing rule.
func (s *Store) UpdateWorldRule(ctx context.Context, r WorldRule) error {
	if err := validateRule(&r); err != nil {
		return err
	}
	riderJSON, err := marshalRider(r.Rider)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE world_rules SET kind = ?, text = ?, weight = ?, active = ?, rider_json = ?
		 WHERE id = ?`,
		r.Kind, r.Text, r.Weight, boolToInt(r.Active), riderJSON, r.ID)
	if err != nil {
		return fmt.Errorf("updating world rule: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteWorldRule removes a rule outright. Switching `active` off is usually better, since
// it keeps the rule available when the world changes back.
func (s *Store) DeleteWorldRule(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM world_rules WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting world rule: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ActiveRiders returns the active rules in the shape the engine consumes. Rules without a
// rider are omitted: they are prompt flavour and cannot affect a roll.
func (s *Store) ActiveRiders(ctx context.Context, campaignID string) ([]rules.WorldRule, error) {
	all, err := s.WorldRules(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	out := []rules.WorldRule{}
	for _, r := range all {
		if !r.Active || r.Rider == nil {
			continue
		}
		out = append(out, rules.WorldRule{ID: r.ID, Active: true, Rider: r.Rider})
	}
	return out, nil
}

func validateRule(r *WorldRule) error {
	r.Text = strings.TrimSpace(r.Text)
	if r.Text == "" {
		return fmt.Errorf("rule text is empty")
	}
	if r.CampaignID == "" && r.ID == "" {
		return fmt.Errorf("rule has no campaign")
	}
	if !validKind(r.Kind) {
		return fmt.Errorf("unknown rule kind %q", r.Kind)
	}
	// Weight orders prompt injection; anything outside 1..5 makes the ordering meaningless.
	if r.Weight < 1 || r.Weight > 5 {
		return fmt.Errorf("weight %d outside 1..5", r.Weight)
	}
	if r.Rider != nil {
		if err := validateRider(r.Rider); err != nil {
			return err
		}
	}
	return nil
}

// validateRider rejects a rider that cannot do anything or would misbehave.
//
// A rider whose predicate matches nothing is inert, and one with no effects is pointless;
// both are almost certainly authoring mistakes, so they are refused at the door rather than
// silently doing nothing for the rest of the campaign.
func validateRider(r *rules.Rider) error {
	if !r.When.Always && len(r.When.AnyTag) == 0 && len(r.When.ActionKind) == 0 {
		return fmt.Errorf("rider has no conditions, so it would never fire")
	}
	if len(r.Apply) == 0 && len(r.OnMiss) == 0 && len(r.OnPartial) == 0 && len(r.OnFull) == 0 {
		return fmt.Errorf("rider has no effects")
	}
	for i := range r.Apply {
		r.Apply[i].Slug = rules.NormalizeSlug(r.Apply[i].Slug)
		if r.Apply[i].Slug == "" {
			return fmt.Errorf("rider modifier has no tag name")
		}
		if r.Apply[i].Polarity != 1 && r.Apply[i].Polarity != -1 {
			return fmt.Errorf("rider modifier polarity must be +1 or -1")
		}
		if r.Apply[i].Label == "" {
			r.Apply[i].Label = r.Apply[i].Slug
		}
		// Apply entries are roll modifiers, never stored tags, but Scope is part of the
		// shared Tag type; give it a valid value so nothing downstream trips on it.
		if !r.Apply[i].Scope.Valid() {
			r.Apply[i].Scope = rules.ScopeExchange
		}
	}
	for _, ops := range [][]rules.TagOp{r.OnMiss, r.OnPartial, r.OnFull} {
		for _, op := range ops {
			if !op.Valid() {
				return fmt.Errorf("rider consequence %+v is not valid", op)
			}
		}
	}
	for _, slug := range r.When.AnyTag {
		if rules.NormalizeSlug(slug) == "" {
			return fmt.Errorf("rider condition has an empty tag name")
		}
	}
	return nil
}

func validKind(kind string) bool {
	for _, k := range ValidRuleKinds() {
		if k == kind {
			return true
		}
	}
	return false
}

func marshalRider(r *rules.Rider) (any, error) {
	if r == nil {
		return nil, nil
	}
	b, err := json.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("encoding rider: %w", err)
	}
	return string(b), nil
}

func unmarshalRider(v sql.NullString) (*rules.Rider, error) {
	if !v.Valid || strings.TrimSpace(v.String) == "" {
		return nil, nil
	}
	var r rules.Rider
	if err := json.Unmarshal([]byte(v.String), &r); err != nil {
		return nil, fmt.Errorf("decoding rider: %w", err)
	}
	return &r, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// MaxWorldNotes caps the freeform notes a world was written from, in runes.
//
// Larger than MaxNotes because a world is bigger than a person and this is the whole input to
// the loremaster: several paragraphs of laws, tone and organisations rather than one
// character's sketch. Bounded for the reason every other authored field is — text the model
// will never see is worse than no text, because the author believes it is working.
const MaxWorldNotes = 8000

// WorldNotes returns the freeform description a campaign's canon was composed from.
//
// Read and written on its own, never as part of Campaign. That row is loaded on every turn
// for the language and the turn counter; this is loaded on one screen. See 018.
func (s *Store) WorldNotes(ctx context.Context, campaignID string) (string, error) {
	var notes string
	err := s.db.QueryRowContext(ctx,
		`SELECT world_notes FROM campaigns WHERE id = ?`, campaignID).Scan(&notes)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("loading world notes: %w", err)
	}
	return notes, nil
}

// SetWorldNotes saves them, trimmed to MaxWorldNotes.
func (s *Store) SetWorldNotes(ctx context.Context, campaignID, notes string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE campaigns SET world_notes = ? WHERE id = ?`,
		TrimWorldNotes(notes), campaignID)
	if err != nil {
		return fmt.Errorf("saving world notes: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TrimWorldNotes trims whitespace and cuts to MaxWorldNotes runes.
func TrimWorldNotes(s string) string { return trimRunes(s, MaxWorldNotes) }
