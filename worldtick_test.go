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

// Bare names are ambiguous: given "Torvin" beside a next step mentioning "the caravan
// master", a real model merged the two into "the caravan master, Torvin".
func TestDescribeKeepsEntitiesDistinct(t *testing.T) {
	if got := describe("Torvin", "A greying smith who lost his forge"); got != "Torvin (A greying smith who lost his forge)" {
		t.Errorf("describe: %q", got)
	}
	// Nothing to say means just the name, not an empty bracket.
	if got := describe("Torvin", "   "); got != "Torvin" {
		t.Errorf("empty detail: %q", got)
	}
	// A faction says so even when no ideology was written for it.
	if got := describe("Warriors of Winda", "a faction"); got != "Warriors of Winda (a faction)" {
		t.Errorf("faction without ideology: %q", got)
	}
	// A long persona is trimmed rather than crowding the prompt.
	long := describe("Torvin", string(make([]rune, 200)))
	if len([]rune(long)) > 110 {
		t.Errorf("description not trimmed: %d runes", len([]rune(long)))
	}
}

func TestNamesExceptMatchesDescribedEntities(t *testing.T) {
	all := []string{
		"Torvin (A greying smith)",
		"Barkeep (A tired publican)",
		"Warriors of Winda (a faction — sworn to a sorceress)",
	}
	got := namesExcept(all, "Torvin")
	if len(got) != 2 {
		t.Fatalf("expected the described Torvin to be excluded, got %v", got)
	}
	for _, g := range got {
		if nameOf(g) == "Torvin" {
			t.Errorf("Torvin survived exclusion: %q", g)
		}
	}
	if nameOf("Plain Name") != "Plain Name" {
		t.Error("a name with no description should pass through")
	}
}
