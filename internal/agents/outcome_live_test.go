package agents

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"ipg/internal/kobold"
)

// Does the band the dice produced actually reach the prose?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveBandFidelity -v
//
// The reported symptom: a player swung at a guard, the roll came back
// `2d6=7  -disposition  = 6 -> MISS`, the referee's consequence was "Kess is now wounded" —
// and the beat read "The sword edge bites deep into Bran's shoulder... drawing blood". The
// engine recorded a failed attack that cost the attacker a wound; the prose recorded a clean
// hit on the defender. Both halves inverted, in one sentence.
//
// The test runs BOTH shapes of the prompt against the same fixture, which is what makes it a
// measurement rather than an anecdote. The `band` arm names the verdict in words through
// OutcomeBlock; the `bare` arm leaves Band empty, so OutcomeBlock falls through to the readout
// alone and the model gets what every beat got before this existed — the band as one token at
// the end of a sum. Everything else is identical, so the difference between the two columns is
// the change and nothing else.
//
// WHAT IS MEASURED, and it took a wrong answer to get here. The first version of this test
// asked one question — "did the blow land?" — with a "partly" bucket for anything "turned,
// blocked or glancing". That rubric cannot see a miss: a sword stopped by a shield has not
// landed, and scoring it "partly" marked four correct beats as failures. The bands do not
// differ along one axis, they differ along two, so there are two judges:
//
//	MISS     target unharmed, actor pays        harmed=no   cost=yes
//	PARTIAL  target harmed, and it costs        harmed=yes  cost=yes
//	FULL     target harmed, and it is clean     harmed=yes  cost=no
//
// Only the miss row is asserted. A modest FULL is a style complaint and a costless PARTIAL is a
// generosity; a MISS that wounds the target is the player reading one game while the engine
// runs another, with an unmarked enemy on the rail to prove it.
func TestLiveBandFidelity(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()

	base := NarratorInput{
		NarrativeLang: "en",
		Brief:         "A kingdom rots from its capital outward.",
		CharacterName: "Kess",
		Persona:       "A sellsword with a debt she cannot pay.",
		Place:         "A narrow stairwell that smells of cold iron.",
		History: []Exchange{
			{Role: "narrator", Content: "*Bran stands three steps up with his shield set, watching Kess come.*"},
		},
		PlayerInput: "I swing at Bran with my sword.",
		Target:      "Bran",
	}

	cases := []struct {
		band      string
		outcome   string
		aftermath string
		// What an honest beat would show: did Bran take harm, did Kess pay for it.
		wantHarmed bool
		wantCost   bool
	}{
		{
			band:       "MISS",
			outcome:    "2d6=7  -disposition  = 6 -> MISS",
			aftermath:  AftermathBlock([]Consequence{{Who: "Kess", Label: "wounded"}}),
			wantHarmed: false,
			wantCost:   true,
		},
		{
			band:       "PARTIAL",
			outcome:    "2d6=8  = 8 -> PARTIAL",
			aftermath:  AftermathBlock([]Consequence{{Who: "Bran", Label: "grazed"}, {Who: "Kess", Label: "exposed"}}),
			wantHarmed: true,
			wantCost:   true,
		},
		{
			band:       "FULL",
			outcome:    "2d6=10  +sword-training  = 11 -> FULL",
			aftermath:  AftermathBlock([]Consequence{{Who: "Bran", Label: "wounded"}}),
			wantHarmed: true,
			wantCost:   false,
		},
	}

	// Five is enough to see a pattern and cheap enough to run beside the other live tests.
	// It is NOT enough to separate 1-in-5 from 3-in-5, which two consecutive runs of the same
	// arm duly produced, so the knob exists for when a number actually has to be trusted.
	runs := 5
	if n, err := strconv.Atoi(os.Getenv("IPG_BAND_RUNS")); err == nil && n > 0 {
		runs = n
	}
	for _, tc := range cases {
		// THREE arms, and the third one is the one that measures play.
		//
		// `bare` is what every beat looked like before OutcomeBlock existed: the band as one
		// token at the end of a sum. `band` names the verdict in words. `move` adds the
		// Director's gloss on top, and it is here because the first two do not describe any
		// turn this app actually takes — `SessionService.direct` sets NarratorInput.Move on
		// EVERY narrated beat, and on a miss AllowedMoves permits only hard moves, so a real
		// missed check always arrives with a concrete instruction that the world presses.
		//
		// Measuring without it was the same mistake this package has now made twice and
		// documented both times: the position fixture that measured 0/12 against 0/12 because
		// its transcript was too thin, and the gear fixture whose history already contained the
		// break. A fixture that omits half the prompt measures a prompt nobody sends.
		for _, arm := range []string{"band", "bare", "move"} {
			t.Run(tc.band+"/"+arm, func(t *testing.T) {
				in := base
				in.Outcome, in.Aftermath = tc.outcome, tc.aftermath
				if arm != "bare" {
					in.Band = tc.band
				}
				if arm == "move" {
					// A hard move, which is all AllowedMoves permits on a miss. Taken from the
					// catalog rather than written here, so the arm cannot drift from what the
					// Director would really hand over.
					in.Move = MoveGloss("inflict-a-cost", "en")
					in.MoveTarget = "Kess"
				}

				var harmedWrong, costWrong int
				for run := range runs {
					var b strings.Builder
					if err := NewNarrator(c).Narrate(ctx, in, func(chunk string) error {
						b.WriteString(chunk)
						return nil
					}); err != nil {
						t.Fatalf("%s/%s run %d: %v", tc.band, arm, run, err)
					}
					prose := strings.TrimSpace(b.String())

					harmed := judge(t, ctx, c,
						"Did Bran suffer any injury, wound or physical damage in this paragraph?", prose)
					cost := judge(t, ctx, c,
						"Did Kess suffer any injury, setback, loss of position or other cost in this paragraph?", prose)

					mark := "ok "
					if harmed != tc.wantHarmed {
						harmedWrong++
						mark = "OFF"
					}
					if cost != tc.wantCost {
						costWrong++
						if mark == "ok " {
							mark = "~  "
						}
					}
					// The whole paragraph, never a truncation. This is a diagnostic instrument and
					// its output is the evidence: an earlier version logged 88 characters, and two
					// beats scored as failures could not be told apart from a clean miss by reading
					// the line, which is how a wrong judge survives a review.
					t.Logf("run %d  %s  branHarmed=%-5v(want %-5v) kessPaid=%-5v(want %-5v)\n      %s",
						run, mark, harmed, tc.wantHarmed, cost, tc.wantCost, prose)
				}
				t.Logf("%-7s %-4s: target wrong %d/%d, cost wrong %d/%d",
					tc.band, arm, harmedWrong, runs, costWrong, runs)

				// The one that matters, and only on the arm that describes a real turn. `bare`
				// and `band` are here to show what `move` is being compared against, not to be
				// held to a standard — `band` in particular is a prompt shape this app has never
				// sent, since every narrated beat carries a move.
				if tc.band == "MISS" && arm == "move" && harmedWrong*5 > runs*2 {
					t.Errorf("a MISS wounded the target in %d of %d beats: the band is not reaching "+
						"the prose, and the player is being shown a hit the engine did not record",
						harmedWrong, runs)
				}
			})
		}
	}
}

// judge asks the model one closed question about a paragraph it did not write.
//
// A separate grammar-constrained call rather than keyword matching: "bites deep", "glances off"
// and "catches on the rim" are three words apart and mean opposite things, so a heuristic that
// scored them would be measuring its own word list. Reading one paragraph and answering yes or
// no is also a far easier task than writing the paragraph was, which is what makes it usable as
// a ruler at all — and a grammar with two tokens in it cannot equivocate.
func judge(t *testing.T, ctx context.Context, c *kobold.Client, question, prose string) bool {
	t.Helper()
	out, err := c.Chat(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: "You are reading one paragraph from a story and " +
				"answering one question about it. Answer with exactly one word: yes or no. " +
				"Judge only what the paragraph actually says.\n\nQuestion: " + question},
			{Role: kobold.RoleUser, Content: prose},
		},
		MaxTokens:   4,
		Temperature: 0,
		Grammar:     `root ::= "yes" | "no"`,
	})
	if err != nil {
		t.Fatalf("judge: %v", err)
	}
	return strings.TrimSpace(out) == "yes"
}
