package main

import (
	"context"
	"fmt"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/canon"
	"ipg/internal/store"
)

// MaxTicksPerAdvance caps how many goals move in one pass.
//
// Each tick is a model call on a sequential server, so an unbounded advance in a campaign
// with a dozen factions would leave the player staring at a spinner for minutes. Four is
// enough for the world to feel alive per advance without that.
const MaxTicksPerAdvance = 4

// TickEvery is how many scene closes buy one automatic advance.
//
// SessionEvery's shape and SessionEvery's argument: a tick is a generation on a close that
// already runs ~18s, so it fires on some closes and not all of them. Three rather than five,
// because a world standing still is the complaint this exists to answer and five closes is an
// evening.
const TickEvery = 3

// AutoTicksPerClose is how many entities one AUTOMATIC advance may move, against
// MaxTicksPerAdvance's four for the button.
//
// One, and the arithmetic is the argument rather than the taste. The fold's budget is one
// generation on one close in five — 0.2 generations per close, which is the profile the ~18s
// close was measured at. One entity every third close is 0.33, about a second and a half on
// that pass. Four would be 1.33, which is most of what the close is doing, and rollUp's own
// comment says that is the line.
//
// A player who wants the world to lurch still has the button, and it still moves four. The two
// are paying with different money: there, the player asked for a lot to happen and is watching
// a spinner they chose; here, they pressed "end scene" and are waiting to read a paragraph.
const AutoTicksPerClose = 1

// TickReport is what one advance did.
//
// Events are listed but the UI keeps them hidden by default: the player is not supposed to
// know what happened while they were away. Showing the list would spoil the discovery that
// witness scoping exists to create.
type TickReport struct {
	Elapsed string `json:"elapsed"`
	// Moved counts goals that advanced, which is all the player sees unless they choose to look.
	Moved  int      `json:"moved"`
	Events []string `json:"events"`
	// Skipped counts entities passed over because nothing they wanted was still open.
	Skipped int `json:"skipped"`
}

// tickTarget is one entity eligible to advance.
type tickTarget struct {
	kind        string
	id          string
	name        string
	description string

	longTermGoal  string
	shortTermGoal string
	goalStatus    string
	nextStep      string
}

// AdvanceWorld moves the world on while the player is elsewhere.
//
// Every event becomes a fact witnessed by the entity it happened to, and NOT by the player
// unless the tick says they would plainly have noticed. That is the whole feature: the world
// changes unobserved, and the player finds out by asking someone who was there.
func (s *SessionService) AdvanceWorld(ctx context.Context, campaignID, elapsed string) (TickReport, error) {
	client := s.settings.koboldClient()
	if client == nil {
		return TickReport{}, apperr.New(apperr.CodeNoModel, "no KoboldCpp endpoint configured")
	}
	elapsed = strings.TrimSpace(elapsed)
	if elapsed == "" {
		elapsed = "Some time"
	}

	report := TickReport{Elapsed: elapsed}
	err := s.queueFor(campaignID).Run(ctx, func(runCtx context.Context) error {
		var err error
		report, err = s.advanceWorld(runCtx, campaignID, elapsed, MaxTicksPerAdvance)
		return err
	})
	if err != nil {
		return report, err
	}
	return report, nil
}

// advanceWorld is the pass itself, with no queueing: the caller owns the slot.
//
// Extracted so a scene close can run it inside the slot it is already holding. That is not
// tidiness — session.Queue.Run REFUSES rather than blocks, returning ERR_BUSY immediately,
// so calling the exported AdvanceWorld from inside another job would fail silently and the
// world would never move on its own at all. rollUp is the precedent: an unexported pass
// called inside a Run, exported nowhere.
//
// `max` is the caller's budget. The button passes MaxTicksPerAdvance; an automatic tick
// riding a scene close passes far less, because the two are paying with different money —
// see AutoTicksPerClose.
func (s *SessionService) advanceWorld(
	ctx context.Context, campaignID, elapsed string, max int,
) (TickReport, error) {
	client := s.settings.koboldClient()
	if client == nil {
		return TickReport{}, apperr.New(apperr.CodeNoModel, "no KoboldCpp endpoint configured")
	}
	report := TickReport{Elapsed: elapsed}
	runCtx := ctx
	{
		c, err := s.st.Campaign(runCtx, campaignID)
		if err != nil {
			return report, codedStorageErr(err)
		}
		pc, err := s.st.PlayerCharacter(runCtx, campaignID)
		if err != nil {
			return report, codedStorageErr(err)
		}

		targets, others, err := s.tickTargets(runCtx, campaignID)
		if err != nil {
			return report, err
		}
		report.Skipped = len(others) - len(targets)

		block := s.canonBlock(runCtx, campaignID)
		tick := agents.NewTick(client)

		for i, tgt := range targets {
			if i >= max {
				report.Skipped++
				continue
			}
			res, err := tick.Advance(runCtx, agents.TickInput{
				Recent:        s.recentAttempts(runCtx, campaignID, tgt.id),
				NarrativeLang: c.NarrativeLang,
				Canon:         block,
				Kind:          tgt.kind,
				Name:          tgt.name,
				Description:   tgt.description,
				LongTermGoal:  tgt.longTermGoal,
				ShortTermGoal: tgt.shortTermGoal,
				GoalStatus:    tgt.goalStatus,
				NextStep:      tgt.nextStep,
				Others:        namesExcept(others, tgt.name),
				PlayerName:    pc.Name,
				Elapsed:       elapsed,
			})
			if err != nil {
				// One entity failing must not stop the rest of the world.
				continue
			}

			s.applyTick(runCtx, campaignID, c, pc, tgt, res)
			report.Moved++
			report.Events = append(report.Events, fmt.Sprintf("%s: %s", tgt.name, res.Event))
		}
	}
	return report, nil
}

// tickDue reports whether enough scenes have closed to buy an automatic advance.
//
// Derived from stored state rather than from a counter, which is rollUp's property and its
// reason: there is nothing to migrate, nothing to drift, and a pass that failed does not consume
// the closes it would have counted — LastWorldTick ignores a logged failure, so the next close
// fires instead.
func (s *SessionService) tickDue(ctx context.Context, campaignID string) bool {
	last, err := s.st.LastWorldTick(ctx, campaignID)
	if err != nil {
		return false
	}
	since, err := s.st.ClosedScenesSince(ctx, campaignID, last)
	if err != nil {
		return false
	}
	return since >= TickEvery
}

// tickWorldAtClose moves the world on its own, on one scene close in TickEvery.
//
// SILENT on failure, the fold's precedent verbatim: a failed chronicle loses a scene permanently
// and the player is told, while a failed advance loses nothing at all — the closes it would have
// counted are still counted at the next one. It returns nothing and adds nothing to SceneReport.
//
// It adds no EVENTS to the report either, and no count. TickReport.Events is hidden behind a
// deliberate reveal in TimePasses.svelte for the whole feature's reason — the world changes
// unobserved and the player finds out by asking somebody who was there — and a line saying
// "three things happened while you were away" is that spoiler with the details filed off. The
// record is world_tick_log and the witness-scoped facts themselves.
//
// It IS visible as a stage, because "any long backend step needs its own visible state" is the
// finding that produced turn.stage: a close that takes a few seconds longer than the last one
// for no visible reason reads as a hang.
//
// `elapsed` is passed empty and advanceWorld defaults it to "Some time". Go invents no narrative
// prose anywhere in this app — the rule that kept a system turn off SetPresence and left the
// chronicler's disposition reason alone — and inventing one here would mean writing it in the
// campaign's language, which nothing in Go does.
func (s *SessionService) tickWorldAtClose(ctx context.Context, campaignID, sceneID string, at int) {
	if s.settings.koboldClient() == nil || !s.tickDue(ctx, campaignID) {
		return
	}
	_ = s.queueFor(campaignID).Run(ctx, func(runCtx context.Context) error {
		s.stage(campaignID, StageAdvancing)
		report, err := s.advanceWorld(runCtx, campaignID, "", AutoTicksPerClose)
		_ = s.st.LogWorldTick(runCtx, store.WorldTick{
			CampaignID: campaignID, AtTurn: at, SceneID: sceneID,
			Elapsed: report.Elapsed, Moved: report.Moved, Skipped: report.Skipped,
			ErrorCode: apperr.CodeOf(err),
		})
		return nil
	})
}

// applyTick records the event and moves the goal.
func (s *SessionService) applyTick(
	ctx context.Context, campaignID string, c store.Campaign, pc store.Character,
	tgt tickTarget, res agents.TickResult,
) {
	// Witnesses are the entity it happened to — and the player only when they would plainly
	// have noticed. This is what keeps off-screen events genuinely off-screen.
	witnesses := []string{tgt.id}
	if res.InvolvesPlayer {
		witnesses = append(witnesses, pc.ID)
	}
	_, _ = s.st.AddFact(ctx, store.Fact{
		CampaignID: campaignID, Text: res.Event, CreatedTurn: c.TurnCounter,
		Salience: 3, Witnesses: witnesses,
	})

	switch tgt.kind {
	case agents.TickNPC:
		st, err := s.st.NPCState(ctx, tgt.id)
		if err != nil {
			return
		}
		applyGoal(&st.ShortTermGoal, &st.GoalStatus, &st.NextStep, res)
		_ = s.st.SetNPCState(ctx, st)

		// The entity remembers it happening to them, not just that it happened.
		_, _ = s.st.AddEpisode(ctx, store.Episode{
			CampaignID: campaignID, EntityID: tgt.id, Text: res.Event,
			Salience: 3, CreatedTurn: c.TurnCounter,
		})

	case agents.TickFaction:
		factions, err := s.st.Factions(ctx, campaignID)
		if err != nil {
			return
		}
		for _, f := range factions {
			if f.ID != tgt.id {
				continue
			}
			applyGoal(&f.ShortTermGoal, &f.GoalStatus, &f.NextStep, res)
			_ = s.st.UpdateFaction(ctx, f)
			break
		}
	}
}

// applyGoal moves a goal, leaving any field the tick declined to fill exactly as it was.
func applyGoal(goal, status, next *string, res agents.TickResult) {
	if res.ShortTermGoal != "" {
		*goal = res.ShortTermGoal
	}
	if res.GoalStatus != "" {
		*status = res.GoalStatus
	}
	if res.NextStep != "" {
		*next = res.NextStep
	}
}

// tickTargets returns entities whose goals are still open, plus a description of everyone in
// the world.
//
// Descriptions, not bare names: given only "Torvin" alongside a next step mentioning "the
// caravan master", the model merged the two into "the caravan master, Torvin". Saying who
// each one is keeps them distinct.
//
// Achieved and abandoned goals are skipped: an entity with nothing left to want has nothing
// to advance, and ticking them would only invent busywork.
func (s *SessionService) tickTargets(ctx context.Context, campaignID string) ([]tickTarget, []string, error) {
	var targets []tickTarget
	var names []string

	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return nil, nil, apperr.Wrap(apperr.CodeStorage, err)
	}
	for _, npc := range npcs {
		names = append(names, describe(npc.Name, npc.Persona))
		st, err := s.st.NPCState(ctx, npc.ID)
		if err != nil {
			continue
		}
		if !goalIsOpen(st.GoalStatus) || (st.ShortTermGoal == "" && st.LongTermGoal == "") {
			continue
		}
		targets = append(targets, tickTarget{
			kind: agents.TickNPC, id: npc.ID, name: npc.Name, description: npc.Persona,
			longTermGoal: st.LongTermGoal, shortTermGoal: st.ShortTermGoal,
			goalStatus: st.GoalStatus, nextStep: st.NextStep,
		})
	}

	factions, err := s.st.Factions(ctx, campaignID)
	if err != nil {
		return nil, nil, apperr.Wrap(apperr.CodeStorage, err)
	}
	for _, f := range factions {
		detail := "a faction"
		if f.Ideology != "" {
			detail += " — " + f.Ideology
		}
		names = append(names, describe(f.Name, detail))
		if !goalIsOpen(f.GoalStatus) || (f.ShortTermGoal == "" && f.LongTermGoal == "") {
			continue
		}
		targets = append(targets, tickTarget{
			kind: agents.TickFaction, id: f.ID, name: f.Name, description: f.Ideology,
			longTermGoal: f.LongTermGoal, shortTermGoal: f.ShortTermGoal,
			goalStatus: f.GoalStatus, nextStep: f.NextStep,
		})
	}

	return targets, names, nil
}

// goalIsOpen reports whether there is anything left to pursue.
func goalIsOpen(status string) bool {
	return status == "" || status == store.GoalActive || status == store.GoalBlocked
}

// describe renders an entity as "Name (who they are)", trimmed so a long persona does not
// crowd the prompt.
func describe(name, detail string) string {
	detail = strings.TrimSpace(detail)
	if detail == "" {
		return name
	}
	if len([]rune(detail)) > 90 {
		detail = string([]rune(detail)[:90]) + "…"
	}
	return name + " (" + detail + ")"
}

// namesExcept drops the entry describing the entity being ticked, matching on the name that
// precedes the parenthesised description.
func namesExcept(names []string, exclude string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		if nameOf(n) != exclude {
			out = append(out, n)
		}
	}
	return out
}

// nameOf returns the entity name from a description produced by describe.
func nameOf(described string) string {
	if i := strings.Index(described, " ("); i > 0 {
		return described[:i]
	}
	return described
}

// canonBlock assembles the world block, or returns nothing if it cannot.
func (s *SessionService) canonBlock(ctx context.Context, campaignID string) string {
	rules, err := s.st.WorldRules(ctx, campaignID)
	if err != nil {
		return ""
	}
	factions, err := s.st.Factions(ctx, campaignID)
	if err != nil {
		return ""
	}
	block, err := canon.Build(entriesFor(rules, factions), CanonBudget, canon.Estimate)
	if err != nil {
		return ""
	}
	return block.Text
}

// recentAttempts lists what an entity already tried, so a tick does not repeat a beat.
//
// Without this the world loops: the same goal, unchanged, produces the same idea every time
// it is advanced.
func (s *SessionService) recentAttempts(ctx context.Context, campaignID, entityID string) []string {
	episodes, err := s.st.EpisodesFor(ctx, campaignID, entityID, 4)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(episodes))
	for _, e := range episodes {
		out = append(out, e.Text)
	}
	return out
}
