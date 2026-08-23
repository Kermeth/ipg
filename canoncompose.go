package main

import (
	"context"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// Composing canon from a world's notes.
//
// The character composer's shape, with one difference that runs through the whole file: a card
// field is prose, and a world rule can carry a RIDER — a standing modifier on every matching
// roll for the rest of the campaign. Everywhere else in this app a model is refused that
// authority on purpose; a proposed item arrives with no grant precisely because a model that
// decides an item is worth +1 has decided the difficulty of every future roll.
//
// It is allowed here because the author asked for it, and it is made survivable by three
// things: every closed vocabulary is enumerated into the grammar so a typo is unemittable, an
// inert rider is dropped rather than saved looking active, and the review shows every modifier
// as a signed number beside the sentence it came from. Nothing is written without a tick.

// ComposeWorldInput is a world's notes on their way to becoming canon.
type ComposeWorldInput struct {
	CampaignID string `json:"campaignId"`
	Notes      string `json:"notes"`
}

// RuleProposal is one world rule, as the review panel renders it.
type RuleProposal struct {
	Kind   string       `json:"kind"`
	Text   string       `json:"text"`
	Weight int          `json:"weight"`
	Rider  *rules.Rider `json:"rider,omitempty"`
	// Summary is what the rider does, in plain words. Computed in Go rather than in the panel
	// because it is the thing review depends on: nobody reads the consequences out of a
	// predicate and three bands of tag operations at a glance, and a rider nobody read is a
	// rider nobody should accept.
	Summary string `json:"summary"`
	// Global marks a rider that puts a flat modifier on EVERY roll in the campaign. Legitimate
	// when a person chooses it — a dying world really can be harder at everything — and
	// almost never what a model meant, so it is badged rather than refused.
	Global bool `json:"global"`
	// RiderDropped says mechanics were proposed and discarded because they could not fire.
	// Shown rather than swallowed: an author who wrote a rule about magic and got flavour back
	// needs to know which half went missing.
	RiderDropped bool `json:"riderDropped"`
	// Existing marks a rule whose text is already canon, greyed rather than hidden so a second
	// pass does not look like it changed its mind.
	Existing bool `json:"existing"`
}

// FactionProposal is one organisation, as the review panel renders it.
type FactionProposal struct {
	Name          string   `json:"name"`
	Summary       string   `json:"summary"`
	Ideology      string   `json:"ideology"`
	LongTermGoal  string   `json:"longTermGoal"`
	ShortTermGoal string   `json:"shortTermGoal"`
	Tenets        []string `json:"tenets"`
	Existing      bool     `json:"existing"`
}

// WorldComposition is a reading of the notes, ready to review.
type WorldComposition struct {
	Rules    []RuleProposal    `json:"rules"`
	Factions []FactionProposal `json:"factions"`
	// Dropped is what validation threw away, in the author's face rather than in a log. A pass
	// that produced less than expected is the one worth being able to diagnose.
	Dropped []string `json:"dropped"`
	// FactionsErrorCode is set when the rules pass succeeded and only the second one failed.
	// The rules are still returned: two model calls is a long wait, and losing the half that
	// worked because the half after it did not is the wrong trade.
	FactionsErrorCode string `json:"factionsErrorCode"`
	ErrorCode         string `json:"errorCode"`
}

// AcceptCanonInput is what the author ticked.
type AcceptCanonInput struct {
	CampaignID string            `json:"campaignId"`
	Rules      []RuleProposal    `json:"rules"`
	Factions   []FactionProposal `json:"factions"`
}

// ComposeWorld files a world's notes into canon. It writes nothing.
//
// Two passes inside ONE queue slot: rules with their riders, then factions with their tenets.
// Two slots would let a player's turn land between them, and one grammar emitting both arrays
// is the chronicler's truncation failure with twice as much to lose — whichever array came
// second would be the one that vanished.
func (s *CanonService) ComposeWorld(ctx context.Context, in ComposeWorldInput) (WorldComposition, error) {
	notes := store.TrimWorldNotes(in.Notes)
	if notes == "" {
		return WorldComposition{}, apperr.New(apperr.CodeInvalidInput, "nothing has been written yet")
	}
	c, err := s.st.Campaign(ctx, in.CampaignID)
	if err != nil {
		return WorldComposition{}, codedStorageErr(err)
	}
	client := s.settings.koboldClient()
	if client == nil {
		return WorldComposition{ErrorCode: apperr.CodeNoModel}, nil
	}

	existingRules, err := s.st.WorldRules(ctx, in.CampaignID)
	if err != nil {
		return WorldComposition{}, codedStorageErr(err)
	}
	existingFactions, err := s.st.Factions(ctx, in.CampaignID)
	if err != nil {
		return WorldComposition{}, codedStorageErr(err)
	}

	held := make([]string, 0, len(existingRules)+len(existingFactions))
	ruleSeen := map[string]bool{}
	for _, r := range existingRules {
		held = append(held, r.Text)
		ruleSeen[strings.ToLower(strings.TrimSpace(r.Text))] = true
	}
	factionSeen := map[string]bool{}
	for _, f := range existingFactions {
		held = append(held, f.Name+": "+f.Summary)
		factionSeen[strings.ToLower(strings.TrimSpace(f.Name))] = true
	}

	input := agents.LoreInput{
		NarrativeLang: c.NarrativeLang,
		Name:          c.Name,
		Brief:         c.Brief,
		Notes:         notes,
		Existing:      held,
		// Riders match against the tags actually in play, and those are conditions AND traits.
		// Offering only the condition catalog would make a rule about the cowardly unwritable.
		Vocabulary:  append(rules.CatalogSlugs(), rules.TraitSlugs()...),
		RuleKinds:   store.ValidRuleKinds(),
		ActionKinds: rules.ActionKinds(),
	}

	var (
		lore        agents.Lore
		factionLore agents.Lore
		factionErr  string
	)
	if err := s.queues.For(in.CampaignID).Run(ctx, func(runCtx context.Context) error {
		lm := agents.NewLoremaster(client)
		var err error
		if lore, err = lm.ReadRules(runCtx, input); err != nil {
			return err
		}
		// The second pass may fail on its own without costing the first. Recorded, not
		// returned: the rules are already in hand and worth keeping.
		if factionLore, err = lm.ReadFactions(runCtx, input); err != nil {
			factionErr = apperr.CodeOf(err)
			factionLore = agents.Lore{}
		}
		return nil
	}); err != nil {
		return WorldComposition{ErrorCode: apperr.CodeOf(err)}, nil
	}

	out := WorldComposition{
		Rules:             []RuleProposal{},
		Factions:          []FactionProposal{},
		Dropped:           append(lore.Rejected, factionLore.Rejected...),
		FactionsErrorCode: factionErr,
	}
	if out.Dropped == nil {
		out.Dropped = []string{}
	}
	for _, r := range lore.Rules {
		out.Rules = append(out.Rules, RuleProposal{
			Kind: r.Kind, Text: r.Text, Weight: r.Weight, Rider: r.Rider,
			Summary:      agents.RiderSummary(r.Rider),
			Global:       agents.GlobalModifier(r.Rider),
			RiderDropped: r.RiderDropped,
			Existing:     ruleSeen[strings.ToLower(r.Text)],
		})
	}
	for _, f := range factionLore.Factions {
		out.Factions = append(out.Factions, FactionProposal{
			Name: f.Name, Summary: f.Summary, Ideology: f.Ideology,
			LongTermGoal: f.LongTermGoal, ShortTermGoal: f.ShortTermGoal,
			Tenets:   f.Tenets,
			Existing: factionSeen[strings.ToLower(f.Name)],
		})
	}
	return out, nil
}

// AcceptCanon creates what the author ticked.
//
// Re-validated here rather than trusted from the review panel, as CharacterService.Accept is
// and for a sharper version of the same reason: the frontend is ours, but these rows carry
// arithmetic that will be applied to every roll from now on. A rider that reached a checkbox
// is not thereby a rider that may be written.
func (s *CanonService) AcceptCanon(ctx context.Context, in AcceptCanonInput) (CanonView, error) {
	if _, err := s.st.Campaign(ctx, in.CampaignID); err != nil {
		return CanonView{}, codedStorageErr(err)
	}
	kinds := map[string]bool{}
	for _, k := range store.ValidRuleKinds() {
		kinds[k] = true
	}

	for _, r := range in.Rules {
		text := strings.TrimSpace(r.Text)
		if text == "" || !kinds[r.Kind] {
			continue
		}
		rule := store.WorldRule{
			CampaignID: in.CampaignID,
			Kind:       r.Kind,
			Text:       text,
			Weight:     clampInt(r.Weight, 1, 5),
			Active:     true,
			Rider:      r.Rider,
		}
		if _, err := s.st.CreateWorldRule(ctx, rule); err != nil {
			// Almost always the rider: the store refuses one that could never fire. Retried
			// without it rather than losing a true sentence about the world over its
			// mechanics, which is the same trade the composer makes when it drops one.
			rule.Rider = nil
			if _, err := s.st.CreateWorldRule(ctx, rule); err != nil {
				return CanonView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
			}
		}
	}

	for _, f := range in.Factions {
		name := agents.ProposedFactionName(f.Name)
		if name == "" {
			continue
		}
		created, err := s.st.CreateFaction(ctx, store.Faction{
			CampaignID:    in.CampaignID,
			Name:          name,
			Summary:       strings.TrimSpace(f.Summary),
			Ideology:      strings.TrimSpace(f.Ideology),
			LongTermGoal:  strings.TrimSpace(f.LongTermGoal),
			ShortTermGoal: strings.TrimSpace(f.ShortTermGoal),
			GoalStatus:    store.GoalActive,
			// Standing stays 0. It is AUTHORED and reaches the dice verbatim rather than
			// banded to ±1 the way a disposition is, so its size is a statement the player
			// makes deliberately — not one a model guesses from a paragraph.
		})
		if err != nil {
			return CanonView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
		}
		for _, text := range f.Tenets {
			if text = strings.TrimSpace(text); text == "" {
				continue
			}
			if _, err := s.st.AddTenet(ctx, created.ID, text, 1); err != nil {
				return CanonView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
			}
		}
	}
	return s.View(ctx, in.CampaignID)
}

// WorldNotes returns the freeform description the canon was composed from.
func (s *CanonService) WorldNotes(ctx context.Context, campaignID string) (string, error) {
	notes, err := s.st.WorldNotes(ctx, campaignID)
	if err != nil {
		return "", codedStorageErr(err)
	}
	return notes, nil
}

// SaveWorldNotes writes them, trimmed by the store rather than refused.
func (s *CanonService) SaveWorldNotes(ctx context.Context, campaignID, notes string) error {
	if err := s.st.SetWorldNotes(ctx, campaignID, notes); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
