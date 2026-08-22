package agents

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

// The Director against a real model.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveDirector -v
//
// Two things are asserted and one is reported. Asserted: the answer is always inside the set
// Go allowed — the grammar should make anything else unemittable, and if the grammar is being
// silently rejected by KoboldCpp this is where that shows up — and the beat is chosen quickly
// enough to be worth a turn. Reported: which move it picked for each band, because whether a
// choice is a GOOD one is a judgement no assertion can make. Read the log.
func TestLiveDirectorStaysInsideTheAllowedSet(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	d := NewDirector(c)
	base := DirectorInput{
		NarrativeLang: "en",
		CharacterName: "Kess",
		Pressures: "Sera Vane — wants the ledger back, and is not getting it; " +
			"next: lean on the harbour clerk; distrusts Kess.\n" +
			"Torvin — wants his forge out of guild hands; is warm toward Kess.",
		Present:     []string{"Sera Vane", "Torvin"},
		PlayerInput: "I put my hand flat on the ledger and look at her.",
		Seed:        99,
	}

	cases := []struct {
		band    string
		outcome string
	}{
		{bandMiss, "2d6=5  -exhausted  = 4 -> MISS"},
		{bandPartial, "2d6=8  +silver-tongued  -exhausted  = 8 -> PARTIAL"},
		{bandFull, "2d6=10  +silver-tongued  = 11 -> FULL"},
		{bandNone, ""},
	}

	for _, tc := range cases {
		allowed := AllowedMoves(tc.band, nil)
		in := base
		in.Band, in.Outcome = tc.band, tc.outcome

		for run := range 3 {
			in.Turn = run
			start := time.Now()
			beat, err := d.Choose(ctx, in, allowed)
			took := time.Since(start)
			if err != nil {
				t.Fatalf("%s run %d: %v", tc.band, run, err)
			}

			t.Logf("%-8s run %d  %-38s target=%-10q  %v",
				tc.band, run, beat.Move, beat.Target, took.Round(time.Millisecond))

			if !slices.Contains(allowed, beat.Move) {
				t.Errorf("%s: chose %q, which was not offered: %v", tc.band, beat.Move, allowed)
			}
			if beat.Target != "" && !slices.Contains(in.Present, beat.Target) {
				t.Errorf("%s: aimed at %q, who is not in the scene", tc.band, beat.Target)
			}
			// The whole design rests on this being cheap. If choosing a beat costs as much as
			// narrating one, the Director is not worth its place in the turn.
			if took > 6*time.Second {
				t.Errorf("%s: choosing a beat took %v", tc.band, took)
			}
		}
	}
}

// A move the Director picks has to survive being turned into an instruction: the Narrator is
// given the gloss, never the slug, and a gloss the campaign's language has not translated
// would silently narrate in English.
func TestLiveDirectorsChoiceRendersForTheNarrator(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	allowed := AllowedMoves(bandMiss, nil)
	beat, err := NewDirector(c).Choose(ctx, DirectorInput{
		NarrativeLang: "es",
		CharacterName: "Kess",
		Pressures:     "Sera Vane — wants the ledger back; distrusts Kess.",
		Present:       []string{"Sera Vane"},
		Band:          bandMiss,
		Outcome:       "2d6=5  = 5 -> MISS",
		PlayerInput:   "Alcanzo el libro de cuentas.",
	}, allowed)
	if err != nil {
		t.Fatal(err)
	}

	gloss := MoveGloss(beat.Move, "es")
	if gloss == "" {
		t.Fatalf("%q has no Spanish gloss to hand the Narrator", beat.Move)
	}
	if gloss == MoveGloss(beat.Move, "en") {
		t.Errorf("%q reached a Spanish campaign in English: %q", beat.Move, gloss)
	}
	block := moveBlock(gloss, beat.Target, "Kess")
	if !strings.Contains(block, "Kess can answer") {
		t.Errorf("the hook instruction is missing:\n%s", block)
	}
	t.Logf("%s -> %s", beat.Move, block)
}
