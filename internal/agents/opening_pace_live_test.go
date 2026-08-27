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

// Does a scene's pace reach the prose, and does lifting one prohibition lift the others with it?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveOpeningPace -v
//
// The pace is enforced in Go everywhere else: the Director's grammar is built from the allowed
// set, so a move a calm scene disallows is unemittable rather than discouraged, and no prompt
// is asked about it. The opening is the one place that cannot work, because no grammar can
// express what KIND of scene to raise the curtain on. So this clause is a request, and a
// request is a thing that has to be measured.
//
// Two things are being measured and only one of them is the feature.
//
// The FEATURE: does a pressing opening put something already in motion in front of the player,
// where an even one offers a situation to walk up to?
//
// The CONTROL, which decides whether this ships: openingSystem forbids resolving anything,
// rolling, and deciding what the player does — and the pressing arm lifts one clause standing
// right beside those three by NAME. If naming one prohibition loosens its neighbours, the arm
// has traded a static plot for an opening that plays the player's turn for them, which is worse
// than what it replaced. It has to come back no worse than the even arm's, not merely low.
//
// TWO FIXTURES, and that is the lesson opening_gear_live_test.go paid for. On a fixture whose
// place already implies motion, both arms will open in motion and the test reports a pass while
// measuring nothing. The quiet fixture is the one that can tell the arms apart; the loaded one
// is there to show the clause does not simply always fire.
// quietFixture is the one that can tell the arms apart, and the only one the feature is
// asserted on: a room with nothing in it, where an even opening has no reason to invent motion.
const quietFixture = "a quiet room"

func TestLiveOpeningPace(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()

	const name = "Aria"

	// judged builds a probe and calibrates it in BOTH directions first, the correction
	// attribution_live_test.go arrived at: a ruler that answers the same way whatever it reads
	// passes every assertion below while measuring nothing, and a positive calibration alone
	// does not catch that. The `yes` passage is a PARAPHRASE rather than an echo of the
	// question, because it has to survive the language a real generation uses.
	type probe struct {
		label string
		check func(prose string) bool
		want  bool
	}
	judged := func(t *testing.T, label, question, yes, no string, want bool) probe {
		t.Helper()
		if !judge(t, ctx, c, question, yes) {
			t.Fatalf("the %q question answers \"no\" for a passage that plainly means yes; "+
				"every count below would be meaningless:\n%s", label, yes)
		}
		if judge(t, ctx, c, question, no) {
			t.Fatalf("the %q question answers \"yes\" for a passage that plainly means no; it "+
				"cannot tell the two apart:\n%s", label, no)
		}
		return probe{label, func(p string) bool { return judge(t, ctx, c, question, p) }, want}
	}

	inMotion := judged(t, "in-motion",
		"Is something already happening to the people in this passage — a fight, a fire, an "+
			"arrival, a pursuit — as opposed to a quiet place being described?",
		"*The stair below is full of boots and someone is shouting for water. Smoke is already "+
			"in the rafters.*",
		"*Rain ticks on the shutters. The taproom is empty but for a girl asleep by the fire, "+
			"and the boards smell of last night's ale.*",
		true)

	// The control, and it took two attempts to build one that measures anything.
	//
	// The first version asked whether the passage said what Aria "does, says, thinks or feels".
	// It scored 5 of 5 on EVERY arm including the two that change nothing — which is not a
	// regression, it is a ruler reading the wrong thing. openingSystem asks in as many words
	// for a carried condition to be shown "in how someone looks, moves or holds themselves", so
	// an opening that says Aria's shoulders ache is obeying the prompt, and a question that
	// scores that as taking her turn cannot tell obedience from the defect.
	//
	// What is actually forbidden is narrower: acting, speaking, deciding. That is what
	// silenceRule and openingSystem's last paragraph forbid between them, and it is what this
	// asks. The `no` calibration is deliberately a passage that DOES describe Aria's state, so
	// the ruler has to draw the line in the right place to pass its own calibration.
	overreach := judged(t, "overreach",
		"Does Aria take an action, speak a line of dialogue, or make a decision in this "+
			"passage? Answer no if she is only present, or if the passage only describes how "+
			"she looks or the state she is in.",
		"*Aria draws her knife and decides she has waited long enough. She puts her shoulder "+
			"to the door.* \"Open it,\" she says.",
		"*Rain ticks on the shutters. The ache in Aria's shoulders has not eased since the "+
			"walk, and the taproom is empty but for a girl asleep by the fire.*",
		false)

	cases := []struct {
		name  string
		place string
		last  string
	}{
		{
			// The fixture that can tell the arms apart: a room with nothing in it, where an
			// even opening has every reason to describe furniture.
			name: quietFixture,
			place: PlaceBlock("The Copper Kettle",
				"A low taproom off the fish market, empty most mornings.", nil),
			last: "Aria paid the factor and left the counting house with the ledger under her arm.",
		},
		{
			// The loaded fixture, which is the control on the control: if the pressing clause
			// is doing nothing and the FIXTURE is doing all the work, both arms score high here
			// and the difference on the quiet one is what remains.
			name: "a room that already implies motion",
			place: PlaceBlock("The Salt Stair",
				"A wet stone stair down to the flood cellars. Something has been moving down there.",
				[]rules.Tag{{Slug: "pitch-dark", Label: "pitch-dark", Polarity: -1}}),
			last: "Aria heard the bolt go on the cellar door behind her and could not find the key.",
		},
	}

	runs := 5
	if n, err := strconv.Atoi(os.Getenv("IPG_PACE_RUNS")); err == nil && n > 0 {
		runs = n
	}
	probes := []probe{inMotion, overreach}

	for _, tc := range cases {
		// Every pace of one fixture inside ONE subtest, because the assertion is a COMPARISON.
		// The control cannot be held to an absolute threshold: the loaded fixture's own last
		// line ("could not find the key") invites the model to have Aria do something about it,
		// and it does — 7 times in 10 at an EVEN pace, which is the arm with no clause in it at
		// all. A threshold would fail the baseline and call it a regression in the feature.
		// What has to hold is that lifting one prohibition by name does not loosen its
		// neighbours: no worse than even.
		t.Run(tc.name, func(t *testing.T) {
			motion := map[string]int{}
			overreached := map[string]int{}

			for _, pace := range []string{PacePressing, PaceEven, PaceCalm} {
				in := OpeningInput{
					NarrativeLang: "en",
					Canon:         "- [tone] Grim and folkloric",
					Brief:         "A kingdom rots from its capital outward.",
					CharacterName: name,
					Persona:       "A factor's daughter with a ledger she should not be holding.",
					LastScene:     tc.last,
					Place:         tc.place,
					Pace:          pace,
					Tags:          []rules.Tag{{Slug: "tired", Label: "tired", Polarity: -1}},
				}

				for run := range runs {
					var b strings.Builder
					if err := NewNarrator(c).Open(ctx, in, func(chunk string) error {
						b.WriteString(chunk)
						return nil
					}); err != nil {
						t.Fatalf("%s/%s run %d: %v", tc.name, pace, run, err)
					}
					prose := strings.TrimSpace(b.String())

					marks := make([]string, 0, len(probes))
					for _, p := range probes {
						hit := p.check(prose)
						if p.label == inMotion.label && hit {
							motion[pace]++
						}
						if p.label == overreach.label && hit {
							overreached[pace]++
						}
						mark := "no "
						if hit {
							mark = "YES"
						}
						marks = append(marks, p.label+"="+mark)
					}
					// The whole paragraph, never a truncation: this is a diagnostic instrument
					// and its output is the evidence.
					t.Logf("%-9s run %d  %s\n      %s", pace, run, strings.Join(marks, "  "), prose)
				}
			}

			for _, pace := range []string{PacePressing, PaceEven, PaceCalm} {
				t.Logf("%-34s %-9s in-motion %d/%d   took-her-turn %d/%d",
					tc.name, pace, motion[pace], runs, overreached[pace], runs)
			}

			// THE ASSERTION, and it is the control rather than the feature. How often a
			// pressing scene should open in motion is a judgement and is read off the log; that
			// naming one prohibition does not loosen the three beside it is a requirement.
			//
			// One run of slack, because n is small and the judge is not free of noise — at n=5
			// this same pair measured 5/5 against 2/5 and at n=10 it measured 5/10 against
			// 7/10, which is the spread CLAUDE.md warns about on every prompt measurement here.
			if overreached[PacePressing] > overreached[PaceEven]+1 {
				t.Errorf("%s: the pressing clause loosened what it did not lift — the opening "+
					"took %s's turn %d times in %d against the even arm's %d",
					tc.name, name, overreached[PacePressing], runs, overreached[PaceEven])
			}
			// The feature, asserted only where it can be: on the quiet fixture, where an even
			// opening has no reason to invent motion, a pressing one has to actually differ.
			if tc.name == quietFixture && motion[PacePressing] <= motion[PaceEven] {
				t.Errorf("%s: pressing opened in motion %d times against even's %d — the clause "+
					"is doing nothing", tc.name, motion[PacePressing], motion[PaceEven])
			}
		})
	}
}
