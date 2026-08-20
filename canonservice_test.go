package main

import (
	"strings"
	"testing"

	"ipg/internal/canon"
	"ipg/internal/store"
)

func TestEntriesForExcludesInactiveRules(t *testing.T) {
	rules := []store.WorldRule{
		{Kind: store.KindLaw, Text: "Magic is chaotic", Weight: 5, Active: true},
		{Kind: store.KindPremise, Text: "The apocalypse was averted", Weight: 5, Active: false},
	}

	got := entriesFor(rules, nil)
	if len(got) != 1 {
		t.Fatalf("got %d entries, want only the active rule", len(got))
	}
	if got[0].Text != "Magic is chaotic" {
		t.Errorf("wrong entry survived: %+v", got[0])
	}
}

// Switching a rule off must remove it from the prompt as well as from the engine, or the
// model keeps narrating a world the dice no longer enforce.
func TestDeactivatedRuleLeavesThePrompt(t *testing.T) {
	rule := store.WorldRule{Kind: store.KindLaw, Text: "Magic is chaotic", Weight: 5, Active: true}

	on, _ := canon.Build(entriesFor([]store.WorldRule{rule}, nil), 500, canon.Estimate)
	if !strings.Contains(on.Text, "Magic is chaotic") {
		t.Fatalf("active rule missing from the block: %q", on.Text)
	}

	rule.Active = false
	off, _ := canon.Build(entriesFor([]store.WorldRule{rule}, nil), 500, canon.Estimate)
	if strings.Contains(off.Text, "Magic is chaotic") {
		t.Errorf("deactivated rule still in the block: %q", off.Text)
	}
}

// A tenet must reach the prompt carrying its faction, so the model can tell whose code it is.
func TestEntriesForAttributesTenets(t *testing.T) {
	factions := []store.Faction{{
		Name: "Warriors of Winda",
		Tenets: []store.Tenet{
			{Text: "Never leave a comrade behind", Weight: 5},
			{Text: "Speak Winda's name before battle", Weight: 2},
		},
	}}

	got := entriesFor(nil, factions)
	if len(got) != 2 {
		t.Fatalf("got %d entries", len(got))
	}
	for _, e := range got {
		if e.Source != "Warriors of Winda" {
			t.Errorf("tenet lost its faction: %+v", e)
		}
		if e.Kind != "tenet" {
			t.Errorf("kind %q", e.Kind)
		}
	}

	block, _ := canon.Build(got, 500, canon.Estimate)
	if !strings.Contains(block.Text, "Warriors of Winda") {
		t.Errorf("faction name absent from the block: %q", block.Text)
	}
}

// Rules and tenets compete for the same budget by weight, regardless of which they are.
func TestRulesAndTenetsShareOneBudget(t *testing.T) {
	rules := []store.WorldRule{
		{Kind: store.KindLaw, Text: "heavy rule", Weight: 5, Active: true},
		{Kind: store.KindTone, Text: "light rule", Weight: 1, Active: true},
	}
	factions := []store.Faction{{
		Name:   "Winda",
		Tenets: []store.Tenet{{Text: "heavy tenet", Weight: 5}},
	}}

	entries := entriesFor(rules, factions)
	if len(entries) != 3 {
		t.Fatalf("got %d entries", len(entries))
	}

	// A budget big enough for two entries must keep both weight-5 items and drop the
	// weight-1 rule, proving weight beats category.
	block, err := canon.Build(entries, 12, func(s string) (int, error) {
		return len(strings.Fields(s)), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(block.Text, "light rule") {
		t.Errorf("the lightest entry survived: %q", block.Text)
	}
	if !strings.Contains(block.Text, "heavy rule") || !strings.Contains(block.Text, "heavy tenet") {
		t.Errorf("a heavy entry was dropped: %q", block.Text)
	}
}

func TestCanonBudgetIsPositive(t *testing.T) {
	// A zero or negative budget would silently discard all canon.
	if CanonBudget <= 0 {
		t.Fatalf("CanonBudget = %d", CanonBudget)
	}
}
