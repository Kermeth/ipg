package agents

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Whether a real model actually writes in the convention. Skipped unless IPG_KOBOLD_URL is
// set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveProse -v
//
// The unit tests prove the directive is in the prompt. Only this proves a small quantized
// model obeys it, and the answer decides whether the colours in the transcript are worth
// anything: the parser degrades to plain text, so a model that ignores the format costs
// nothing but shows nothing either.
func TestLiveProseFormatIsFollowed(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	narrator := NewNarrator(c)
	npc := NewNPC(c)

	cases := []struct {
		name  string
		speak func(func(string) error) error
		// speech says whether this agent should be expected to produce dialogue at all. The
		// Narrator often has nobody to talk, and demanding quotes of it would be a flaky test
		// of the model's mood rather than of the format.
		speech bool
	}{
		{
			name: "narrator",
			speak: func(onChunk func(string) error) error {
				return narrator.Narrate(ctx, NarratorInput{
					NarrativeLang: "en",
					Brief:         "A kingdom rots from its capital outward.",
					CharacterName: "Trancos",
					Persona:       "A ranger with a debt.",
					History: []Exchange{
						{Role: "narrator", Content: "*The tavern is loud, and the door bangs shut behind you.*"},
					},
					PlayerInput: "I push through the crowd towards the bar.",
				}, onChunk)
			},
		},
		{
			name:   "npc",
			speech: true,
			speak: func(onChunk func(string) error) error {
				return npc.Speak(ctx, NPCInput{
					NarrativeLang: "en",
					Digest: "You are Torvin, a greying smith with burn-scarred forearms.\n" +
						"You speak bluntly, in short sentences.\n" +
						"You want to reclaim your family's forge.\n" +
						"You distrust Trancos.",
					PlayerName:  "Trancos",
					PlayerInput: `"I need a blade by morning. Will you make me one?"`,
				}, onChunk)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var sb strings.Builder
			if err := tc.speak(func(chunk string) error {
				sb.WriteString(chunk)
				return nil
			}); err != nil {
				t.Fatalf("generating: %v", err)
			}
			out := strings.TrimSpace(sb.String())
			t.Logf("%s: %s", tc.name, out)

			if out == "" {
				t.Fatal("the model returned nothing")
			}
			if !strings.Contains(out, "*") {
				t.Errorf("no asterisks: the model ignored the format directive")
			}
			if tc.speech && !strings.ContainsAny(out, `"“`) {
				t.Errorf("no quoted speech from an NPC that was asked a direct question")
			}
			// Asterisks must come in pairs, or the frontend renders the whole reply as plain
			// text — which is safe, but means the colours never appear.
			if n := strings.Count(out, "*"); n%2 != 0 {
				t.Errorf("odd number of asterisks (%d): at least one run is unclosed", n)
			}
		})
	}
}
