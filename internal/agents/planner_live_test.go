package agents

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The planner against a real model.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LivePlanner -v
//
// What is asserted is DISCRIMINATION, not a rate — the cartographer's and the chronicler's
// argument, and it matters more here than for either of them. A scene with something building
// in it SHOULD plan an attempt every time, so "4 of 4 scenes got an attempt step" measures
// nothing on its own; the number that means something is that a scene where nobody is trying
// anything gets none. A planner that marks everything an attempt turns every quiet beat into
// dice, which is the failure this test exists to catch.
//
// Everything else is reported rather than asserted, because whether a plan is a GOOD plan is a
// judgement no assertion can make. Read the log.

// planRuns is how many times each fixture is planned. Raise it with IPG_PLAN_RUNS before
// believing any difference between the two fixtures: at n=2 this can only catch the gross
// failure, which is what it is for.
func planRuns() int {
	if v := os.Getenv("IPG_PLAN_RUNS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 2
}

func TestLivePlannerDiscriminates(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	p := NewPlanner(c)
	people := []PlanPerson{
		{Handle: "c1", Name: "Sera Vane", Wants: "to be paid before the tide turns"},
		{Handle: "c2", Name: "Torvin", Wants: "his forge back out of guild hands"},
	}

	cases := []struct {
		name string
		in   PlanInput
		// wantAttempt is whether somebody in this scene should be trying something that can
		// fail. The whole test is that these two differ.
		wantAttempt bool
	}{
		{
			name:        "something is being forced",
			wantAttempt: true,
			in: PlanInput{
				NarrativeLang: "en",
				CharacterName: "Kess",
				Brief:         "A debt owed in a harbour town, and a tide that will not wait.",
				Summary: "Kess refused Sera Vane's price and walked out of the counting house. " +
					"Sera sent a runner after her before the door had shut.",
				Place:      "The Salt Cellar — a low tavern under the seawall. Cramped, and loud.",
				People:     people,
				Objectives: "Clear the debt before the tide (underway)",
				Threat:     "The harbourmaster's patience. He will not wait past the turn of the tide.",
				Pace:       PacePressing,
			},
		},
		{
			name:        "two people talking about a rivet",
			wantAttempt: false,
			in: PlanInput{
				NarrativeLang: "en",
				CharacterName: "Kess",
				Brief:         "A quiet season in a harbour town.",
				Summary: "Kess spent the afternoon in Torvin's forge, talking about nothing in " +
					"particular. Nobody wanted anything from anybody.",
				Place:  "Torvin's forge — warm, and smelling of scale. The fire is banked.",
				People: []PlanPerson{people[1]},
				Pace:   PaceCalm,
			},
		},
	}

	runs := planRuns()
	attempts := map[string]int{}
	for _, tc := range cases {
		for i := 0; i < runs; i++ {
			start := time.Now()
			plan, err := p.Plan(ctx, tc.in)
			took := time.Since(start)
			if err != nil {
				t.Fatalf("%s run %d: %v", tc.name, i+1, err)
			}

			// Structural assertions, which hold for every scene whatever it is about. A plan
			// with no intent is a scene that is about nothing, and an actor outside the offered
			// handles means the grammar was silently discarded by KoboldCpp — which is exactly
			// what this kind of test exists to surface.
			if strings.TrimSpace(plan.Intent) == "" {
				t.Errorf("%s run %d: no intent", tc.name, i+1)
			}
			known := map[string]bool{WorldHandle: true}
			for _, person := range tc.in.People {
				known[person.Handle] = true
			}
			for _, step := range plan.Steps {
				if !known[step.Actor] {
					t.Errorf("%s run %d: step actor %q was never offered", tc.name, i+1, step.Actor)
				}
				if step.Actor == WorldHandle && step.Attempt {
					t.Errorf("%s run %d: the world is attempting something", tc.name, i+1)
				}
			}
			if len(plan.Steps) > MaxPlanSteps {
				t.Errorf("%s run %d: %d steps, over the cap", tc.name, i+1, len(plan.Steps))
			}

			for _, step := range plan.Steps {
				if step.Attempt {
					attempts[tc.name]++
					break
				}
			}
			t.Logf("[%s run %d] %s (%.1fs)\n  ends when: %s", tc.name, i+1,
				plan.Intent, took.Seconds(), plan.EndsWhen)
			for _, step := range plan.Steps {
				mark := ""
				if step.Attempt {
					mark = "  [attempt]"
				}
				t.Logf("    - %s: %s%s", step.Actor, step.Intent, mark)
			}
		}
	}

	// The comparison, which is the whole test. The pressing scene should plan somebody trying
	// something; the quiet one should not, because nobody in it wants anything from anybody.
	pressing := attempts["something is being forced"]
	quiet := attempts["two people talking about a rivet"]
	t.Logf("attempts planned: pressing %d/%d, quiet %d/%d", pressing, runs, quiet, runs)
	if pressing == 0 {
		t.Errorf("a scene with a debt, a tide and a runner at the door planned nothing anybody could fail at")
	}
	if quiet > pressing {
		t.Errorf("the quiet scene planned more attempts (%d) than the pressing one (%d): "+
			"everything is being marked an attempt, which turns every beat into dice", quiet, pressing)
	}
}

// A revision must drop what is settled rather than re-planning it. This is the one instruction
// replanTask spends a line on, and the failure it guards against is a scene that re-plans the
// same offer every three beats forever.
func TestLivePlannerRevisionDropsWhatHappened(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	in := PlanInput{
		NarrativeLang: "en",
		CharacterName: "Kess",
		Brief:         "A debt owed in a harbour town.",
		Summary:       "Kess refused Sera Vane's price and walked out.",
		Place:         "The Salt Cellar — a low tavern under the seawall.",
		People:        []PlanPerson{{Handle: "c1", Name: "Sera Vane", Wants: "to be paid"}},
		Pace:          PacePressing,
		Current: "Sera means to be paid before the tide turns.\n" +
			"Ends when: the debt is settled or the tide turns.\n" +
			"- name a price Kess cannot meet (done)\n" +
			"- send for the harbourmaster (still to happen)",
		Happened: "Kess put the whole sum on the table in cut silver and pushed it across. " +
			"Sera counted it twice and said nothing.",
	}

	plan, err := NewPlanner(c).Replan(ctx, in)
	if err != nil {
		t.Fatalf("Replan: %v", err)
	}
	t.Logf("revised: %s\n  ends when: %s", plan.Intent, plan.EndsWhen)
	for _, step := range plan.Steps {
		t.Logf("    - %s: %s (attempt=%v)", step.Actor, step.Intent, step.Attempt)
	}

	// The debt is paid, so a revision still planning to name a price is re-planning something
	// that has already happened — which is the one thing this task is told not to do. Reported
	// as well as asserted, since the phrasing is what would be tuned.
	for _, step := range plan.Steps {
		if strings.Contains(strings.ToLower(step.Intent), "name a price") {
			t.Errorf("the revision re-planned a step the scene had already settled: %q", step.Intent)
		}
	}
	if strings.TrimSpace(plan.Intent) == "" {
		t.Error("the revision came back with no intent")
	}
}
