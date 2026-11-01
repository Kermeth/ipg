package app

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

// ObjectiveProposal is one thing to work on, as the review panel renders it.
//
// Existing marks a title the campaign already holds, greyed rather than hidden for the reason
// a known rule is: a second pass over the same notes proposing the same objectives has not
// changed its mind, and hiding them would make it look as though it had.
type ObjectiveProposal struct {
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	NextStep string `json:"nextStep"`
	Existing bool   `json:"existing"`
}

// ArcProposal is the campaign's spine, as the review panel renders it.
//
// Existing marks a campaign that already has one, greyed rather than hidden for RuleProposal's
// reason — and here it matters more, because accepting REPLACES the spine rather than adding to
// it, and an author needs to see that they are about to overwrite something.
type ArcProposal struct {
	Title    string             `json:"title"`
	Premise  string             `json:"premise"`
	Stages   []ArcStageProposal `json:"stages"`
	Existing bool               `json:"existing"`
}

// ArcStageProposal is one stretch of the campaign.
type ArcStageProposal struct {
	Intent   string `json:"intent"`
	EndsWhen string `json:"endsWhen"`
}

// WorldComposition is a reading of the notes, ready to review.
type WorldComposition struct {
	Rules      []RuleProposal      `json:"rules"`
	Factions   []FactionProposal   `json:"factions"`
	Objectives []ObjectiveProposal `json:"objectives"`
	// Arc is the spine. Its zero value is a pass that produced none, which is a campaign that
	// goes on having whatever spine it had — including none.
	Arc ArcProposal `json:"arc"`
	// Dropped is what validation threw away, in the author's face rather than in a log. A pass
	// that produced less than expected is the one worth being able to diagnose.
	Dropped []string `json:"dropped"`
	// FactionsErrorCode and ObjectivesErrorCode are set when an earlier pass succeeded and only
	// a later one failed. What came before is still returned: three model calls is a long wait,
	// and losing the parts that worked because a part after them did not is the wrong trade.
	FactionsErrorCode   string `json:"factionsErrorCode"`
	ObjectivesErrorCode string `json:"objectivesErrorCode"`
	ArcErrorCode        string `json:"arcErrorCode"`
	ErrorCode           string `json:"errorCode"`
}

// AcceptCanonInput is what the author ticked.
type AcceptCanonInput struct {
	CampaignID string              `json:"campaignId"`
	Rules      []RuleProposal      `json:"rules"`
	Factions   []FactionProposal   `json:"factions"`
	Objectives []ObjectiveProposal `json:"objectives"`
	// Arc is the spine, written only when it has stages — an unticked arc arrives as the zero
	// value and is skipped, which is what makes accepting the rules without the spine possible.
	Arc ArcProposal `json:"arc"`
}

// ComposeWorld files a world's notes into canon. It writes nothing.
//
// THREE passes inside ONE queue slot: rules with their riders, factions with their tenets, and
// the objectives a player could pursue in the world those two describe. Separate passes rather
// than one grammar with three arrays, which is the chronicler's truncation failure with three
// times as much to lose — whichever array came last would be the one that vanished. Separate
// slots would let a player's turn land between the readings.
//
// Only the first pass is allowed to fail the whole call, because it is the only one with
// nothing before it worth keeping.
//
// The objectives pass is the one that is not canon. It is here because it reads the same
// document: an objective is a handhold into a world, and the notes that say what the world is
// are the notes that say what there is to do in it. It is written to `objectives`, not to
// `world_rules` — canon is authored and permanent, an objective is finished and closed.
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

	// Objectives are NOT added to `held`. That block is the canon already written, offered so a
	// pass adds rather than restates, and an objective is not canon — it is one person's
	// errand, and a loremaster shown a list of them starts writing the world around them.
	// Restating one is caught on the way out instead, by Existing.
	objectiveSeen := map[string]bool{}
	if pc, err := s.st.PlayerCharacter(ctx, in.CampaignID); err == nil {
		existingObjectives, err := s.st.Objectives(ctx, in.CampaignID, pc.ID)
		if err == nil {
			for _, o := range existingObjectives {
				objectiveSeen[strings.ToLower(strings.TrimSpace(o.Title))] = true
			}
		}
	}

	input := agents.LoreInput{
		NarrativeLang: c.NarrativeLang,
		Name:          c.Name,
		Brief:         c.Brief,
		Notes:         notes,
		Existing:      held,
		// Riders match against the tags actually in play, and those are conditions AND traits.
		// Offering only the condition catalog would make a rule about the cowardly unwritable.
		//
		// The conditions are narrowed by the campaign's register and the traits are not, which is
		// each catalog's own contract rather than an inconsistency: TraitSlugs is the unnarrowed
		// half everywhere (the adversary agent and the sheet's picker both take it), and it is
		// PersonTraitSlugs that holds anything back. What matters here is that an author in an
		// intimate campaign can write a rider naming `smitten`, which a standard-only list made
		// silently unwritable.
		Vocabulary:  append(rules.CatalogSlugsFor(c.Register), rules.TraitSlugs()...),
		RuleKinds:   store.ValidRuleKinds(),
		ActionKinds: rules.ActionKinds(),
	}

	var (
		lore          agents.Lore
		factionLore   agents.Lore
		objectiveLore agents.Lore
		arcLore       agents.Lore
		factionErr    string
		objectiveErr  string
		arcErr        string
	)
	// All three passes in ONE queue slot, as the character composer runs its two: a slot per
	// pass would let a player's turn land between the readings, and half a world composed
	// against canon that moved underneath it is worse than a longer wait.
	if err := s.queues.For(in.CampaignID).Run(ctx, func(runCtx context.Context) error {
		lm := agents.NewLoremaster(client)
		var err error
		if lore, err = lm.ReadRules(runCtx, input); err != nil {
			return err
		}
		// A later pass may fail on its own without costing an earlier one. Recorded, not
		// returned: what came before is already in hand and worth keeping.
		if factionLore, err = lm.ReadFactions(runCtx, input); err != nil {
			factionErr = apperr.CodeOf(err)
			factionLore = agents.Lore{}
		}
		if objectiveLore, err = lm.ReadObjectives(runCtx, input); err != nil {
			objectiveErr = apperr.CodeOf(err)
			objectiveLore = agents.Lore{}
		}
		// The spine last, and it is the pass that can most afford to be: a campaign with rules,
		// factions and objectives and no arc is every campaign this app has ever had, whereas
		// an arc with none of those is a shape with nothing in it.
		if arcLore, err = lm.ReadArc(runCtx, input); err != nil {
			arcErr = apperr.CodeOf(err)
			arcLore = agents.Lore{}
		}
		return nil
	}); err != nil {
		return WorldComposition{ErrorCode: apperr.CodeOf(err)}, nil
	}

	dropped := append(lore.Rejected, factionLore.Rejected...)
	dropped = append(dropped, objectiveLore.Rejected...)
	dropped = append(dropped, arcLore.Rejected...)
	out := WorldComposition{
		Rules:               []RuleProposal{},
		Factions:            []FactionProposal{},
		Objectives:          []ObjectiveProposal{},
		Dropped:             dropped,
		FactionsErrorCode:   factionErr,
		ObjectivesErrorCode: objectiveErr,
		ArcErrorCode:        arcErr,
	}
	if !arcLore.Arc.Empty() {
		_, hasArc, _ := s.st.Arc(ctx, in.CampaignID)
		out.Arc = ArcProposal{
			Title: arcLore.Arc.Title, Premise: arcLore.Arc.Premise,
			Stages: []ArcStageProposal{}, Existing: hasArc,
		}
		for _, stage := range arcLore.Arc.Stages {
			out.Arc.Stages = append(out.Arc.Stages, ArcStageProposal{
				Intent: stage.Intent, EndsWhen: stage.EndsWhen,
			})
		}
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
	for _, o := range objectiveLore.Objectives {
		out.Objectives = append(out.Objectives, ObjectiveProposal{
			Title: o.Title, Detail: o.Detail, NextStep: o.NextStep,
			Existing: objectiveSeen[strings.ToLower(o.Title)],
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

	if len(in.Objectives) > 0 {
		// Looked up once, and only when there is something to own. An objective belongs to the
		// PLAYER — ObjectiveBlock renders "what <Name> is working on" and the chronicler offers
		// open ones as handles — and store.CreateObjective refuses a row without an owner.
		pc, err := s.st.PlayerCharacter(ctx, in.CampaignID)
		if err != nil {
			return CanonView{}, codedStorageErr(err)
		}
		c, err := s.st.Campaign(ctx, in.CampaignID)
		if err != nil {
			return CanonView{}, codedStorageErr(err)
		}
		for _, o := range in.Objectives {
			// The same gate ObjectiveService.Save uses, for AcceptCanon's own reason: a title
			// that reached a checkbox is not thereby a title that may be written.
			title := agents.ProposedObjectiveTitle(o.Title)
			if title == "" {
				continue
			}
			// Created at the campaign's current turn, active and at nothing — CreateObjective's
			// own defaults. A composed objective has not been worked on, whatever the notes say
			// about the world it came from.
			if _, err := s.st.CreateObjective(ctx, in.CampaignID, store.NewObjective{
				OwnerID:     pc.ID,
				Title:       title,
				Detail:      strings.TrimSpace(o.Detail),
				NextStep:    strings.TrimSpace(o.NextStep),
				CreatedTurn: c.TurnCounter,
			}); err != nil {
				return CanonView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
			}
		}
	}

	// The spine, and it REPLACES rather than adds — SetArc's rule. An arc arriving with no
	// stages is one the author left unticked, and skipping it is what makes "accept the rules
	// but not the shape" possible.
	if len(in.Arc.Stages) > 0 {
		c, err := s.st.Campaign(ctx, in.CampaignID)
		if err != nil {
			return CanonView{}, codedStorageErr(err)
		}
		stages := make([]store.NewArcStage, 0, len(in.Arc.Stages))
		for _, stage := range in.Arc.Stages {
			stages = append(stages, store.NewArcStage{
				Intent: strings.TrimSpace(stage.Intent), EndsWhen: strings.TrimSpace(stage.EndsWhen),
			})
		}
		if _, err := s.st.SetArc(ctx, in.CampaignID, store.NewArc{
			Title: strings.TrimSpace(in.Arc.Title), Premise: strings.TrimSpace(in.Arc.Premise),
			AtTurn: c.TurnCounter, Stages: stages,
		}); err != nil {
			return CanonView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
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
