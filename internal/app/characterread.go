package app

import (
	"context"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/kobold"
	"ipg/internal/memory"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// the reader: one model call that proposes traits and goals from a card, and
// the accept path that turns what the author ticked into rows.
//
// Split out of characterservice.go, which had grown to 769 lines holding four
// unrelated jobs. CharacterService is one type across these files, the shape
// canoncompose.go established and sessionservice.go's fourteen files follow.

// TraitProposal is one trait the reader suggests, as the review panel renders it.
type TraitProposal struct {
	Slug     string `json:"slug"`
	Label    string `json:"label"`
	Polarity int    `json:"polarity"`
	// Why is the part of the description that produced it. A proposal nobody can check is a
	// proposal nobody should accept.
	Why string `json:"why"`
	// Known marks a trait whose polarity the rules fix, so the panel can say so.
	Known bool `json:"known"`
	// Existing marks one the character already has, greyed rather than hidden: a second
	// reading that silently dropped them would look like it had changed its mind.
	Existing bool `json:"existing"`
}

// InferInput is a card to read. The card travels BY VALUE, not by id, so a brand-new NPC can
// be read before their row exists — which is when an author most wants it.
type InferInput struct {
	CampaignID  string     `json:"campaignId"`
	CharacterID string     `json:"characterId"`
	Name        string     `json:"name"`
	Kind        string     `json:"kind"`
	Card        store.Card `json:"card"`
}

// Proposals is a reading, ready to review.
type Proposals struct {
	Traits        []TraitProposal `json:"traits"`
	LongTermGoal  string          `json:"longTermGoal"`
	ShortTermGoal string          `json:"shortTermGoal"`
	// The goals already set, so the panel can show what would be replaced rather than
	// overwriting something the author wrote by hand without saying so.
	CurrentLongTermGoal  string `json:"currentLongTermGoal"`
	CurrentShortTermGoal string `json:"currentShortTermGoal"`
	// ErrorCode is returned as DATA, following ConnectionStatus: a turn in progress and an
	// unreachable model are states this screen renders inline, not exceptions it throws.
	ErrorCode string `json:"errorCode"`
}

// AcceptInput is what the author ticked.
type AcceptInput struct {
	CampaignID  string          `json:"campaignId"`
	CharacterID string          `json:"characterId"`
	Traits      []TraitProposal `json:"traits"`
	// The Set flags distinguish "leave this alone" from "set it to nothing", which an empty
	// string alone cannot.
	SetLongTerm   bool   `json:"setLongTerm"`
	LongTermGoal  string `json:"longTermGoal"`
	SetShortTerm  bool   `json:"setShortTerm"`
	ShortTermGoal string `json:"shortTermGoal"`
}

// Accepted is the character after the proposals landed.
type Accepted struct {
	Tags  []rules.Tag    `json:"tags"`
	State store.NPCState `json:"state"`
}

// Infer reads a card and proposes traits and goals. It writes nothing.
//
// Runs on the campaign's queue, so it can never overlap a turn — and is refused rather than
// queued if one is in progress, which is why the refusal comes back as a field the screen can
// render rather than as an exception.
func (s *CharacterService) Infer(ctx context.Context, in InferInput) (Proposals, error) {
	card := memoryCard(in.Card)
	if card.Empty() {
		return Proposals{}, apperr.New(apperr.CodeInvalidInput, "nothing has been written yet")
	}
	// Ownership before the model check, so an id from another campaign is refused whether or
	// not one happens to be loaded. The store's character writes are keyed on id alone.
	c, err := s.st.Campaign(ctx, in.CampaignID)
	if err != nil {
		return Proposals{}, codedStorageErr(err)
	}
	if in.CharacterID != "" {
		if _, err := s.owned(ctx, in.CampaignID, in.CharacterID); err != nil {
			return Proposals{}, err
		}
	}
	client := s.settings.koboldClient()
	if client == nil {
		return Proposals{ErrorCode: apperr.CodeNoModel}, nil
	}

	out, err := s.read(ctx, readRequest{
		client:      client,
		lang:        c.NarrativeLang,
		register:    c.Register,
		campaignID:  in.CampaignID,
		characterID: in.CharacterID,
		name:        in.Name,
		kind:        in.Kind,
		card:        card,
		queue:       true,
	})
	if err != nil {
		return Proposals{}, err
	}
	return out, nil
}

// readRequest is one reading, as both callers of the reader describe it.
type readRequest struct {
	client *kobold.Client
	lang   string
	// register narrows the trait vocabulary the reader is offered. A permanent trait is the
	// difficulty of the rest of the campaign, so the intimate slice is held back unless the
	// campaign asked for it — see rules.PersonTraitSlugs.
	register    string
	campaignID  string
	characterID string
	name        string
	kind        string
	card        memory.Card
	// queue is false when the caller is ALREADY inside the campaign's queue slot. Compose runs
	// two model calls that must not be separated by a turn, so it holds one slot around both;
	// re-entering here would deadlock against a queue that refuses rather than waits.
	queue bool
}

// read is the reader pass, shared by Infer and Compose so the two cannot drift about budgets,
// what counts as an existing trait, or which goals are offered as replaced.
//
// Model and queue failures come back inside Proposals.ErrorCode rather than as an error, which
// is what lets a caller keep the rest of its work when only the reading failed.
func (s *CharacterService) read(ctx context.Context, req readRequest) (Proposals, error) {
	// An existing character contributes what they already have, so a reading adds rather than
	// restates. A new one contributes nothing, which is correct: they have nothing yet.
	var existing []rules.Tag
	out := Proposals{}
	if req.characterID != "" {
		existing, _ = s.st.ActiveTags(ctx, req.campaignID, req.characterID)
		if state, err := s.st.NPCState(ctx, req.characterID); err == nil {
			out.CurrentLongTermGoal, out.CurrentShortTermGoal = state.LongTermGoal, state.ShortTermGoal
		}
	}

	// Rendered through the same budgeted renderer the digest uses, so a monstrous imported
	// card is trimmed by machinery that is already tested rather than by an ad-hoc rule.
	block, err := memory.CardBlock(req.card, memory.ReaderBudget, nil)
	if err != nil {
		return Proposals{}, apperr.Wrap(apperr.CodeInternal, err)
	}

	var reading agents.Reading
	call := func(runCtx context.Context) error {
		var err error
		reading, err = agents.NewReader(req.client).Read(runCtx, agents.ReaderInput{
			NarrativeLang: req.lang,
			Name:          req.name,
			Card:          block.Text,
			Existing:      existing,
			Vocabulary:    rules.PersonTraitSlugs(req.register),
			// The player has a long-term drive and nothing else: a short-term objective is
			// the current scene's business, and the player's is theirs to decide.
			WantShortTerm: req.kind != store.KindPC,
		})
		return err
	}
	run := call
	if req.queue {
		run = func(runCtx context.Context) error {
			return s.queues.For(req.campaignID).Run(runCtx, call)
		}
	}
	if err := run(ctx); err != nil {
		return Proposals{ErrorCode: apperr.CodeOf(err)}, nil
	}

	held := map[string]bool{}
	for _, t := range existing {
		held[t.Slug] = true
	}
	out.Traits = make([]TraitProposal, 0, len(reading.Traits))
	for _, p := range reading.Traits {
		out.Traits = append(out.Traits, TraitProposal{
			Slug: p.Slug, Label: p.Label, Polarity: p.Polarity,
			Why: p.Why, Known: p.Known, Existing: held[p.Slug],
		})
	}
	out.LongTermGoal, out.ShortTermGoal = reading.LongTermGoal, reading.ShortTermGoal
	return out, nil
}

// Accept applies what the author ticked.
//
// Everything is re-validated here rather than trusted from the review panel. The frontend is
// ours, but so is every agent, and their output is parsed as untrusted text every time; a
// proposal that made it to a checkbox is not thereby a proposal that may be written.
func (s *CharacterService) Accept(ctx context.Context, in AcceptInput) (Accepted, error) {
	ch, err := s.owned(ctx, in.CampaignID, in.CharacterID)
	if err != nil {
		return Accepted{}, err
	}

	if len(in.Traits) > 0 {
		batch := make([]TraitInput, 0, len(in.Traits))
		for _, p := range in.Traits {
			batch = append(batch, TraitInput{
				CampaignID: in.CampaignID, CharacterID: in.CharacterID,
				Slug: p.Slug, Label: p.Label, Polarity: p.Polarity,
			})
		}
		if _, err := s.AddTraits(ctx, batch); err != nil {
			return Accepted{}, err
		}
	}

	state, err := s.st.NPCState(ctx, in.CharacterID)
	if err != nil {
		return Accepted{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	changed := false
	if in.SetLongTerm {
		state.LongTermGoal = strings.TrimSpace(in.LongTermGoal)
		changed = true
	}
	// The player character has a long-term drive and nothing else. Storing a short-term goal
	// for them would create state nothing reads, since the world tick only ever targets NPCs.
	if in.SetShortTerm && ch.Kind != store.KindPC {
		state.ShortTermGoal = strings.TrimSpace(in.ShortTermGoal)
		changed = true
	}
	if changed {
		state.EntityID = in.CharacterID
		if err := s.st.SetNPCState(ctx, state); err != nil {
			return Accepted{}, apperr.Wrap(apperr.CodeStorage, err)
		}
	}

	tags, err := s.tagsFor(ctx, in.CampaignID, in.CharacterID)
	if err != nil {
		return Accepted{}, err
	}
	return Accepted{Tags: tags, State: state}, nil
}
