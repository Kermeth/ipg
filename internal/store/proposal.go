package store

import (
	"context"
	"fmt"
	"strings"
)

// What a proposal can be about. Closed, and pinned by a CHECK in migration 011: an unknown
// kind is a proposal nothing will ever be able to accept, which is worse than a rejected write.
const (
	ProposalPlace     = "place"
	ProposalItem      = "item"
	ProposalObjective = "objective"
	// A threat the chronicler noticed the story circling. Added by migration 026, which had to
	// REBUILD this table because SQLite cannot alter a CHECK — the cost 006_walk_ons.sql chose
	// a boolean column to avoid, paid here because a threat genuinely is a fourth kind of
	// proposal rather than a flag on an existing one.
	ProposalThreat = "threat"
	// ProposalQuest is an objective that does not exist yet.
	//
	// Distinct from ProposalObjective, which only ever CLOSES one the player already has. Until
	// this kind existed a story that turned up something worth doing had no route into
	// `objectives` at all — the player had to notice and type it — and the chronicler, which
	// reads the whole scene, is the one pass positioned to see it.
	ProposalQuest = "quest"
	// ProposalStage is the campaign's spine moving on.
	//
	// A proposal and never an application, which is ObjectiveService.Close's rule one level up:
	// a nudge lands, a close is reviewed. Advancing the arc is the largest claim anything here
	// can make about a campaign.
	ProposalStage = "stage"
	// Migration 011's CHECK also permits "fight", from when a fight was a board the engine
	// laid out and resolved. Nothing proposes one now and nothing can accept one, so it is
	// absent here — the CHECK is a superset of what Go will write, which is the safe
	// direction, and a migration cannot be edited after the fact anyway.
)

// Where a proposal came from. Free text rather than a CHECK — new agents will propose things,
// and the value is for the audit trail and the review panel's "who said this", not for logic.
const (
	SourceChronicler = "chronicler"
	// SourcePlayer is the manual path: the review panel doubles as the way to add a place or
	// an item by hand, which is what makes the whole system usable with no model reachable.
	SourcePlayer = "player"
)

// A proposal's life. Nothing is deleted: a model that proposes the same tavern at every scene
// end should be visibly doing that, and a row that vanishes on dismissal hides it.
const (
	ProposalPending   = "pending"
	ProposalAccepted  = "accepted"
	ProposalDismissed = "dismissed"
)

// Proposal is something an agent noticed that only a player may make real.
//
// Payload is JSON and its shape belongs to Kind — a place carries a name and a description, an
// objective a title and a next step. It is written once and never rewritten. The review that
// accepts a proposal is EDITABLE, and what the player corrected lands in the real table while
// this row keeps what was actually said; overwriting it with the corrected version would erase
// the only half that makes a bad pass diagnosable. Same argument as chronicle_log.
type Proposal struct {
	ID         string `json:"id"`
	CampaignID string `json:"campaignId"`
	Kind       string `json:"kind"`
	Payload    string `json:"payload"`
	Source     string `json:"source"`
	AtTurn     int    `json:"atTurn"`
	Status     string `json:"status"`
	// Reason is why the model said it, in its own words. Shown in the review, never acted on:
	// it is the thing that lets a player tell "the story needs this" from "the model drifted".
	Reason string `json:"reason"`
}

// NewProposal is one on its way in.
type NewProposal struct {
	Kind    string
	Payload string
	Source  string
	AtTurn  int
	Reason  string
}

// ValidProposalKinds lists the kinds, in the order a review should group them.
func ValidProposalKinds() []string {
	return []string{
		ProposalPlace, ProposalItem, ProposalQuest, ProposalObjective,
		ProposalThreat, ProposalStage,
	}
}

func validProposalKind(kind string) bool {
	for _, k := range ValidProposalKinds() {
		if k == kind {
			return true
		}
	}
	return false
}

// AddProposal records something for the player to rule on.
//
// Validated here rather than trusted, because every caller is downstream of a model: the CHECK
// in the migration would catch a bad kind, but as an opaque constraint failure at the end of a
// scene-end pass rather than as something the caller can log against the agent that said it.
func (s *Store) AddProposal(ctx context.Context, campaignID string, p NewProposal) (Proposal, error) {
	if !validProposalKind(p.Kind) {
		return Proposal{}, fmt.Errorf("unknown proposal kind %q", p.Kind)
	}
	payload := strings.TrimSpace(p.Payload)
	if payload == "" {
		return Proposal{}, fmt.Errorf("proposal payload is empty")
	}
	source := strings.TrimSpace(p.Source)
	if source == "" {
		return Proposal{}, fmt.Errorf("proposal has no source")
	}

	id, err := newID(prefixProposal)
	if err != nil {
		return Proposal{}, err
	}
	reason := strings.TrimSpace(p.Reason)
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO proposals (id, campaign_id, kind, payload, source, at_turn, status, reason)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, campaignID, p.Kind, payload, source, p.AtTurn, ProposalPending, reason); err != nil {
		return Proposal{}, fmt.Errorf("recording proposal: %w", err)
	}
	return Proposal{
		ID: id, CampaignID: campaignID, Kind: p.Kind, Payload: payload,
		Source: source, AtTurn: p.AtTurn, Status: ProposalPending, Reason: reason,
	}, nil
}

// PendingProposals lists what is waiting for the player, newest first.
func (s *Store) PendingProposals(ctx context.Context, campaignID string) ([]Proposal, error) {
	return s.queryProposals(ctx,
		`SELECT id, campaign_id, kind, payload, source, at_turn, status, reason
		 FROM proposals WHERE campaign_id = ? AND status = ?
		 ORDER BY at_turn DESC, id DESC`, campaignID, ProposalPending)
}

// ProposalsByKind lists one kind's pending proposals, for a screen that owns that kind.
func (s *Store) ProposalsByKind(ctx context.Context, campaignID, kind string) ([]Proposal, error) {
	if !validProposalKind(kind) {
		return nil, fmt.Errorf("unknown proposal kind %q", kind)
	}
	return s.queryProposals(ctx,
		`SELECT id, campaign_id, kind, payload, source, at_turn, status, reason
		 FROM proposals WHERE campaign_id = ? AND status = ? AND kind = ?
		 ORDER BY at_turn DESC, id DESC`, campaignID, ProposalPending, kind)
}

// Proposal reads one back, whatever its status.
func (s *Store) Proposal(ctx context.Context, campaignID, id string) (Proposal, error) {
	found, err := s.queryProposals(ctx,
		`SELECT id, campaign_id, kind, payload, source, at_turn, status, reason
		 FROM proposals WHERE campaign_id = ? AND id = ?`, campaignID, id)
	if err != nil {
		return Proposal{}, err
	}
	if len(found) == 0 {
		return Proposal{}, ErrNotFound
	}
	return found[0], nil
}

// ResolveProposal marks one accepted or dismissed.
//
// Only a pending proposal moves. Accepting the same proposal twice would create the place or
// the item twice — the caller writes the real row and then calls this, so a second call
// landing means a second row already exists — and this is the cheapest place to make that
// impossible. The caller can tell, because a no-op returns ErrNotFound rather than nil.
func (s *Store) ResolveProposal(ctx context.Context, campaignID, id, status string) error {
	if status != ProposalAccepted && status != ProposalDismissed {
		return fmt.Errorf("cannot set a proposal to %q", status)
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE proposals SET status = ?
		  WHERE id = ? AND campaign_id = ? AND status = ?`,
		status, id, campaignID, ProposalPending)
	if err != nil {
		return fmt.Errorf("resolving proposal: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) queryProposals(ctx context.Context, query string, args ...any) ([]Proposal, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing proposals: %w", err)
	}
	defer rows.Close()

	out := []Proposal{}
	for rows.Next() {
		var p Proposal
		if err := rows.Scan(&p.ID, &p.CampaignID, &p.Kind, &p.Payload,
			&p.Source, &p.AtTurn, &p.Status, &p.Reason); err != nil {
			return nil, fmt.Errorf("scanning proposal: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
