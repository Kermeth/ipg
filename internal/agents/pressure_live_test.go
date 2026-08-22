package agents

import (
	"context"
	"strings"
	"testing"
	"time"

	"ipg/internal/rules"
)

// The complaint this whole milestone answers: five turns of play where the world only ever
// reacted. Nobody wanted anything, so nothing pressed.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LivePressure -v
//
// Two runs of the same five inputs, identical but for the pressure block, and the counters
// are REPORTED rather than asserted for the same reason the card test reports its quote
// count: "did the beat push" is a judgement, and a regex that claimed to measure it would be
// measuring its own vocabulary. Read the log — that is the point of the test.
//
// One thing IS asserted, because it is unambiguous: a character the block says is standing
// there, wanting something, must appear in the prose at least once across five turns.
// Silence from someone with a stated goal in the room is the failure being fixed.
func TestLivePressureMakesTheWorldPush(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	base := NarratorInput{
		NarrativeLang: "en",
		Canon:         "- [premise] The guilds rule the capital, and the harbour rules the guilds.",
		Brief:         "A factor's clerk goes missing, and the ledger with him.",
		CharacterName: "Kess",
		Persona:       "A harbour fixer who owes the wrong people.",
		LongTermGoal:  "Get out from under the debt",
		Tags:          []rules.Tag{{Slug: "exhausted", Label: "exhausted", Polarity: -1}},
	}
	pressures := "Sera Vane — wants the ledger back, and is not getting it; " +
		"next: lean on the harbour clerk; distrusts Kess.\n" +
		"Torvin — wants his forge out of guild hands; is warm toward Kess."

	// Deliberately passive: each line gives the model an easy way to answer with description
	// and stop. A scene that pushes has to push here or nowhere.
	inputs := []string{
		"I lean on the rail and watch the water.",
		"I wait.",
		"I look over the boats tied up along the quay.",
		"I say nothing.",
		"I turn back towards the warehouses.",
	}

	run := func(name string, in NarratorInput) (named, questions int) {
		n := NewNarrator(c)
		for _, input := range inputs {
			in.PlayerInput = input
			var sb strings.Builder
			if err := n.Narrate(ctx, in, func(chunk string) error {
				sb.WriteString(chunk)
				return nil
			}); err != nil {
				t.Fatalf("%s: generating: %v", name, err)
			}
			out := strings.TrimSpace(sb.String())
			if out == "" {
				t.Fatalf("%s: the model returned nothing", name)
			}
			t.Logf("\n[%s] > %s\n%s", name, input, out)

			if Mentions(out, "Sera Vane") || Mentions(out, "Sera") || Mentions(out, "Torvin") {
				named++
			}
			// A beat that ends on something the player can answer usually ends in a question
			// or on someone else's unfinished action. The question mark is the half of that
			// which can be counted honestly.
			if strings.Contains(out, "?") {
				questions++
			}
			in.History = append(in.History,
				Exchange{Role: "player", Content: input},
				Exchange{Role: "narrator", Content: out})
		}
		return named, questions
	}

	withoutNamed, withoutQ := run("no pressure", base)

	withPressure := base
	withPressure.History = nil
	withPressure.Pressures = pressures
	withNamed, withQ := run("pressure", withPressure)

	t.Logf("people in the scene appeared:  without %d/%d, with %d/%d",
		withoutNamed, len(inputs), withNamed, len(inputs))
	t.Logf("beats ending on a question:    without %d/%d, with %d/%d",
		withoutQ, len(inputs), withQ, len(inputs))

	if withNamed == 0 {
		t.Errorf("two people stood in the scene wanting things and the Narrator mentioned "+
			"neither across %d turns", len(inputs))
	}
}
