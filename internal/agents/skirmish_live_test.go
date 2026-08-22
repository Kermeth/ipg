package agents

import (
	"context"
	"strings"
	"testing"
	"time"

	"ipg/internal/rules"
)

// The skirmish agent runs once per fight, so its cost is amortised over the whole engagement
// rather than paid every round — but it is still a wait the player sits through at the exact
// moment they have decided to do something, so it is worth measuring.
//
// Gated on IPG_KOBOLD_URL like every other live test, so the default run stays hermetic.
func TestLiveSkirmishLaysOutAFight(t *testing.T) {
	agent := NewSkirmish(liveClient(t))

	present := []SceneEntity{
		{ID: "chr_bandit", Name: "The bandit", Tags: []rules.Tag{{Slug: "armed", Label: "armed", Polarity: 1}}},
		{ID: "chr_archer", Name: "The archer"},
		{ID: "chr_marrin", Name: "Old Marrin"},
	}
	in := SkirmishInput{
		NarrativeLang:    "en",
		PlaceName:        "The Drowned Crow",
		PlaceDescription: "Low beams, a peat fire, and the harbour half a street away.",
		PlayerName:       "Kess",
		Present:          present,
		Recent: []Exchange{
			{Role: "narrator", Content: "The bandit kicks the table aside and comes at Kess with a knife. Behind him, the archer backs toward the door and draws."},
			{Role: "player", Content: "I get my sword up."},
		},
	}

	for i := 0; i < 3; i++ {
		start := time.Now()
		layout, err := agent.Layout(context.Background(), in)
		took := time.Since(start)
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		t.Logf("run %d in %s: zones=%v player=%d foes=%+v",
			i, took.Round(time.Millisecond), layout.Zones, layout.PlayerZone, layout.Foes)

		// The plan's estimate is ~6s once per fight. Asserted loosely: this is a ceiling
		// against a runaway answer, not a benchmark, and the machine under it varies.
		if took > 15*time.Second {
			t.Errorf("run %d took %s", i, took)
		}
		if len(layout.Zones) < 1 || len(layout.Zones) > 4 {
			t.Errorf("run %d: %d zones", i, len(layout.Zones))
		}
		if len(layout.Foes) == 0 {
			t.Errorf("run %d: nobody to fight", i)
		}
		// Everything it returns has to be somebody who was offered, and inside the board.
		for _, f := range layout.Foes {
			known := false
			for _, e := range present {
				if e.ID == f.ID {
					known = true
				}
			}
			if !known {
				t.Errorf("run %d: invented %q", i, f.ID)
			}
			if f.Zone < 0 || f.Zone >= len(layout.Zones) {
				t.Errorf("run %d: %s is in zone %d of %d", i, f.ID, f.Zone, len(layout.Zones))
			}
			if rules.NormalizeStance(string(f.Stance)) != f.Stance {
				t.Errorf("run %d: %s has stance %q", i, f.ID, f.Stance)
			}
		}
		// Reported, not asserted. Old Marrin is a bystander and a model that drags every
		// present character into the fight is a model whose prompt needs the "only the people
		// FIGHTING THE PLAYER" line strengthening — but one campaign's hermit may genuinely
		// swing a stool, so this is a signal rather than a failure.
		for _, f := range layout.Foes {
			if f.ID == "chr_marrin" {
				t.Logf("run %d: the bystander was pulled into the fight", i)
			}
		}
	}
}

// The grammar enumerates the stances, so an invalid one is unemittable rather than merely
// discouraged — and the enumeration comes from rules rather than being copied, so the two
// cannot drift into a stance the engine does not know.
func TestSkirmishGrammarEnumeratesTheStances(t *testing.T) {
	for _, s := range rules.ValidStances() {
		if !strings.Contains(SkirmishGrammar, `"`+string(s)+`"`) {
			t.Errorf("the grammar cannot emit %q", s)
		}
	}
	if strings.Contains(SkirmishGrammar, "ws ::=") {
		t.Error("the skirmish grammar has a whitespace rule")
	}
	// A backslash inside a character class is what makes KoboldCpp discard a grammar
	// silently, and then generation proceeds completely unconstrained.
	if strings.Contains(SkirmishGrammar, `\]`) {
		t.Error("the grammar has an escaped backslash in a character class")
	}
}
