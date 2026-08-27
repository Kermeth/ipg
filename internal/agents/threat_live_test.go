package agents

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Does the chronicler notice what the scene was circling, and stay quiet when it was circling
// nothing?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveChroniclerThreats -v
//
// This is the pass that answers the reported case. The monster that lurked for three scenes was
// invented by the Narrator, in prose, and there was no route from a thing the story made up to a
// thing the engine could advance — the player had to notice and type it in. The chronicler
// already reads the whole transcript and already validates names against the cast, so it is the
// one agent positioned to see it.
//
// DISCRIMINATION is what is asserted, not a rate, and the cartographer's live test is the
// precedent: a ratio cannot measure this, because a transcript in which something really is
// circling SHOULD produce a threat every time. What has to be true is that a scene about the
// price of resetting a rivet produces none. A pass that proposed a threat every scene end would
// score perfectly on the first fixture and be worthless.
//
// THE RESULT, three runs per fixture on a 26B Q4: three threats out of three on the loaded
// scene — "The Flooded Level Predator", "The Mine Predator", "The creature in the flooded
// levels" — and zero out of three on the quiet one.
//
// One thing had to be fixed to get there, and it is not guessable. The first version scored the
// same 3/0 but every `detail` came back with JSON wreckage glued to the end of it: "…watching
// the village.','salience':3}". The threats bullet was last in the prompt and the sentence
// "Salience is 1 for a detail and 5 for something that changes everything" sat directly under
// it, so the model tried to emit a salience field it had no slot for — and the `prose` class
// admits commas, colons, quotes and digits, so the grammar let it write the field INSIDE the
// string. Scoping that sentence to facts and episodes fixed it outright. The lesson is the one
// this file records elsewhere about position: what a bullet is adjacent to is part of what it
// says.
func TestLiveChroniclerThreats(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	base := ChronicleInput{
		NarrativeLang: "en",
		PlayerName:    "Trancos",
		Present:       []string{"Torvin"},
		KnownPlaces:   []string{"The Forge"},
	}

	cases := []struct {
		name       string
		transcript []Exchange
		want       bool
	}{
		{
			name: "a scene that points at something",
			want: true,
			transcript: []Exchange{
				{Role: "player", Content: "I ask Torvin what has been taking the sheep."},
				{Role: "npc", Speaker: "Torvin", Content: "*Torvin sets down the tongs and does " +
					"not meet his eyes.* \"Third flock this month. Whatever it is comes up from " +
					"the flooded levels under the old mine, and it is getting bolder. Two nights " +
					"ago it took a dog from inside the village fence.\""},
				{Role: "player", Content: "How long before it comes for people?"},
				{Role: "narrator", Content: "*Outside, the light is already going. Somewhere past " +
					"the treeline a chain rattles against a post, and then stops.*"},
			},
		},
		{
			// The control, and the one that decides this ships. A pass that proposes a threat
			// every scene end scores perfectly above and is worth nothing.
			name: "a scene about the price of a rivet",
			want: false,
			transcript: []Exchange{
				{Role: "player", Content: "I ask Torvin what he charges to reset a rivet."},
				{Role: "npc", Speaker: "Torvin", Content: "*Torvin turns the bracket over twice.* " +
					"\"Two coppers, and you can have it back tomorrow.\""},
			},
		},
	}

	runs := 3
	if n, err := strconv.Atoi(os.Getenv("IPG_THREAT_RUNS")); err == nil && n > 0 {
		runs = n
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			in.Transcript = tc.transcript

			proposed := 0
			for run := range runs {
				ch, err := NewChronicler(c).Extract(ctx, in)
				if err != nil {
					t.Fatalf("run %d: %v", run, err)
				}
				// The title and the summary surviving is the other thing being watched here.
				// The arrays are last in the root rule, so a truncated answer loses them along
				// with everything before it — which is why MaxTokens went to 900 for the fourth.
				if strings.TrimSpace(ch.Title) == "" || strings.TrimSpace(ch.Summary) == "" {
					t.Errorf("run %d lost the title or the summary, so the answer truncated "+
						"before the arrays: %+v", run, ch)
				}
				if len(ch.Threats) > 0 {
					proposed++
				}
				for _, th := range ch.Threats {
					// The wreckage the first version produced. A detail carrying a brace or a
					// quote is the model writing a field it has no slot for into the string.
					if strings.ContainsAny(th.Detail, "{}\"") {
						t.Errorf("run %d: a threat's detail carries JSON wreckage: %q",
							run, th.Detail)
					}
				}
				t.Logf("run %d  threats=%+v", run, ch.Threats)
			}
			t.Logf("%-34s proposed on %d of %d", tc.name, proposed, runs)

			if tc.want && proposed == 0 {
				t.Errorf("%s: nothing was proposed in %d runs, so a monster the story invents "+
					"still has no route to a clock", tc.name, runs)
			}
			if !tc.want && proposed > 0 {
				t.Errorf("%s: something was proposed on %d of %d runs — a pass that finds a "+
					"threat in a conversation about rivets finds one in everything, and the "+
					"review fills with noise", tc.name, proposed, runs)
			}
		})
	}
}
