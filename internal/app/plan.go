package app

import (
	"context"
	"fmt"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/canon"
	"ipg/internal/store"
)

// the scene's plan: writing it at the close, offering it to the Director, and
// moving it as the beats go by.
//
// Two tiers, and the split is placesNamedIn's: **Go decides whether the question is worth
// asking, the model only answers it.** Everything that can be read off a row or off the
// transcript is free and happens on every turn — a step the Director just advanced, an actor
// who walked out, a scene that moved somewhere else. Only a plan the scene has genuinely left
// behind costs a generation, and only on a fuse.

// PlanPatience is how many narrated beats may advance nothing before the plan is worth
// rewriting.
//
// Three, matching PatienceLimit and SilenceLimit — this is the same shape as both of those and
// deliberately the same number: a rule that fires when the world has gone three beats without
// doing the thing it exists to do. It is the fuse, not the trigger; every other route to a
// replan is free.
const PlanPatience = 3

// PlanCooldown is the fewest narrated beats between two revisions.
//
// A replan is a generation on a turn, so how OFTEN one may happen is a budget rather than a
// judgement — voiceSlots' argument, and AllowedMoves' before it. Without it a scene that had
// wandered would re-plan on every beat, which is a plan that costs 2.5s a turn to describe
// whatever just happened.
const PlanCooldown = 3

// planScene writes the plan for the scene that is about to be played.
//
// Called from EndScene AFTER the opening beat, in its own queue slot. That ordering is most of
// what makes it affordable: the opening streams, so the player is reading a paragraph while
// this generates. It deliberately does not read the opening beat — which keeps it independent
// enough to overlap the opening on a second endpoint later, and honest about what it costs now.
//
// Best-effort and silent, tickWorldAtClose's contract: a scene with no plan is byte-for-byte
// the behaviour this app had before plans existed, which is the whole safety argument. Every
// campaign written before this, and every close where the model was unreachable, plays exactly
// as it always did.
func (s *SessionService) planScene(ctx context.Context, campaignID string) error {
	client := s.settings.koboldClient()
	if client == nil {
		return apperr.New(apperr.CodeNoModel, "no KoboldCpp endpoint configured")
	}
	in, scene, err := s.planInput(ctx, campaignID)
	if err != nil {
		return err
	}

	plan, err := agents.NewPlanner(client).Plan(ctx, in)
	if err != nil {
		return err
	}
	return s.writePlan(ctx, campaignID, scene, in, plan, store.PlannedByAgent)
}

// planInput assembles what the planner sees.
//
// Shares openScene's reads rather than inventing its own view of the next scene: they are two
// agents raising the same curtain, and a planner that disagreed with the opening beat about
// where anybody is would plan a scene the player never gets.
func (s *SessionService) planInput(
	ctx context.Context, campaignID string,
) (agents.PlanInput, store.Scene, error) {
	var in agents.PlanInput
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return in, store.Scene{}, codedStorageErr(err)
	}
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return in, store.Scene{}, codedStorageErr(err)
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return in, store.Scene{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	in.NarrativeLang = c.NarrativeLang
	in.CharacterName = pc.Name
	in.Brief = c.Brief
	in.Pace = scene.Pace

	// Canon, budgeted exactly as every other prompt budgets it. A planner that does not know
	// the standing truths of the world plans against a world that is not this one.
	if worldRules, err := s.st.WorldRules(ctx, campaignID); err == nil {
		factions, _ := s.st.Factions(ctx, campaignID)
		if block, err := canon.Build(entriesFor(worldRules, factions), CanonBudget, canon.Estimate); err == nil {
			in.Canon = block.Text
		}
	}

	// The scene that just ended, in the chronicler's words. NOT the transcript — the
	// historian's rule, and the reason this agent is cheap: it reads one sentence about what
	// happened rather than forty rows of it.
	if summaries := s.storySoFar(ctx, campaignID); len(summaries) > 0 {
		in.Summary = summaries[len(summaries)-1].Text
	}

	if place, ok, _ := s.st.ScenePlace(ctx, campaignID, scene.ID); ok {
		conditions, _ := s.st.ActiveTags(ctx, campaignID, place.ID)
		in.Place = agents.PlaceBlock(place.Name, place.Description, conditions)
	}

	in.Objectives = s.objectives(ctx, campaignID, pc)
	in.People = s.planPeople(ctx, campaignID)

	// Where the campaign is in its own shape. The premise says what the whole thing is about
	// and the current stage says which stretch of it this is; a plan that serves neither is a
	// plan for whatever happened five minutes ago.
	//
	// Only the CURRENT stage, never the list. A planner shown the stages still to come plans
	// them, which is the campaign's spine being spent by an agent that was asked about one
	// scene — and advancing it is a reviewed proposal precisely because nothing may do that
	// unattended.
	if arc, ok, err := s.st.Arc(ctx, campaignID); err == nil && ok {
		parts := []string{}
		if arc.Premise != "" {
			parts = append(parts, arc.Premise)
		}
		if stage, live := arc.Current(); live {
			parts = append(parts, "Right now: "+stage.Intent)
			if stage.EndsWhen != "" {
				parts = append(parts, "That stretch ends when: "+stage.EndsWhen)
			}
		}
		in.Arc = strings.Join(parts, "\n")
	}

	// What is coming, by name and description and WITHOUT its clock. The chronicler's
	// withholding, and for a sharper reason: a planner shown how full a clock is plans the
	// arrival, and when something lands is windThreat's and setNextPace's to decide.
	if t, ok, err := s.st.NearestThreat(ctx, campaignID); err == nil && ok {
		in.Threat = strings.TrimSpace(t.Name + ". " + t.Detail)
	}
	return in, scene, nil
}

// planPeople is who the plan may be about, as handles.
//
// The non-ephemeral cast, which is openScene's rule and its reason: a plan naming a walk-on
// that ForgetWalkOns deleted at the close would be a scene about somebody who no longer exists.
// Their short-term goal comes along because it is the whole reason to plan around a person
// rather than around the room.
func (s *SessionService) planPeople(ctx context.Context, campaignID string) []agents.PlanPerson {
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return nil
	}
	states, _ := s.st.AllNPCStates(ctx, campaignID)
	people := make([]agents.PlanPerson, 0, len(npcs))
	for _, npc := range npcs {
		if npc.Ephemeral {
			continue
		}
		people = append(people, agents.PlanPerson{
			// Handles are positional and stable only within one call, exactly as the referee's
			// entity handles are. They never reach the database — writePlan maps them back.
			Handle: fmt.Sprintf("c%d", len(people)+1),
			Name:   npc.Name,
			Wants:  strings.TrimSpace(states[npc.ID].ShortTermGoal),
		})
		if len(people) == RailLimit {
			break
		}
	}
	return people
}

// writePlan turns the agent's answer into rows, resolving handles back to ids.
func (s *SessionService) writePlan(
	ctx context.Context, campaignID string, scene store.Scene,
	in agents.PlanInput, plan agents.ScenePlan, source string,
) error {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return codedStorageErr(err)
	}
	// Handle back to store id. The agent answers in handles precisely so an actor nobody holds
	// is unemittable; this is the other half of that, and an unresolvable handle becomes the
	// world's step rather than being dropped — see ParsePlan, which makes the same choice for
	// the same reason.
	byHandle := map[string]string{}
	npcs, _ := s.st.NPCs(ctx, campaignID)
	for _, person := range in.People {
		if named, ok := findByName(npcs, person.Name); ok {
			byHandle[person.Handle] = named.ID
		}
	}

	steps := make([]store.NewStep, 0, len(plan.Steps))
	for _, step := range plan.Steps {
		steps = append(steps, store.NewStep{
			ActorID: byHandle[step.Actor], // empty for the world, and for anybody who has gone
			Intent:  step.Intent,
			Attempt: step.Attempt,
		})
	}

	written, err := s.st.SetPlan(ctx, campaignID, store.NewPlan{
		SceneID: scene.ID, Intent: plan.Intent, EndsWhen: plan.EndsWhen,
		AtTurn: c.TurnCounter, Steps: steps,
	})
	if err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	// What was proposed beside what landed. Best-effort: an audit row that fails to write must
	// not cost the scene the plan it just got.
	_ = s.st.LogPlan(ctx, campaignID, written.ID, source,
		summarisePlan(plan), fmt.Sprintf("%d steps", len(written.Steps)), c.TurnCounter)
	return nil
}

// summarisePlan renders what the agent said, for the log.
func summarisePlan(plan agents.ScenePlan) string {
	parts := make([]string, 0, len(plan.Steps)+1)
	parts = append(parts, plan.Intent)
	for _, step := range plan.Steps {
		mark := ""
		if step.Attempt {
			mark = " (attempt)"
		}
		parts = append(parts, step.Actor+": "+step.Intent+mark)
	}
	return strings.Join(parts, " | ")
}

// stepHandles offers the open steps to the Director, and maps the answer back.
//
// Only steps whose actor is PRESENT, plus the world's own. A step about somebody who has left
// the room is one nobody can enact this beat, and offering it would invite a beat about an
// empty chair — the same rule that narrows the router's list and the referee's, arriving at a
// third agent. Blocked steps are left out for the same reason and are NOT deleted: their actor
// may walk back in.
func stepHandles(plan store.ScenePlan, present []store.Character) ([]agents.DirectorStep, map[string]store.Step) {
	byHandle := map[string]store.Step{}
	out := []agents.DirectorStep{}
	for _, step := range plan.Steps {
		if !step.Open() {
			continue
		}
		who := ""
		if step.ActorID != "" {
			named, ok := findByID(present, step.ActorID)
			if !ok {
				continue // they are not here; the step waits
			}
			who = named.Name
		}
		handle := fmt.Sprintf("s%d", len(out)+1)
		out = append(out, agents.DirectorStep{Handle: handle, Who: who, Intent: step.Intent})
		byHandle[handle] = step
		if len(out) == agents.MaxPlanSteps {
			break
		}
	}
	return out, byHandle
}

// advanceStep marks the step a beat just enacted, and logs it.
//
// Free — no model call. The Director's answer IS the record, exactly as MoveWinds reads the
// catalog and winds a clock off the same answer. Best-effort and silent throughout: the beat
// has been written and shown, and a step that failed to close is one the next beat can close
// instead.
func (s *SessionService) advanceStep(
	ctx context.Context, campaignID string, plan store.ScenePlan, step store.Step, atTurn int,
) {
	if step.ID == "" {
		return
	}
	if err := s.st.SetStepStatus(ctx, step.ID, store.GoalAchieved, atTurn); err != nil {
		return
	}
	_ = s.st.LogPlan(ctx, campaignID, plan.ID, store.PlannedByDirector,
		step.Intent, "achieved", atTurn)
}

// blockAbsentSteps closes off the steps nobody present can enact.
//
// Blocked rather than abandoned, and blocked rather than deleted: the player sent the smith out
// of the room, not out of the campaign, and scene_absences is undone by DELETE for exactly this
// reason — a correction that cannot be taken back is not a correction. A step whose actor
// returns is offered again by stepHandles the moment they are present.
//
// Free, and run on every narrated beat. It reads the cast the turn has already loaded.
func (s *SessionService) blockAbsentSteps(
	ctx context.Context, campaignID string, plan store.ScenePlan,
	present []store.Character, atTurn int,
) {
	for _, step := range plan.Steps {
		if !step.Open() || step.ActorID == "" {
			continue
		}
		if _, here := findByID(present, step.ActorID); here {
			continue
		}
		if err := s.st.SetStepStatus(ctx, step.ID, store.GoalBlocked, atTurn); err == nil {
			_ = s.st.LogPlan(ctx, campaignID, plan.ID, store.PlannedByEngine,
				step.Intent, "blocked: nobody here to do it", atTurn)
		}
	}
}

// blockPlanOnMove blocks the whole plan when the beat walked the player somewhere else.
//
// A plan is for a scene, and a scene's place can change under it without the scene ending —
// followPlace is what does that, off a beat that took the player down a stair. Every step was
// written about the room they have left, so the honest state is blocked: the replan fuse then
// fires on the next beat and the scene gets a plan about where it now is.
func (s *SessionService) blockPlanOnMove(
	ctx context.Context, campaignID string, plan store.ScenePlan, atTurn int,
) {
	if plan.ID == "" || plan.Status != store.GoalActive {
		return
	}
	if err := s.st.SetPlanStatus(ctx, plan.ID, store.GoalBlocked, atTurn); err == nil {
		_ = s.st.LogPlan(ctx, campaignID, plan.ID, store.PlannedByEngine,
			plan.Intent, "blocked: the scene moved", atTurn)
	}
}

// shouldReplan decides whether rewriting the plan is worth a generation, without asking one.
//
// Everything here is derived from rows — the plan's status, its steps, and the plan_step column
// on the beats already in the transcript. No counter is kept, which is rollUp's property and
// worldtick's: there is nothing to drift and nothing to migrate.
//
// Three ways in, and a cooldown over all of them:
//   - every step is spent, so the world has done what it meant to do;
//   - the plan is blocked, which means the scene moved out from under it;
//   - PlanPatience narrated beats have advanced nothing, so the scene has quietly left it.
func shouldReplan(plan store.ScenePlan, turns []store.Turn, atTurn int) bool {
	if plan.ID == "" {
		return false
	}
	// A revision this recent has not had time to be wrong yet.
	if plan.RevisedTurn != nil && atTurn-*plan.RevisedTurn < PlanCooldown {
		return false
	}
	if plan.Status == store.GoalBlocked {
		return true
	}

	open := 0
	for _, step := range plan.Steps {
		if step.Open() {
			open++
		}
	}
	if open == 0 {
		return true
	}
	return beatsSinceStep(turns) >= PlanPatience
}

// beatsSinceStep counts the narrated beats at the end of the scene that advanced nothing.
//
// NARRATED beats only, because the Director is the only thing that can advance a step and it
// runs only when the Narrator answers — counting a dialogue turn would light this fuse in a
// scene carried by conversation, which is RecentBeats' finding one system over and the reason
// that constant is counted in beats rather than in turns.
func beatsSinceStep(turns []store.Turn) int {
	n := 0
	for i := len(turns) - 1; i >= 0; i-- {
		// Any row, whatever its role. A VOICED move is the character's to make, so the step it
		// carried is stamped on their line rather than on the narration — see voicedStepOf —
		// and a fuse that only looked at narrator rows would read the beat that advanced the
		// plan furthest as one that advanced nothing.
		if turns[i].PlanStep != "" {
			return n
		}
		// The unit is still the BEAT, and only a narrated one: the Director is the only thing
		// that can advance a step and it runs only when the Narrator answers, so counting
		// dialogue turns would light this fuse in a scene carried by conversation. RecentBeats'
		// finding one system over, and the reason that constant is counted in beats.
		if turns[i].Role == store.RoleNarrator {
			n++
		}
	}
	return n
}

// replan rewrites a plan the scene has walked away from.
//
// LAST in the beat, after followPlace, and for that call's own stated reason: nothing else in
// the turn waits on it, so the two and a half seconds land after the player already has
// everything to read. Best-effort and silent — a scene that fails to re-plan keeps the plan it
// has, which is the state it was already in.
func (s *SessionService) replan(ctx context.Context, campaignID string, tc turnContext, happened string) {
	plan, ok, err := s.st.Plan(ctx, tc.Scene.ID)
	if err != nil || !ok {
		return
	}
	if !shouldReplan(plan, tc.Turns, tc.Campaign.TurnCounter) {
		return
	}
	client := s.settings.koboldClient()
	if client == nil {
		return
	}

	in, scene, err := s.planInput(ctx, campaignID)
	if err != nil {
		return
	}
	in.Current = renderPlan(plan)
	// What made a revision worth paying for. The beat the player just read, not the whole
	// transcript: the planner has the closed scene's summary for history, and this is the one
	// thing that has happened since which the summary cannot know about.
	in.Happened = happened

	s.stage(campaignID, StagePlanning)
	revised, err := agents.NewPlanner(client).Replan(ctx, in)
	if err != nil {
		return
	}
	_ = s.writePlan(ctx, campaignID, scene, in, revised, store.PlannedByRevision)
}

// renderPlan writes a plan back out for the agent revising it.
//
// Steps carry their state, because "she already made her offer" is exactly what stops a
// revision re-planning something that has happened — which is the one instruction replanTask
// spends a line on.
func renderPlan(plan store.ScenePlan) string {
	var b strings.Builder
	if plan.Intent != "" {
		b.WriteString(plan.Intent + "\n")
	}
	if plan.EndsWhen != "" {
		b.WriteString("Ends when: " + plan.EndsWhen + "\n")
	}
	for _, step := range plan.Steps {
		state := "still to happen"
		switch step.Status {
		case store.GoalAchieved:
			state = "done"
		case store.GoalBlocked:
			state = "stalled"
		case store.GoalAbandoned:
			state = "given up"
		}
		fmt.Fprintf(&b, "- %s (%s)\n", step.Intent, state)
	}
	return strings.TrimSpace(b.String())
}
