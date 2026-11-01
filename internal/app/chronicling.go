package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// the scene-end passes: what happened, whether it contradicts canon, and what
// the chronicler wants changed.
//
// Split out of sessionservice.go, which had grown to 3547 lines. Nothing moved but the
// declarations themselves; SessionService is one type across these files and worldtick.go
// and rollup.go, exactly as CanonService and PlaceService are each spread over two.

// chronicle extracts and applies the record of one scene, returning what landed.
func (s *SessionService) chronicle(ctx context.Context, campaignID string, c store.Campaign, scene store.Scene) ([]string, error) {
	client := s.settings.koboldClient()
	if client == nil {
		return nil, nil
	}
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	// Only this scene's turns: the previous scene already has its own record. Asked for by
	// scene rather than filtered out of the recent ones by turn index, so a long scene cannot
	// be silently clipped by the limit on a campaign-wide read.
	turns, err := s.st.SceneTurns(ctx, campaignID, scene.ID, 100)
	if err != nil {
		return nil, err
	}

	transcript := make([]agents.Exchange, 0, len(turns))
	for _, t := range turns {
		transcript = append(transcript, agents.Exchange{Role: t.Role, Speaker: t.Speaker, Content: t.Content})
	}
	if len(transcript) == 0 {
		return nil, nil // nothing happened; nothing to remember
	}

	present := make([]string, 0, len(npcs))
	byName := map[string]string{strings.ToLower(pc.Name): pc.ID}
	// Only NPCs have goals and feelings to update. The player is a valid witness and can be
	// remembered, but writing npc_state for them would create a row nothing ever reads.
	isNPC := make(map[string]bool, len(npcs))
	for _, n := range npcs {
		present = append(present, n.Name)
		byName[strings.ToLower(n.Name)] = n.ID
		isNPC[n.ID] = true
	}

	// What is already on a clock, by name. KnownPlaces' argument and more sharply: a threat is
	// by definition still looming, so a model asked at every close whether anything is coming
	// will answer with the same one every time.
	comingNames := []string{}
	if coming, err := s.st.Threats(ctx, campaignID); err == nil {
		for _, t := range coming {
			if t.Looming() {
				comingNames = append(comingNames, t.Name)
			}
		}
	}

	// The map the campaign already holds, so the tavern is proposed once rather than at
	// every scene end that happens in it.
	knownPlaces := []string{}
	if places, err := s.st.Places(ctx, campaignID); err == nil {
		for _, p := range places {
			knownPlaces = append(knownPlaces, p.Name)
		}
	}
	// Open objectives only, offered as handles. A finished quest cannot be advanced and an
	// abandoned one should not be.
	// The stretch of its arc this campaign is in, or the zero value. Best-effort like every
	// other enrichment on this path: a spine that cannot be read costs the pass its one question
	// about the story's shape and must not cost the scene its record.
	var stage store.ArcStage
	if arc, ok, err := s.st.Arc(ctx, campaignID); err == nil && ok {
		stage, _ = arc.Current()
	}

	open := []agents.OpenObjective{}
	if objectives, err := s.st.OpenObjectives(ctx, campaignID, pc.ID); err == nil {
		for _, o := range objectives {
			open = append(open, agents.OpenObjective{ID: o.ID, Title: o.Title, Progress: o.Progress})
		}
	}

	ch, err := agents.NewChronicler(client).Extract(ctx, agents.ChronicleInput{
		NarrativeLang: c.NarrativeLang,
		PlayerName:    pc.Name,
		Present:       present,
		Transcript:    transcript,
		KnownPlaces:   knownPlaces,
		// The PLACE catalog, so a proposed room can carry what the scene showed. Never the
		// condition one: a `wounded` tavern would hold an until-healed tag no healing path
		// reaches. Enumerated into the grammar, so an invented slug is unemittable.
		PlaceVocabulary: rules.PlaceConditionSlugs(),
		// Names only, so the pass proposes a monster once rather than at every close from
		// then on. How close each one is stays out deliberately: the question here is
		// "is this already known", and a chronicler shown a clock would write towards it.
		Coming:     comingNames,
		Objectives: open,
		// Where the campaign is in its own shape, and only the CURRENT stage. A chronicler
		// shown the stages still to come reads the scene towards them, which is the
		// chronicler-and-canon problem exactly — the pass whose job is to record what happened
		// must not be shown what was supposed to happen.
		Stage: stage.Intent,
		Ends:  stage.EndsWhen,
	})
	if err != nil {
		// A pass that produced nothing is exactly the one worth diagnosing, so it is logged
		// too. Recording only successes made the audit trail useless in the one case it
		// existed for.
		_ = s.st.LogChronicle(ctx, campaignID, c.TurnCounter, "", "FAILED: "+err.Error())
		return nil, err
	}

	applied := s.applyChronicle(ctx, campaignID, c, scene, ch, byName, isNPC)
	applied = append(applied, s.checkCanon(ctx, campaignID, c, ch)...)

	// The audit trail records what was proposed alongside what actually landed. Without it a
	// bad pass is undiagnosable: a corrupted campaign and no way to tell which pass did it.
	appliedJSON, _ := json.Marshal(applied)
	_ = s.st.LogChronicle(ctx, campaignID, c.TurnCounter, ch.Raw, string(appliedJSON))
	s.emit(EventChronicle, strings.Join(applied, "; "))
	return applied, nil
}

// checkCanon weighs the scene's new facts against authored world rules and records any
// contradiction for review.
//
// Never blocks and never rewrites: a checker that cites canon will sometimes flag a
// legitimate development, so the player decides what to do about it.
func (s *SessionService) checkCanon(ctx context.Context, campaignID string, c store.Campaign, ch agents.Chronicle) []string {
	client := s.settings.koboldClient()
	if client == nil || len(ch.Facts) == 0 {
		return nil
	}
	worldRules, err := s.st.WorldRules(ctx, campaignID)
	if err != nil {
		return nil
	}

	rules := make([]agents.CanonRule, 0, len(worldRules))
	for _, r := range worldRules {
		if r.Active {
			rules = append(rules, agents.CanonRule{ID: r.ID, Text: r.Text})
		}
	}
	facts := make([]string, 0, len(ch.Facts))
	for _, f := range ch.Facts {
		facts = append(facts, f.Text)
	}

	var out []string
	for _, pr := range agents.NewPlotCheck(client).Check(ctx, agents.PlotCheckInput{
		NarrativeLang: c.NarrativeLang, Rules: rules, NewFacts: facts, Summary: ch.Summary,
	}) {
		if _, err := s.st.AddContradiction(ctx, store.Contradiction{
			CampaignID: campaignID, RuleID: pr.Rule, Detail: pr.Detail, AtTurn: c.TurnCounter,
		}); err == nil {
			out = append(out, "flagged: "+pr.Detail)
		}
	}
	return out
}

// applyChronicle writes the extraction to the store, returning a readable account of what
// landed and what was refused.
func (s *SessionService) applyChronicle(
	ctx context.Context, campaignID string, c store.Campaign, scene store.Scene,
	ch agents.Chronicle, byName map[string]string, isNPC map[string]bool,
) []string {
	var applied []string
	id := func(name string) (string, bool) {
		v, ok := byName[strings.ToLower(strings.TrimSpace(name))]
		return v, ok
	}

	// The scene row carries the title and summary for the journal; the summaries table carries
	// the same text keyed by turn range, which is the shape prompt assembly reads. Two readers
	// with genuinely different needs, so both are written rather than one derived from the other.
	if ch.Title != "" || ch.Summary != "" {
		if err := s.st.SetSceneRecord(ctx, scene.ID, ch.Title, ch.Summary); err == nil && ch.Title != "" {
			applied = append(applied, "titled: "+ch.Title)
		}
	}

	if ch.Summary != "" {
		if _, err := s.st.AddSummary(ctx, store.Summary{
			CampaignID: campaignID, Level: store.LevelScene,
			CoversFrom: scene.StartedTurn, CoversTo: c.TurnCounter, Text: ch.Summary,
		}); err == nil {
			applied = append(applied, "summary")
		}
	}

	for _, f := range ch.Facts {
		witnesses := make([]string, 0, len(f.Witnesses))
		for _, w := range f.Witnesses {
			if entityID, ok := id(w); ok {
				witnesses = append(witnesses, entityID)
			}
		}
		if len(witnesses) == 0 {
			continue
		}
		if _, err := s.st.AddFact(ctx, store.Fact{
			CampaignID: campaignID, Text: f.Text, SceneID: scene.ID,
			CreatedTurn: c.TurnCounter, Salience: f.Salience, Witnesses: witnesses,
		}); err == nil {
			applied = append(applied, "fact: "+f.Text)
		}
	}

	for _, e := range ch.Episodes {
		entityID, ok := id(e.Entity)
		if !ok {
			continue
		}
		if _, err := s.st.AddEpisode(ctx, store.Episode{
			CampaignID: campaignID, EntityID: entityID, Text: e.Text,
			Salience: e.Salience, CreatedTurn: c.TurnCounter,
		}); err == nil {
			applied = append(applied, "episode for "+e.Entity)
		}
	}

	for _, u := range ch.Updates {
		entityID, ok := id(u.Entity)
		// Measured: the chronicler proposed a goal update for the player character. The reason
		// for skipping it has changed and the skip has not. The player now DOES have goals —
		// a long-term drive, authored on the sheet, which the Narrator reads — so this is no
		// longer a write nobody reads. It is a write nobody asked for: the player's ambitions
		// are theirs to state, and a pass that rewrote them unattended at scene end would be
		// the game deciding what its player wants.
		if !ok || !isNPC[entityID] {
			continue
		}
		state, err := s.st.NPCState(ctx, entityID)
		if err != nil {
			continue
		}
		// The agent capped the delta; the store clamps the absolute value.
		state.Disposition += u.DispositionDelta
		if u.Reason != "" {
			state.DispositionReason = u.Reason
		}
		if u.ShortTermGoal != "" {
			state.ShortTermGoal = u.ShortTermGoal
		}
		if u.GoalStatus != "" {
			state.GoalStatus = u.GoalStatus
		}
		if err := s.st.SetNPCState(ctx, state); err == nil {
			applied = append(applied, "updated "+u.Entity)
		}
	}

	applied = append(applied, s.proposeFromChronicle(ctx, campaignID, c, ch)...)

	for _, r := range ch.Rejected {
		applied = append(applied, "REJECTED "+r)
	}
	return applied
}

// proposeFromChronicle turns the scene's places, items and objectives into things the player
// can rule on.
//
// Nothing here creates a place or an item. They go to `proposals`, which is the whole point of
// the spine: an agent writes a proposal and only a player turns one into a row. Objectives are
// the one exception, and only halfway — a nudge to progress or a "stuck" is applied, because
// both are reversible in a click, while achieved and abandoned are downgraded to proposals.
func (s *SessionService) proposeFromChronicle(
	ctx context.Context, campaignID string, c store.Campaign, ch agents.Chronicle,
) []string {
	var applied []string

	propose := func(kind, payload, reason string) bool {
		_, err := s.st.AddProposal(ctx, campaignID, store.NewProposal{
			Kind: kind, Payload: payload, Source: store.SourceChronicler,
			AtTurn: c.TurnCounter, Reason: reason,
		})
		return err == nil
	}

	for _, place := range ch.Places {
		payload, err := json.Marshal(map[string]any{
			"name": place.Name, "description": place.Description,
			"conditions": place.Conditions,
		})
		if err != nil {
			continue
		}
		if propose(store.ProposalPlace, string(payload), "the scene happened here") {
			applied = append(applied, "proposed place: "+place.Name)
		}
	}

	for _, item := range ch.Items {
		payload, err := json.Marshal(map[string]any{
			"name": item.Item, "holder": item.Holder, "lost": item.Lost,
		})
		if err != nil {
			continue
		}
		reason := item.Holder + " has it now"
		if item.Lost {
			reason = item.Holder + " lost it"
		}
		if propose(store.ProposalItem, string(payload), reason) {
			applied = append(applied, "proposed item: "+item.Item)
		}
	}

	for _, quest := range ch.Quests {
		payload, err := json.Marshal(map[string]string{
			"title": quest.Title, "detail": quest.Detail, "nextStep": quest.NextStep,
		})
		if err != nil {
			continue
		}
		if propose(store.ProposalQuest, string(payload), "the scene turned this up") {
			applied = append(applied, "proposed quest: "+quest.Title)
		}
	}

	// The spine moving on. A PROPOSAL, never an application, and it is the one thing here that
	// is downgraded even though the chronicler was asked a direct question about it —
	// ObjectiveService.Close's rule one level up. Advancing the arc is the largest claim
	// anything in this app can make about a campaign, and unlike a disposition swing the player
	// cannot undo it in their head.
	if ch.StageDone {
		if arc, ok, err := s.st.Arc(ctx, campaignID); err == nil && ok {
			if current, live := arc.Current(); live {
				payload, err := json.Marshal(map[string]string{
					"stageId": current.ID, "intent": current.Intent, "note": ch.StageNote,
				})
				if err == nil && propose(store.ProposalStage, string(payload), ch.StageNote) {
					applied = append(applied, "proposed the story moves on from: "+current.Intent)
				}
			}
		}
	}

	for _, threat := range ch.Threats {
		payload, err := json.Marshal(map[string]string{
			"name": threat.Name, "detail": threat.Detail,
		})
		if err != nil {
			continue
		}
		if propose(store.ProposalThreat, string(payload), "the scene pointed at this") {
			applied = append(applied, "proposed threat: "+threat.Name)
		}
	}

	for _, move := range ch.Objectives {
		objective, err := s.st.Objective(ctx, campaignID, move.ID)
		if err != nil {
			continue
		}
		if move.NeedsConfirming {
			payload, err := json.Marshal(map[string]any{
				"objectiveId": move.ID, "title": objective.Title, "status": move.Status,
			})
			if err != nil {
				continue
			}
			if propose(store.ProposalObjective, string(payload), move.Note) {
				applied = append(applied, "proposed "+move.Status+": "+objective.Title)
			}
			continue
		}

		proposed := fmt.Sprintf("move %+d status=%s", move.Move, move.Status)
		objective.Progress += move.Move
		if move.Status != "" {
			objective.Status = move.Status
		}
		if move.Note != "" {
			objective.NextStep = move.Note
		}
		if err := s.st.UpdateObjective(
			ctx, campaignID, objective, c.TurnCounter, store.MovedByChronicler, proposed,
		); err == nil {
			applied = append(applied, "moved objective: "+objective.Title)
		}
	}
	return applied
}
