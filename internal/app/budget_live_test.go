package app

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"ipg/internal/agents"
	"ipg/internal/canon"
	"ipg/internal/kobold"
	"ipg/internal/memory"
	"ipg/internal/rules"
)

// Does the prompt this app builds actually fit the window the server reports?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/app/ -run LivePromptBudget -v
//
// This is the standing entry under CLAUDE.md's Known and unfixed, made into a test. CanonBudget
// (600), memory.DefaultBudget (700) and HistoryTurns (40) are compile-time constants chosen
// against a server that reported 12288, and nothing has ever read Info.MaxContext or added the
// pieces up. The arithmetic on HistoryTurns is careful and honest and says outright that it is a
// snapshot rather than a check. This is the check.
//
// It measures with the LOADED MODEL'S OWN TOKENISER (/api/extra/tokencount), because the whole
// point is to find out whether canon.Estimate's 3.5-chars-a-token guess is safe. It also reports
// the true ratio, which is the number that says how much of every budget the estimate is leaving
// on the table.
//
// The fixture is the worst case rather than the mean: every block at its budget, and
// HistoryTurns rows at the measured p90 of 93 tokens rather than the mean of 58. A prompt
// budget that only holds for an average scene is not a budget.
func TestLivePromptBudget(t *testing.T) {
	url := os.Getenv("IPG_KOBOLD_URL")
	if url == "" {
		t.Skip("set IPG_KOBOLD_URL to run")
	}
	c, err := kobold.New(url)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	info, err := c.Health(ctx)
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	if info.MaxContext <= 0 {
		t.Fatalf("server reported maxContext %d", info.MaxContext)
	}
	t.Logf("server: model=%s maxContext=%d", info.Model, info.MaxContext)

	count := func(text string) int {
		n, err := c.TokenCount(ctx, text)
		if err != nil {
			t.Fatalf("tokencount: %v", err)
		}
		return n
	}
	joined := func(msgs []kobold.Message) string {
		parts := make([]string, 0, len(msgs))
		for _, m := range msgs {
			parts = append(parts, m.Content)
		}
		return strings.Join(parts, "\n\n")
	}

	// A turn at the measured p90. Padding with prose rather than filler so the tokeniser sees
	// the kind of text it will actually meet.
	turn := "The lamplight swings across the boards and the rain finds the gap under the door " +
		"again, and somewhere below a shutter is banging in a way that nobody has gone down to " +
		"see about, which is how this house has always dealt with anything it would rather not."
	history := make([]agents.Exchange, 0, HistoryTurns)
	for i := range HistoryTurns {
		role := "narrator"
		if i%2 == 0 {
			role = "player"
		}
		history = append(history, agents.Exchange{Role: role, Content: turn})
	}

	narratorIn := agents.NarratorInput{
		NarrativeLang: "en",
		Canon:         filler(CanonBudget),
		Brief:         "A kingdom rots from its capital outward.",
		StorySoFar:    filler(200),
		CharacterName: "Kess",
		Persona:       "A sellsword with a debt she cannot pay.",
		CardBlock:     filler(memory.CardBudget),
		LongTermGoal:  "Clear the debt before it clears her.",
		Objectives:    filler(120),
		Tags: []rules.Tag{
			{Slug: "sword-training", Label: "sword-training", Polarity: 1},
			{Slug: "tired", Label: "tired", Polarity: -1},
		},
		Gear:        agents.GearBlock("Kess", []agents.CarriedItem{{Name: "a plain sword"}}),
		Pressures:   filler(160),
		Place:       filler(80),
		History:     history,
		PlayerInput: "I swing at Bran with my sword.",
		Target:      "Bran",
		Band:        "MISS",
		Outcome:     "2d6=7  -tired  = 6 -> MISS",
		Aftermath:   agents.AftermathBlock([]agents.Consequence{{Who: "Kess", Label: "exposed"}}),
		Move:        "show a sign of an approaching threat",
	}

	npcIn := agents.NPCInput{
		NarrativeLang: "en",
		Canon:         narratorIn.Canon,
		Digest:        filler(memory.DefaultBudget),
		Name:          "Bran",
		PlayerName:    "Kess",
		Gear:          agents.WornBlock("Bran", []agents.CarriedItem{{Name: "a leather jack"}}),
		Happening:     filler(120),
		Beat:          "offer what is wanted and name what it costs",
		History:       history,
		PlayerInput:   narratorIn.PlayerInput,
	}

	// The reply cap has to come out of the window too: a prompt that fits exactly leaves the
	// model no room to answer, which is the same failure as not fitting.
	n := agents.NewNarrator(c)
	npc := agents.NewNPC(c)

	for _, probe := range []struct {
		name  string
		text  string
		reply int
	}{
		{"narrator", joined(n.PromptMessages(narratorIn)), n.MaxTokens},
		{"npc", joined(npc.PromptMessages(npcIn)), npc.MaxTokens},
	} {
		tokens := count(probe.text)
		total := tokens + probe.reply
		headroom := info.MaxContext - total
		t.Logf("%-8s prompt=%d + reply=%d = %d against maxContext=%d, headroom=%d (%.0f%% used)",
			probe.name, tokens, probe.reply, total, info.MaxContext,
			headroom, 100*float64(total)/float64(info.MaxContext))
		if headroom < 0 {
			t.Errorf("the %s prompt does not fit: %d tokens plus a %d-token reply against a "+
				"%d-token window. Something has grown past what HistoryTurns was sized for",
				probe.name, tokens, probe.reply, info.MaxContext)
		}

		// What the estimator would have said about the same text. It is used on every play
		// path, so how far it errs is how much of every budget is going unused.
		est, _ := canon.Estimate(probe.text)
		t.Logf("%-8s canon.Estimate=%d against real %d (%.2f chars/token real, estimator assumes 3.50)",
			probe.name, est, tokens, float64(len(probe.text))/float64(tokens))
		if est < tokens {
			t.Errorf("canon.Estimate UNDER-counted the %s prompt (%d < %d): budgets built on it "+
				"can now overrun without anything noticing", probe.name, est, tokens)
		}
	}
}

// filler is roughly n tokens of ordinary prose, for measuring a block at its budget.
func filler(tokens int) string {
	const unit = "the road is long and the rain has not let up since the bridge " // ~14 tokens
	return strings.TrimSpace(strings.Repeat(unit, tokens/14+1))
}
