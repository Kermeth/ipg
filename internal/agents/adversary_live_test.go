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

// The adversary agent against a real model.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveAdversary -v
//
// Three things are asserted and two are reported.
//
// ASSERTED. Every body has at least one way in, which is the whole reason this agent exists —
// a target's tags invert, so a thing carrying nothing but strengths gets strictly harder to
// touch with each one, which is an ending rather than an opponent. The weakness names one of
// its own negative traits, so a vulnerability the engine cannot see is impossible. And it
// finishes inside a ceiling worth paying on a scene close, which already measures ~18s.
//
// REPORTED. The persona and the "how", because whether a monster is a GOOD one is a judgement
// no assertion can make — read the log. And the wall time per run, since this rides a close the
// player is already waiting through and the number is what decides whether that stays true.
//
// The three fixtures are chosen to be different SHAPES of threat rather than three monsters: a
// creature, a person, and something that is not alive at all. The last is the one worth
// watching — a rising flood has no fears and no relationships, which is exactly why this is its
// own agent rather than the character composer with a different prompt.
func TestLiveAdversaryAlwaysLeavesAWayIn(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	a := NewAdversarist(c)
	fixtures := []struct{ name, detail string }{
		{
			"the Serpent Lord",
			"It has been taking the delta villages one by one, and the river people have stopped naming it.",
		},
		{
			"Warden Ostrek",
			"He has the harbour writ and forty men, and he intends to hang somebody for the fire.",
		},
		{
			"the Rising Flood",
			"The winter melt is three weeks early and the lower levels are already gone.",
		},
	}

	// Raise it before believing any number out of this file. At n=2 the difference between a
	// good vocabulary and a lucky one is invisible, which is what TestLiveBandFidelity learned
	// the hard way — IPG_GEAR_RUNS and IPG_BAND_RUNS are the precedent.
	runs := 2
	if n, err := strconv.Atoi(os.Getenv("IPG_ADVERSARY_RUNS")); err == nil && n > 0 {
		runs = n
	}
	for _, f := range fixtures {
		for run := range runs {
			start := time.Now()
			body, err := a.Embody(ctx, AdversaryInput{
				NarrativeLang: "en",
				Name:          f.name,
				Detail:        f.detail,
				Canon:         "- [tone] Iron-age river delta. No magic anyone has ever verified.",
				PlayerName:    "Kess",
				Vocabulary:    rules.TraitSlugs(),
			})
			took := time.Since(start)
			if err != nil {
				t.Errorf("%s run %d: %v", f.name, run, err)
				continue
			}

			var strengths, waysIn []string
			for _, tr := range body.Traits {
				if tr.Polarity > 0 {
					strengths = append(strengths, tr.Slug)
					continue
				}
				waysIn = append(waysIn, tr.Slug)
			}

			t.Logf("%s run %d in %v\n  persona: %s\n  hard: %s\n  ways in: %s (key: %s)\n  how: %s",
				f.name, run, took.Round(time.Millisecond), body.Persona,
				strings.Join(strengths, ", "), strings.Join(waysIn, ", "),
				body.Weakness, body.How)
			if len(body.Rejected) > 0 {
				t.Logf("  rejected: %v", body.Rejected)
			}

			if len(waysIn) == 0 {
				t.Errorf("%s run %d: no way in — parseAdversary should have refused this", f.name, run)
			}
			if !isWeakness(body.Traits, body.Weakness) {
				t.Errorf("%s run %d: weakness %q names no negative trait it proposed",
					f.name, run, body.Weakness)
			}
			if strings.TrimSpace(body.Persona) == "" {
				t.Errorf("%s run %d: no persona", f.name, run)
			}
			// A monster with no strengths is the opposite failure and nothing refuses it, since
			// a thing that is merely bad at everything is a legitimate answer for some threats.
			// Reported rather than asserted, because it would be wrong for the flood.
			if len(strengths) == 0 {
				t.Logf("  NOTE: %s came back with no strengths at all", f.name)
			}
			// The ceiling rather than the measured figure, following director_live_test.go: this
			// rides a scene close, and a close that doubles is a hang as far as a player is
			// concerned.
			if took > 25*time.Second {
				t.Errorf("%s run %d took %v, which is too long to ride a scene close", f.name, run, took)
			}
		}
	}
}

// The catalog overrules the model here exactly as it does everywhere else, and this is the one
// place a live run can prove it: whatever polarity comes back over the wire, a known slug's sign
// is the catalog's.
//
// It also reports how often the model reaches OUTSIDE the vocabulary, which is the number that
// says whether the fourteen adversary traits added in this change were the right fourteen. A
// high invented rate means the catalog is missing the words a monster wants.
func TestLiveAdversaryStaysInTheCatalog(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	a := NewAdversarist(c)
	var known, invented int
	for run := range 3 {
		body, err := a.Embody(ctx, AdversaryInput{
			NarrativeLang: "en",
			Name:          "the Serpent Lord",
			Detail:        "A thing the length of a barge that winters in the deep pools.",
			PlayerName:    "Kess",
			Vocabulary:    rules.TraitSlugs(),
		})
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		for _, tr := range body.Traits {
			catalog, ok := rules.CanonicalTrait(tr.Slug)
			if !ok {
				invented++
				t.Logf("run %d invented %q (%+d)", run, tr.Slug, tr.Polarity)
				continue
			}
			known++
			if tr.Polarity != catalog.Polarity {
				t.Errorf("run %d: %s came back %+d, catalog says %+d",
					run, tr.Slug, tr.Polarity, catalog.Polarity)
			}
		}
	}
	t.Logf("%d traits from the catalog, %d invented", known, invented)
	if known == 0 {
		t.Error("nothing came from the catalog, so the vocabulary is not reaching the prompt")
	}
}
