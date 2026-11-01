package app

import (
	"testing"

	"ipg/internal/agents"
	"ipg/internal/store"
)

// The plan's cheap half. Everything here is Go reading rows and the transcript — which step the
// Director advanced, whose actor left the room, whether the scene has wandered far enough to be
// worth a generation. None of it asks a model anything, which is the whole point of the split:
// the model only answers the question Go decided was worth asking.

// planned puts a campaign, a scene and a plan in place without a model.
func planned(t *testing.T, s *SessionService, st *store.Store, steps []store.NewStep) (store.Campaign, store.Scene, store.ScenePlan) {
	t.Helper()
	ctx := t.Context()
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	scene, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := st.SetPlan(ctx, c.ID, store.NewPlan{
		SceneID: scene.ID, Intent: "The factor means to be paid before the tide turns.",
		EndsWhen: "The debt is settled or the tide turns.", Steps: steps,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c, scene, plan
}

// A step about somebody who is not in the room is one nobody can enact, so it is not offered.
// That is the rule the router's list and the referee's already follow, arriving at a third
// agent — and the world's own steps are always offered, having nobody who could be absent.
func TestOnlyStepsSomebodyPresentCanEnactAreOffered(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, plan := planned(t, s, st, nil)

	here, err := st.CreateNPC(ctx, c.ID, "Sera Vane", "A factor.", "Clipped.")
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := st.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}
	scene, _ := st.CurrentScene(ctx, c.ID)
	plan, err = st.SetPlan(ctx, c.ID, store.NewPlan{
		SceneID: scene.ID, Intent: plan.Intent,
		Steps: []store.NewStep{
			{ActorID: here.ID, Intent: "name a price", Attempt: true},
			{ActorID: elsewhere.ID, Intent: "arrive late"},
			{Intent: "the tide turns"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	present := []store.Character{here}
	steps, byHandle := stepHandles(plan, present)
	if len(steps) != 2 {
		t.Fatalf("offered %d steps, want the present one and the world's: %+v", len(steps), steps)
	}
	if steps[0].Who != "Sera Vane" || steps[1].Who != "" {
		t.Errorf("wrong steps offered: %+v", steps)
	}
	// Handles map back to real rows, which is what lets the beat close the right one.
	if byHandle[steps[0].Handle].ActorID != here.ID {
		t.Error("the handle does not map back to the step it named")
	}
	// And a handle nobody was offered maps to nothing rather than to a ghost.
	if byHandle["s9"].ID != "" {
		t.Error("an unoffered handle resolved to a step")
	}
}

// A step that is spent, blocked or given up is not offered again.
func TestSpentStepsAreNotOffered(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, plan := planned(t, s, st, []store.NewStep{
		{Intent: "the tide turns"},
		{Intent: "the lamp gutters"},
	})

	if err := st.SetStepStatus(ctx, plan.Steps[0].ID, store.GoalAchieved, 4); err != nil {
		t.Fatal(err)
	}
	reread, _, err := st.Plan(ctx, plan.SceneID)
	if err != nil {
		t.Fatal(err)
	}
	steps, _ := stepHandles(reread, nil)
	if len(steps) != 1 || steps[0].Intent != "the lamp gutters" {
		t.Fatalf("offered %+v, want only the open step", steps)
	}
	_ = c
}

// Advancing a step stamps the turn it was spent on and leaves a line in the log, so "why does
// this scene think it is about the harbour" is answerable after the plan has been rewritten.
func TestAdvancingSpendsTheStepAndLogsIt(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, plan := planned(t, s, st, []store.NewStep{{Intent: "the tide turns"}})

	s.advanceStep(ctx, c.ID, plan, plan.Steps[0], 7)

	reread, _, err := st.Plan(ctx, plan.SceneID)
	if err != nil {
		t.Fatal(err)
	}
	step := reread.Steps[0]
	if step.Status != store.GoalAchieved {
		t.Fatalf("status %q, want achieved", step.Status)
	}
	if step.SpentTurn == nil || *step.SpentTurn != 7 {
		t.Fatalf("spent turn %v, want 7", step.SpentTurn)
	}
	log, err := st.PlanLog(ctx, plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 1 || log[0].Source != store.PlannedByDirector {
		t.Fatalf("log = %+v, want one director entry", log)
	}
}

// Somebody sent out of the room stalls their step rather than ending it: the player removed
// them from the scene, not from the campaign, and bringing them back must bring it back.
func TestAnAbsentActorBlocksTheirStepAndComingBackRestoresIt(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, _ := planned(t, s, st, nil)
	sera, err := st.CreateNPC(ctx, c.ID, "Sera Vane", "A factor.", "Clipped.")
	if err != nil {
		t.Fatal(err)
	}
	scene, _ := st.CurrentScene(ctx, c.ID)
	plan, err := st.SetPlan(ctx, c.ID, store.NewPlan{
		SceneID: scene.ID, Steps: []store.NewStep{{ActorID: sera.ID, Intent: "name a price"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// She is gone.
	s.blockAbsentSteps(ctx, c.ID, plan, nil, 3)
	reread, _, _ := st.Plan(ctx, scene.ID)
	if reread.Steps[0].Status != store.GoalBlocked {
		t.Fatalf("status %q, want blocked", reread.Steps[0].Status)
	}
	if steps, _ := stepHandles(reread, []store.Character{sera}); len(steps) != 0 {
		t.Error("a blocked step is still being offered")
	}

	// And back. Reopening clears the stamp, so it is genuinely open rather than
	// open-but-already-spent.
	if err := st.SetStepStatus(ctx, reread.Steps[0].ID, store.GoalActive, 5); err != nil {
		t.Fatal(err)
	}
	back, _, _ := st.Plan(ctx, scene.ID)
	if back.Steps[0].SpentTurn != nil {
		t.Error("a reopened step is still stamped as spent")
	}
	if steps, _ := stepHandles(back, []store.Character{sera}); len(steps) != 1 {
		t.Error("the step did not come back with her")
	}
}

// The fuse, which decides whether rewriting the plan is worth a generation. Everything it reads
// is a row or a transcript, so this is the test that keeps a replan off the common turn.
func TestTheReplanFuse(t *testing.T) {
	open := store.ScenePlan{
		ID: "pln_1", Status: store.GoalActive,
		Steps: []store.Step{{ID: "stp_1", Status: store.GoalActive}},
	}
	narrated := func(step string) store.Turn {
		return store.Turn{Role: store.RoleNarrator, PlanStep: step}
	}
	said := store.Turn{Role: store.RolePlayer}

	t.Run("a fresh plan with beats advancing it holds", func(t *testing.T) {
		turns := []store.Turn{narrated("stp_1"), said, narrated("")}
		if shouldReplan(open, turns, 10) {
			t.Error("re-planned a scene that is still following its plan")
		}
	})

	t.Run("three narrated beats advancing nothing light it", func(t *testing.T) {
		turns := []store.Turn{narrated(""), said, narrated(""), said, narrated("")}
		if !shouldReplan(open, turns, 10) {
			t.Error("the scene has left its plan behind and nothing noticed")
		}
	})

	t.Run("dialogue does not light it", func(t *testing.T) {
		// A scene carried by conversation is exactly the scene this must not fire in —
		// RecentBeats' finding, and the reason the unit is a beat rather than a turn.
		turns := []store.Turn{narrated("stp_1")}
		for i := 0; i < 9; i++ {
			turns = append(turns, said, store.Turn{Role: store.RoleNPC})
		}
		if shouldReplan(open, turns, 10) {
			t.Error("nine turns of talk lit a fuse counted in beats")
		}
	})

	t.Run("a step advanced on a character's row counts", func(t *testing.T) {
		// A voiced move is the character's to make, so its step is stamped on their line. A
		// fuse blind to that would read the beat that carried the plan furthest as a beat that
		// carried it nowhere.
		turns := []store.Turn{
			narrated(""), said, store.Turn{Role: store.RoleNPC, PlanStep: "stp_1"},
			said, narrated(""),
		}
		if shouldReplan(open, turns, 10) {
			t.Error("a voiced step did not count as the plan moving")
		}
	})

	t.Run("every step spent lights it", func(t *testing.T) {
		spent := open
		spent.Steps = []store.Step{{ID: "stp_1", Status: store.GoalAchieved}}
		if !shouldReplan(spent, nil, 10) {
			t.Error("the world has done everything it meant to and nothing noticed")
		}
	})

	t.Run("a blocked plan lights it", func(t *testing.T) {
		moved := open
		moved.Status = store.GoalBlocked
		if !shouldReplan(moved, nil, 10) {
			t.Error("the scene moved out from under its plan and nothing noticed")
		}
	})

	t.Run("the cooldown holds every route", func(t *testing.T) {
		recent := 9
		for _, plan := range []store.ScenePlan{
			{ID: "pln_1", Status: store.GoalBlocked, RevisedTurn: &recent},
			{ID: "pln_1", Status: store.GoalActive, RevisedTurn: &recent},
		} {
			if shouldReplan(plan, []store.Turn{narrated(""), narrated(""), narrated("")}, 10) {
				t.Error("re-planned again one beat after the last revision")
			}
		}
	})

	t.Run("a scene with no plan never re-plans", func(t *testing.T) {
		// Deliberate: the alternative is a generation every PlanCooldown beats forever in any
		// campaign whose model is unreachable. The retry is the next scene close.
		if shouldReplan(store.ScenePlan{}, []store.Turn{narrated(""), narrated(""), narrated("")}, 10) {
			t.Error("tried to revise a plan that does not exist")
		}
	})
}

// A revision replaces the plan rather than adding one, and carries the revision count forward.
func TestRevisingReplacesThePlan(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, scene, first := planned(t, s, st, []store.NewStep{{Intent: "the tide turns"}})

	second, err := st.SetPlan(ctx, c.ID, store.NewPlan{
		SceneID: scene.ID, Intent: "The tide has turned and the factor wants a name.",
		AtTurn: 12, Steps: []store.NewStep{{Intent: "the harbourmaster is sent for"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Revision != first.Revision+1 {
		t.Errorf("revision %d, want %d", second.Revision, first.Revision+1)
	}
	if second.RevisedTurn == nil || *second.RevisedTurn != 12 {
		t.Errorf("revised turn %v, want 12", second.RevisedTurn)
	}

	live, ok, err := st.Plan(ctx, scene.ID)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if live.ID != second.ID {
		t.Error("the old plan is still the scene's")
	}
	if len(live.Steps) != 1 || live.Steps[0].Intent != "the harbourmaster is sent for" {
		t.Fatalf("steps = %+v, want only the new one", live.Steps)
	}
}

// An attempt needs somebody to hold the dice. Enforced in the store as well as in the agent,
// because it is the column M11 branches on.
func TestAnAttemptWithNoActorIsNotAnAttempt(t *testing.T) {
	s, st, _ := newSessionService(t)
	_, _, plan := planned(t, s, st, []store.NewStep{
		{Intent: "the tide turns", Attempt: true},
	})
	if plan.Steps[0].Attempt {
		t.Error("a step nobody is attempting was written as an attempt")
	}
}

// The world's own step is always available, so a plan is never entirely unenactable just
// because the room emptied.
func TestTheWorldsStepNeedsNobody(t *testing.T) {
	s, st, _ := newSessionService(t)
	_, _, plan := planned(t, s, st, []store.NewStep{{Intent: "the tide turns"}})
	steps, _ := stepHandles(plan, nil)
	if len(steps) != 1 || steps[0].Who != "" {
		t.Fatalf("offered %+v, want the world's step with nobody attached", steps)
	}
	if steps[0].Handle == agents.NoStepHandle {
		t.Error("a real step was offered under the handle that means 'none of these'")
	}
}

// A revision replaces the plan row, so the log must not hang off it — otherwise the history of
// a plan is deleted at the exact moment it becomes the only record of that plan, and the audit
// trail holds nothing but the current revision, which is the state.
//
// objective_log.objective_id is the precedent: an audit log keeps its rows when the thing it
// logged about goes away.
func TestThePlanLogSurvivesARevision(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, scene, first := planned(t, s, st, []store.NewStep{{Intent: "the tide turns"}})

	if err := st.LogPlan(ctx, c.ID, first.ID, store.PlannedByAgent, "the tide turns", "1 step", 1); err != nil {
		t.Fatal(err)
	}
	s.advanceStep(ctx, c.ID, first, first.Steps[0], 2)

	if _, err := st.SetPlan(ctx, c.ID, store.NewPlan{
		SceneID: scene.ID, Intent: "Something else entirely.", AtTurn: 6,
		Steps: []store.NewStep{{Intent: "the lamp gutters"}},
	}); err != nil {
		t.Fatal(err)
	}

	log, err := st.PlanLog(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 2 {
		t.Fatalf("the revision destroyed the old plan's history: %d entries left, want 2", len(log))
	}
	if log[0].Source != store.PlannedByAgent || log[1].Source != store.PlannedByDirector {
		t.Errorf("log = %+v, want the planner then the director", log)
	}
}

// A deleted campaign should still take its logs with it.
func TestThePlanLogGoesWithTheCampaign(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, plan := planned(t, s, st, []store.NewStep{{Intent: "the tide turns"}})
	if err := st.LogPlan(ctx, c.ID, plan.ID, store.PlannedByAgent, "x", "y", 1); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteCampaign(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.DB().QueryRowContext(ctx, `SELECT count(*) FROM plan_log`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d plan-log rows outlived their campaign", n)
	}
}
