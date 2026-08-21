package agents

import (
	"context"
	"strings"
	"testing"
	"time"

	"ipg/internal/rules"
)

// Whether an opening actually says how everyone stands.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveOpening -v
//
// A scene opening is where continuity is most easily lost: the transcript has just been
// cleared, so if the wound the smith took in the last scene is not in this prompt, the next
// ten turns are played by a man who was never hurt. Passing the tags is necessary; the model
// using them is the part that has to be measured.
func TestLiveOpeningStatesEveryonesState(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	n := NewNarrator(c)
	in := OpeningInput{
		NarrativeLang: "en",
		Canon:         "- [premise] The kingdom rots from its capital outward.",
		Brief:         "A disgraced ranger walks north with a debt he cannot pay.",
		LastScene:     "Trancos and Torvin fought off bandits on the road; both were hurt, and Mira came out of it unscathed.",
		CharacterName: "Trancos",
		Persona:       "A ranger with a debt.",
		Tags: []rules.Tag{
			{Slug: "exhausted", Label: "exhausted", Polarity: -1},
		},
		Present: []Presence{
			{Name: "Torvin", Tags: []rules.Tag{
				{Slug: "wounded", Label: "wounded", Polarity: -1},
				{Slug: "bleeding", Label: "bleeding", Polarity: -1},
			}},
			{Name: "Mira"},
		},
	}

	// Words a scene would use to SHOW each condition rather than name it. The prompt asks for
	// exactly that, so matching only the tag label would fail the good outcome.
	shows := map[string][]string{
		// "limbs feeling like lead" is exhaustion and matched none of the first list drawn up —
		// a reminder that a word list measures the list, not the writing.
		"Trancos exhausted": {"exhaust", "tired", "weary", "ache", "heavy", "slow", "sleep",
			"rest", "drained", "sore", "lead", "weight", "blur", "stagger", "sag"},
		"Torvin hurt": {"wound", "bleed", "blood", "bandage", "gash", "cut", "favour", "favor", "arm", "shoulder", "limp", "linen", "rag"},
	}

	var missing []string
	for run := 0; run < 3; run++ {
		var sb strings.Builder
		if err := n.Open(ctx, in, func(chunk string) error {
			sb.WriteString(chunk)
			return nil
		}); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		out := strings.TrimSpace(sb.String())
		t.Logf("\n--- run %d ---\n%s", run, out)
		if out == "" {
			t.Fatal("the model returned nothing")
		}
		lower := strings.ToLower(out)

		for who, words := range shows {
			hit := false
			for _, w := range words {
				if strings.Contains(lower, w) {
					hit = true
					break
				}
			}
			if !hit {
				missing = append(missing, who)
				t.Logf("   ^ nothing shows: %s", who)
			}
		}

		// The state must be SHOWN, not recited. A model handed a tag list will otherwise write
		// "Torvin is wounded and bleeding" like a status bar.
		for _, recited := range []string{"(-", "(+", "wounded and bleeding", "status:"} {
			if strings.Contains(lower, strings.ToLower(recited)) {
				t.Errorf("run %d recited the tags rather than showing them: %q\n%s", run, recited, out)
			}
		}
	}

	// Judgement over three runs: one miss is a model having an off turn, several mean the
	// state is not reaching the page.
	t.Logf("conditions not shown: %d of %d", len(missing), 3*len(shows))
	if len(missing) > 2 {
		t.Errorf("the opening left the cast's state out %d times of %d", len(missing), 3*len(shows))
	}
}
