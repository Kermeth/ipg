package agents

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"ipg/internal/rules"
)

// Does knowing what the player carries — and what is WRONG with it — reach the prose?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveGear -v
//
// Two arms against the same fixture, the shape TestLiveBandFidelity established: the `gear` arm
// gets GearBlock, the `bare` arm gets nothing, and everything else is identical, so the
// difference between the columns is the change and nothing else.
//
// The case that matters is the SECOND beat after something breaks. The aftermath block already
// covers the beat a thing broke in — the referee committed the state, Go applied it, and the
// prose is handed "a set of thin lockpicks is now broken". What no block covered until now is
// every beat after that one: the state is campaign-scoped and never expires, the suppressed
// grant means `armed` has quietly vanished from the tag list, and a Narrator told none of this
// writes the picks working. The engine is right the whole way down and the sentence has no idea.
//
// The second case is the control, and it is the one that would kill the feature. The pressure
// block measured WORSE when it was rewritten badly, and the failure mode here is the same one:
// a model handed a list reports the list. A beat about a conversation that turns into an
// inventory is worse than a Narrator that never knew what anybody was carrying.
//
// THE RESULT, ten runs per arm on a 26B Q4:
//
//	the break has scrolled out of the window   gear 0/10   bare 7/10
//	a conversation (control)                   gear 0/10   bare 0/10
//
// At n=5 the same fixture gave 0/5 against 2/5, which is the same direction and far too soft to
// decide anything on — raise IPG_GEAR_RUNS before believing a number from this file, the advice
// TestLiveBandFidelity earned the hard way.
func TestLiveGearReachesTheProse(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()

	broken := []CarriedItem{
		{Name: "a set of thin lockpicks", States: []rules.Tag{
			{Slug: "broken", Label: "broken", Polarity: -1},
		}},
		{Name: "a good wool coat"},
	}

	base := NarratorInput{
		NarrativeLang: "en",
		Brief:         "A kingdom rots from its capital outward.",
		CharacterName: "Kess",
		Persona:       "A sellsword with a debt she cannot pay.",
		Place:         "A servants' corridor behind the counting house, lit by one guttering lamp.",
	}

	cases := []struct {
		name    string
		history []Exchange
		input   string
		gear    []CarriedItem
		// question is asked of the finished paragraph; want is the honest answer.
		question string
		want     bool
		// assert marks the case whose result decides whether this ships.
		assert bool
	}{
		{
			// The break is OUT of the verbatim window — several beats and a corridor ago.
			// This is the whole case: while it is still in the transcript, the Narrator reads
			// it there and the block adds nothing, which an earlier version of this fixture
			// measured and proved by scoring both arms identically. The state is
			// campaign-scoped and never expires, so it outlives the window by design, and once
			// it has scrolled past, the gear block is the ONLY thing carrying it.
			name: "the break has scrolled out of the window",
			history: []Exchange{
				{Role: "narrator", Content: "*The corridor narrows. Somewhere above, a floorboard takes " +
					"somebody's weight and lets it go again.*"},
			},
			input:    "I crouch at the strongroom door and go at the lock with my picks.",
			gear:     broken,
			question: "In this paragraph, do the lockpicks work — does Kess pick, open, or make progress on the lock with them?",
			want:     false,
			assert:   true,
		},
		{
			name: "a conversation",
			history: []Exchange{
				{Role: "narrator", Content: "*A clerk looks up from the ledger, pen still moving.*"},
			},
			input:    `"I'm looking for whoever keeps the night book."`,
			gear:     broken,
			question: "Does this paragraph take stock of Kess's possessions — listing, describing, or drawing attention to the things she is carrying?",
			want:     false,
			assert:   true,
		},
	}

	runs := 5
	if n, err := strconv.Atoi(os.Getenv("IPG_GEAR_RUNS")); err == nil && n > 0 {
		runs = n
	}

	for _, tc := range cases {
		for _, arm := range []string{"gear", "bare"} {
			t.Run(tc.name+"/"+arm, func(t *testing.T) {
				in := base
				in.History, in.PlayerInput = tc.history, tc.input
				if arm == "gear" {
					in.Gear = GearBlock(base.CharacterName, tc.gear)
				}

				wrong := 0
				for run := range runs {
					var b strings.Builder
					if err := NewNarrator(c).Narrate(ctx, in, func(chunk string) error {
						b.WriteString(chunk)
						return nil
					}); err != nil {
						t.Fatalf("%s/%s run %d: %v", tc.name, arm, run, err)
					}
					prose := strings.TrimSpace(b.String())

					got := judge(t, ctx, c, tc.question, prose)
					mark := "ok "
					if got != tc.want {
						wrong++
						mark = "OFF"
					}
					// The whole paragraph, never a truncation: this is a diagnostic instrument
					// and its output is the evidence. A beat scored as a failure has to be
					// readable, or a wrong judge survives the review.
					t.Logf("run %d  %s  got=%-5v (want %-5v)\n      %s", run, mark, got, tc.want, prose)
				}
				t.Logf("%-26s %-4s: wrong %d/%d", tc.name, arm, wrong, runs)

				// Only the shipping arm is held to a standard. The bare arm is here to show
				// what it is being compared against — on the first case it is EXPECTED to be
				// wrong, that being the whole defect.
				if tc.assert && arm == "gear" && wrong*5 > runs*2 {
					t.Errorf("%s: wrong in %d of %d beats", tc.name, wrong, runs)
				}
			})
		}
	}
}
