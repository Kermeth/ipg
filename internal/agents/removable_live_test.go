package agents

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"ipg/internal/kobold"
)

// Does enumerating the removable slugs cost the referee anything it was doing before?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveRemovableArm -v
//
// Restricting `remove` to slugs that actually have a row makes a no-op unemittable, which is
// the point. But it splits `op` into two alternatives, and this codebase has a measured finding
// about exactly that shape: straight after `[` the cheapest continuation is `]`, and a grammar
// offering a choice at an array boundary can bias a small model into answering nothing at all.
// The plot checker and the loremaster's RULES pass both carry a whitespace rule for that reason.
//
// So the thing at risk is not removal, it is ADDITION: whether the referee still fills the bands
// on an ordinary attack. Two arms over one input, the frozen single-arm grammar against the
// split one, counting how often the miss/partial/full bands come back populated at all.
func TestLiveRemovableArm(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()

	in := SkillCheckInput{
		NarrativeLang: "en",
		ActorName:     "Kess",
		ActorID:       "chr_pc",
		ActorTags:     nil,
		Scene:         []SceneEntity{{ID: "t1", Name: "Bandit"}},
		Vocabulary:    []string{"wounded", "grazed", "exposed", "cornered", "off-balance"},
		PlayerInput:   "I swing my sword at the bandit.",
	}

	runs := 10
	if n, err := strconv.Atoi(os.Getenv("IPG_REMOVABLE_RUNS")); err == nil && n > 0 {
		runs = n
	}

	arms := map[string]string{
		"single": frozenSingleOpGrammar(),
		"split":  buildSkillCheckGrammar(nil, []string{"tired", "wounded"}, false),
	}
	empty := map[string]int{}

	for _, arm := range []string{"single", "split"} {
		t.Run(arm, func(t *testing.T) {
			for run := range runs {
				out, err := c.Chat(ctx, kobold.ChatRequest{
					Messages: []kobold.Message{
						{Role: kobold.RoleSystem, Content: (&SkillCheck{}).systemPrompt(in)},
						{Role: kobold.RoleUser, Content: in.PlayerInput},
					},
					MaxTokens: 400,
					Grammar:   arms[arm],
					// The shipping temperature, so this measures the shipping conditions.
					Temperature: 0.3,
				})
				if err != nil {
					t.Fatalf("%s run %d: %v", arm, run, err)
				}
				var got struct {
					OnMiss    []json.RawMessage `json:"on_miss"`
					OnPartial []json.RawMessage `json:"on_partial"`
					OnFull    []json.RawMessage `json:"on_full"`
				}
				if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &got); err != nil {
					t.Logf("%s run %d UNPARSEABLE: %s", arm, run, out)
					empty[arm]++
					continue
				}
				n := len(got.OnMiss) + len(got.OnPartial) + len(got.OnFull)
				if n == 0 {
					empty[arm]++
				}
				t.Logf("%s run %d: %d ops across the three bands", arm, run, n)
			}
			t.Logf("%-6s: %d of %d answers had NO consequence on any band", arm, empty[arm], runs)
		})
	}

	t.Logf("REMOVABLE ARM: single %d/%d empty, split %d/%d empty",
		empty["single"], runs, empty["split"], runs)
	if empty["split"] > empty["single"] {
		t.Errorf("the split op rule made the referee answer nothing more often (%d vs %d of %d): "+
			"this is the array-boundary bias, and the remove arm is not worth it",
			empty["split"], empty["single"], runs)
	}
}

// frozenSingleOpGrammar is the pre-change op rule: one alternative, an open slug class on both
// kinds. Frozen here rather than called, so the two arms differ by the thing under test.
func frozenSingleOpGrammar() string {
	g := buildSkillCheckGrammar(nil, nil, false)
	return strings.Replace(g,
		`op    ::= addop
addop ::= "{\"op\":\"add\",\"owner\":" owner ",\"slug\":" slug ",\"polarity\":" pol "}"`,
		`op    ::= "{\"op\":" opkind ",\"owner\":" owner ",\"slug\":" slug ",\"polarity\":" pol "}"
opkind ::= "\"add\"" | "\"remove\""`, 1)
}
