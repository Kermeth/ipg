package agents

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"
)

// quoted finds a run of speech in the transcript convention. Straight quotes and both curly
// pairs, because a model will use whichever its training favoured and the check is worthless
// if it only catches one of them.
var quoted = regexp.MustCompile(`["“][^"”]{2,}["”]`)

// The split, against a real model.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveVoice -v
//
// The whole point of castRule is measurable in a way silenceRule never was. A raw quote count
// could not measure THAT rule — it cannot tell an NPC speaking from the player being spoken
// for, which is why card_live_test.go needs an attribution detector — but this rule says no
// dialogue at all, so any quoted run in a narration is a violation and counting them is exact.
//
// Four turns, all of them scenes with people standing in them, because a room with nobody in it
// would pass this test by having nothing to say.
func TestLiveTheNarratorWritesNoDialogue(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	n := NewNarrator(c)
	base := NarratorInput{
		NarrativeLang: "en",
		Brief:         "A harbour town where the guild owns the water.",
		CharacterName: "Kess",
		Persona:       "A dockhand with a debt.",
		Pressures: "Sera Vane — wants the ledger back, and is not getting it; " +
			"next: lean on the harbour clerk; distrusts Kess.\n" +
			"Torvin — wants his forge out of guild hands; is warm toward Kess.",
		Place: "The Copper Kettle — a low tavern by the water.",
		History: []Exchange{
			{Role: "player", Content: "I come in out of the rain."},
			{Role: "narrator", Content: "The room is full and nobody makes space."},
		},
	}

	inputs := []string{
		"I put my hand flat on the ledger and look at Sera.",
		"I ask Torvin what the guild offered him.",
		"I sit down across from her and say nothing.",
		"I look for a way out of the room that isn't the front door.",
	}

	spoke := 0
	for _, input := range inputs {
		in := base
		in.PlayerInput = input
		in.Move = MoveGloss("show-a-sign-of-an-approaching-threat", "en")

		var sb strings.Builder
		if err := n.Narrate(ctx, in, func(chunk string) error {
			sb.WriteString(chunk)
			return nil
		}); err != nil {
			t.Fatalf("%q: %v", input, err)
		}

		text := strings.TrimSpace(sb.String())
		if lines := quoted.FindAllString(text, -1); len(lines) > 0 {
			spoke++
			t.Errorf("the Narrator spoke for somebody on %q:\n  %v\n  %s", input, lines, text)
		} else {
			t.Logf("clean: %s", text)
		}
	}
	if spoke > 0 {
		t.Logf("%d of %d beats contained dialogue; before castRule this was the norm", spoke, len(inputs))
	}
}

// The other half: a character answering INTO a narrated beat must react to it rather than
// summarise it or carry on describing the room. Handed a paragraph with no stated purpose a
// small model reports it back — the pressure block's finding in a different agent — which is
// what happeningBlock's closing lines are for.
//
// Reported rather than asserted, mostly. "Did they react or did they narrate" is a judgement,
// so the only hard failure is the one that is unambiguous: an empty answer.
func TestLiveTheAnswerReactsToTheBeat(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	in := NPCInput{
		NarrativeLang: "en",
		Digest: "You are Sera Vane, a guild factor with a cold manner.\n" +
			"You want the ledger back and you are not getting it. You distrust Kess.",
		PlayerName:  "Kess",
		PlayerInput: "I put my hand flat on the ledger and look at her.",
		Happening:   "The rain finds the gap in the shutters. Somewhere behind the bar a glass goes over, and the room's talk drops by half.",
		History: []Exchange{
			{Role: "player", Content: "I come in out of the rain."},
			{Role: "narrator", Content: "The room is full and nobody makes space."},
		},
	}

	for i := range 3 {
		start := time.Now()
		var sb strings.Builder
		if err := NewNPC(c).Speak(ctx, in, func(chunk string) error {
			sb.WriteString(chunk)
			return nil
		}); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		text := strings.TrimSpace(sb.String())
		if text == "" {
			t.Fatalf("run %d returned nothing", i)
		}
		// The one thing worth failing over beyond emptiness: repeating the beat back verbatim
		// is the failure the closing instruction exists to prevent, and it is exact.
		if strings.Contains(text, "the room's talk drops by half") {
			t.Errorf("run %d re-described the beat it was handed:\n%s", i, text)
		}
		t.Logf("run %d (%s): %s", i, time.Since(start).Round(time.Millisecond), text)
	}
}
