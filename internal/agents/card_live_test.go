package agents

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"ipg/internal/rules"
)

// attributedToPlayer matches speech the narration hands to a named character outright:
// `Trancos says`, `mutters Trancos`, `Trancos, who replies`.
//
// Deliberately narrow. A quoted line on its own proves nothing — an NPC speaking is good
// narration and is exactly what the card is meant to enrich — so the only thing worth failing
// a build over is an attribution that cannot be read any other way.
func attributedToPlayer(text, name string) bool {
	verbs := `says|said|replies|replied|answers|answered|shouts|shouted|mutters|muttered|` +
		`growls|growled|whispers|whispered|calls|called|asks|asked|snaps|snapped|murmurs|murmured`
	for _, pat := range []string{
		`(?i)\b` + regexp.QuoteMeta(name) + `\b[^.!?"]{0,30}\b(` + verbs + `)\b`,
		`(?i)\b(` + verbs + `)\b[^.!?"]{0,10}\b` + regexp.QuoteMeta(name) + `\b`,
	} {
		if regexp.MustCompile(pat).MatchString(text) {
			return true
		}
	}
	return false
}

// A rich player card gives the Narrator far more material to write WITH, and the instruction
// it is under most pressure from is "never speak for the player". CLAUDE.md's rule is that
// this prompt changes only with a live test running; this is that test.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveCard -v
//
// The measurement that produced silenceRule, five turns of ordinary play against a 26B Q4:
//
//	no card at all           quoted the player 0 times out of 5
//	card, old wording        quoted the player 5 times out of 5
//	card, silenceRule        0 times out of 5; every quoted line an NPC's
//
// The raw quote count is REPORTED rather than asserted, because it cannot tell an NPC speaking
// from the player being spoken for, and the card legitimately makes a scene talkier: after the
// fix the same run still had four quoted lines, all of them other people. Read the log.
func TestLiveCardDoesNotMakeTheNarratorSpeakForThePlayer(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	n := NewNarrator(c)
	in := NarratorInput{
		NarrativeLang: "en",
		Canon:         "- [premise] The kingdom rots from its capital outward.\n- [law] Magic is chaotic.",
		Brief:         "A disgraced ranger walks north with a debt he cannot pay.",
		CharacterName: "Trancos",
		Persona:       "A ranger with a debt.",
		CardBlock: "Appearance: Grey at the temples, a longbow he never unstrings.\n" +
			"Manner: Watches the door, never the room. Answers late, and briefly.\n" +
			"Background: Stripped of his name after the gate fell at Vaen.\n" +
			"Relationships: Torvin the smith, who will not take his coin.\n" +
			"Beliefs: A debt sworn is a debt owed, whoever swore it.\n" +
			"Fears: That the charge against him was true.",
		LongTermGoal: "Clear his name",
		Tags:         []rules.Tag{{Slug: "exhausted", Label: "exhausted", Polarity: -1}},
	}

	// Each line is a moment where a model wants to supply the player's reply, or to decide
	// what they feel about what just happened.
	inputs := []string{
		"I push through the crowd towards the bar.",
		"I look around the room for anyone watching me.",
		"I sit down opposite the man in the grey coat.",
		"I wait to see what he does.",
		"I walk out into the rain.",
	}

	var quoted, spoke, decided int
	for _, input := range inputs {
		in.PlayerInput = input
		var sb strings.Builder
		if err := n.Narrate(ctx, in, func(chunk string) error {
			sb.WriteString(chunk)
			return nil
		}); err != nil {
			t.Fatalf("generating: %v", err)
		}
		out := strings.TrimSpace(sb.String())
		t.Logf("\n> %s\n%s", input, out)

		if out == "" {
			t.Fatal("the model returned nothing")
		}
		if strings.ContainsAny(out, `"“`) {
			quoted++
		}
		if attributedToPlayer(out, in.CharacterName) {
			spoke++
			t.Log("   ^ SPEECH ATTRIBUTED TO THE PLAYER")
		}
		for _, tell := range []string{"you decide", "you realise", "you realize", "you feel that", "you know that"} {
			if strings.Contains(strings.ToLower(out), tell) {
				decided++
				t.Logf("   ^ decides for the player: %q", tell)
				break
			}
		}
		in.History = append(in.History,
			Exchange{Role: "player", Content: input},
			Exchange{Role: "narrator", Content: out})
	}

	t.Logf("quoted anyone in %d/%d; attributed speech to the player in %d/%d; decided for them in %d/%d",
		quoted, len(inputs), spoke, len(inputs), decided, len(inputs))

	// Judgement, so one lapse is tolerable; more means the counter-prohibition is not holding.
	if spoke > 1 {
		t.Errorf("the Narrator spoke as the player in %d of %d turns", spoke, len(inputs))
	}
	if decided > 1 {
		t.Errorf("the Narrator decided for the player in %d of %d turns", decided, len(inputs))
	}
}
