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
		allowed := AllowedMoves(tc.band, nil, PaceEven)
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

	allowed := AllowedMoves(bandMiss, nil, PaceEven)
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

// The speaker field against a real model, which is the only way to know two things that no
// unit test can reach.
//
// First, that the grammar with the extra field PARSES. A grammar KoboldCpp cannot parse is
// discarded silently and generation then runs completely unconstrained, so a malformed root
// rule does not fail — it produces plausible JSON that happens to ignore the allowed set, and
// the only visible symptom is beats drifting outside it.
//
// Second, and the reason the prompt spends most of its words arguing for silence: how often a
// model asked "who speaks?" with two names in front of it says nobody. Reported rather than
// asserted, because the right rate is a judgement — but a run where somebody is named every
// single time means the prompt is not doing its job and every narrated turn has just acquired
// a second five-second generation.
func TestLiveTheDirectorUsuallyNamesNobody(t *testing.T) {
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
		Present:  []string{"Sera Vane", "Torvin"},
		MayVoice: true,
		Seed:     99,
	}
	allowed := AllowedMoves(bandNone, nil, PaceEven)

	// The first two are addressed at somebody and ought to draw an answer more often; the last
	// two are the player acting on the room, where a cast that comments is a cast that cannot
	// keep quiet.
	inputs := []string{
		"I put my hand flat on the ledger and look at Sera.",
		"I ask Torvin what the guild offered him.",
		"I look for a way out of the room that isn't the front door.",
		"I count the coins in my pocket under the table.",
	}

	named := 0
	for _, input := range inputs {
		in := base
		in.PlayerInput = input

		beat, err := d.Choose(ctx, in, allowed)
		if err != nil {
			t.Fatalf("%q: %v", input, err)
		}
		// The grammar's job. If it was rejected, this is where an unconstrained answer shows up.
		if !slices.Contains(allowed, beat.Move) {
			t.Errorf("%q: move %q is outside the allowed set — is the grammar being discarded?", input, beat.Move)
		}
		if beat.Speaker != "" {
			named++
			if !slices.Contains(in.Present, beat.Speaker) {
				t.Errorf("%q: speaker %q is not in the room", input, beat.Speaker)
			}
		}
		t.Logf("%-52s -> %-38s speaker=%q", input, beat.Move, beat.Speaker)
	}
	t.Logf("somebody answered on %d of %d beats", named, len(inputs))
	if named == len(inputs) {
		t.Errorf("somebody answered every single beat: the bias towards silence is not working, "+
			"and every narrated turn now costs a second generation (%d/%d)", named, len(inputs))
	}
}

// Nobody may answer, so the field must not exist. The grammar is the enforcement — a model
// that cannot emit a speaker cannot name one — and this is the check that it is really absent
// rather than merely discouraged.
func TestLiveNoSpeakerIsEmittableWhenNobodyMayAnswer(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	beat, err := NewDirector(c).Choose(ctx, DirectorInput{
		NarrativeLang: "en",
		CharacterName: "Kess",
		Pressures:     "Sera Vane — wants the ledger back; distrusts Kess.",
		Present:       []string{"Sera Vane"},
		MayVoice:      false,
		PlayerInput:   "I put my hand flat on the ledger and look at her.",
		Seed:          99,
	}, AllowedMoves(bandNone, nil, PaceEven))
	if err != nil {
		t.Fatalf("Choose: %v", err)
	}
	if beat.Speaker != "" {
		t.Errorf("somebody was named on a beat where nobody may answer: %q", beat.Speaker)
	}
	// A voiced move needs a mouth, and there is none. WorldMoves should have kept it out of the
	// grammar; Choose falls back if it appears anyway.
	if VoicedMove(beat.Move) {
		t.Errorf("a move nobody can make was chosen: %q", beat.Move)
	}
	t.Logf("move=%q speaker=%q", beat.Move, beat.Speaker)
}
