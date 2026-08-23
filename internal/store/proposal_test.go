package store

import (
	"context"
	"errors"
	"testing"
)

func aProposal(kind string) NewProposal {
	return NewProposal{
		Kind: kind, Payload: `{"name":"The Drowned Crow"}`,
		Source: SourceChronicler, AtTurn: 12, Reason: "the scene happened there",
	}
}

// The spine's whole promise: an agent writes a proposal, and only a player turns one into a
// row. Nothing here creates anything — it records that something was suggested.
func TestAProposalWaitsUntilSomebodyRulesOnIt(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	p, err := s.AddProposal(ctx, c.ID, aProposal(ProposalPlace))
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != ProposalPending {
		t.Errorf("a new proposal is %q, want %q", p.Status, ProposalPending)
	}

	pending, err := s.PendingProposals(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].ID != p.ID {
		t.Fatalf("pending = %+v", pending)
	}
	// Everything the review panel needs to show it, including why the model said it — which
	// is what lets a player tell "the story needs this" from "the model drifted".
	if pending[0].Reason != "the scene happened there" || pending[0].Source != SourceChronicler ||
		pending[0].AtTurn != 12 || pending[0].Payload != `{"name":"The Drowned Crow"}` {
		t.Errorf("proposal came back as %+v", pending[0])
	}

	if err := s.ResolveProposal(ctx, c.ID, p.ID, ProposalAccepted); err != nil {
		t.Fatal(err)
	}
	pending, err = s.PendingProposals(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Errorf("an accepted proposal is still pending: %+v", pending)
	}
}

// Accepting twice would create the place twice — the caller writes the real row and then
// resolves, so a second resolve landing means a second row already exists. Cheapest place to
// make that impossible, and the caller can tell because a no-op is ErrNotFound, not nil.
func TestAProposalCanOnlyBeResolvedOnce(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	p, err := s.AddProposal(ctx, c.ID, aProposal(ProposalItem))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ResolveProposal(ctx, c.ID, p.ID, ProposalAccepted); err != nil {
		t.Fatal(err)
	}
	if err := s.ResolveProposal(ctx, c.ID, p.ID, ProposalAccepted); !errors.Is(err, ErrNotFound) {
		t.Errorf("second accept returned %v, want ErrNotFound", err)
	}
	// And it cannot be talked back down into being pending either.
	if err := s.ResolveProposal(ctx, c.ID, p.ID, ProposalDismissed); !errors.Is(err, ErrNotFound) {
		t.Errorf("dismissing an accepted proposal returned %v, want ErrNotFound", err)
	}

	got, err := s.Proposal(ctx, c.ID, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != ProposalAccepted {
		t.Errorf("status = %q, want %q", got.Status, ProposalAccepted)
	}
}

// A dismissed proposal is kept, not deleted. A model that suggests the same tavern at every
// scene end should be visibly doing that.
func TestADismissedProposalIsKept(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	p, err := s.AddProposal(ctx, c.ID, aProposal(ProposalPlace))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ResolveProposal(ctx, c.ID, p.ID, ProposalDismissed); err != nil {
		t.Fatal(err)
	}
	got, err := s.Proposal(ctx, c.ID, p.ID)
	if err != nil {
		t.Fatalf("a dismissed proposal is gone: %v", err)
	}
	if got.Status != ProposalDismissed {
		t.Errorf("status = %q", got.Status)
	}
}

// Every caller is downstream of a model. The CHECK in the migration would catch a bad kind,
// but as an opaque constraint failure at the end of a scene-end pass rather than as something
// the caller can log against the agent that said it.
func TestNonsenseIsRefusedBeforeItReachesTheTable(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	bad := []NewProposal{
		{Kind: "tavern", Payload: `{}`, Source: SourceChronicler},
		{Kind: ProposalPlace, Payload: "   ", Source: SourceChronicler},
		{Kind: ProposalPlace, Payload: `{}`, Source: ""},
	}
	for _, p := range bad {
		if _, err := s.AddProposal(ctx, c.ID, p); err == nil {
			t.Errorf("AddProposal accepted %+v", p)
		}
	}
	if err := s.ResolveProposal(ctx, c.ID, "prp_x", ProposalPending); err == nil {
		t.Error("a proposal was talked back into being pending")
	}
}

// The screens that own a kind read only their own kind: a places panel must not have to
// filter four sorts of proposal to find the one it can act on.
func TestProposalsCanBeReadOneKindAtATime(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	for _, kind := range []string{ProposalPlace, ProposalItem, ProposalItem} {
		if _, err := s.AddProposal(ctx, c.ID, aProposal(kind)); err != nil {
			t.Fatal(err)
		}
	}

	items, err := s.ProposalsByKind(ctx, c.ID, ProposalItem)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Errorf("items = %d, want 2", len(items))
	}
	// A valid kind nobody has proposed anything of comes back empty rather than erroring.
	objectives, err := s.ProposalsByKind(ctx, c.ID, ProposalObjective)
	if err != nil {
		t.Fatal(err)
	}
	if len(objectives) != 0 {
		t.Errorf("objectives = %d, want 0", len(objectives))
	}
	if _, err := s.ProposalsByKind(ctx, c.ID, "tavern"); err == nil {
		t.Error("an unknown kind was queried rather than refused")
	}
}

// Two campaigns are two games, and a proposal from one must never appear in the other's
// review — every other table in here is scoped the same way.
func TestProposalsAreScopedToTheirCampaign(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	one, _ := newCampaign(t, s)
	two, _ := newCampaign(t, s)

	p, err := s.AddProposal(ctx, one.ID, aProposal(ProposalPlace))
	if err != nil {
		t.Fatal(err)
	}
	pending, err := s.PendingProposals(ctx, two.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Errorf("the other campaign sees %+v", pending)
	}
	if err := s.ResolveProposal(ctx, two.ID, p.ID, ProposalAccepted); !errors.Is(err, ErrNotFound) {
		t.Errorf("the other campaign resolved it: %v", err)
	}
}
