package main

import (
	"testing"

	"ipg/internal/agents"
	"ipg/internal/store"
)

// An entity with nothing left to want has nothing to advance; ticking them would only
// invent busywork and spend a model call doing it.
func TestGoalIsOpen(t *testing.T) {
	for status, want := range map[string]bool{
		"":                  true, // unset defaults to active
		store.GoalActive:    true,
		store.GoalBlocked:   true, // blocked goals are exactly what a tick might unblock
		store.GoalAchieved:  false,
		store.GoalAbandoned: false,
	} {
		if got := goalIsOpen(status); got != want {
			t.Errorf("goalIsOpen(%q) = %v, want %v", status, got, want)
		}
	}
}

// A tick leaves untouched whatever it declined to fill, rather than blanking a goal the
// model simply had no opinion about.
func TestApplyGoalPreservesUnsetFields(t *testing.T) {
	goal, status, next := "Find leverage", store.GoalActive, "Question the caravan master"

	applyGoal(&goal, &status, &next, agents.TickResult{
		ShortTermGoal: "", GoalStatus: "", NextStep: "",
	})
	if goal != "Find leverage" || status != store.GoalActive || next != "Question the caravan master" {
		t.Fatalf("an empty tick changed state: %q %q %q", goal, status, next)
	}

	applyGoal(&goal, &status, &next, agents.TickResult{
		ShortTermGoal: "Buy the ledger", GoalStatus: store.GoalBlocked,
	})
	if goal != "Buy the ledger" || status != store.GoalBlocked {
		t.Errorf("update did not apply: %q %q", goal, status)
	}
	if next != "Question the caravan master" {
		t.Errorf("next step was blanked when the tick had no opinion: %q", next)
	}
}

func TestNamesExcept(t *testing.T) {
	got := namesExcept([]string{"Torvin", "Barkeep", "Warriors of Winda"}, "Torvin")
	if len(got) != 2 || got[0] != "Barkeep" {
		t.Fatalf("%v", got)
	}
	// Excluding a name that is not present changes nothing.
	if got := namesExcept([]string{"Torvin"}, "Nobody"); len(got) != 1 {
		t.Errorf("%v", got)
	}
}

// A pass must stay bounded: each tick is a model call on a sequential server.
func TestTickCapIsSane(t *testing.T) {
	if MaxTicksPerAdvance < 1 || MaxTicksPerAdvance > 8 {
		t.Fatalf("MaxTicksPerAdvance = %d", MaxTicksPerAdvance)
	}
}
