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

// Does a place the story invented arrive usable, and does the room stay quiet when nothing new
// was named?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveChroniclerPlaces -v
//
// For twelve milestones the chronicler emitted a place as a bare NAME, so everything the story
// invented arrived blank and had to be authored by hand — while the cartographer, reading an
// author's notes, had emitted descriptions and conditions all along. The two paths disagreed
// about what a proposed place was worth, and the play-time one was the poorer.
//
// DISCRIMINATION is the assertion, not a rate — the cartographer's live test made this argument
// first and it applies unchanged. A scene set somewhere new SHOULD produce a place every time,
// so a ratio measures nothing; what has to be true is that a scene in a room the map already
// holds produces none, and that the conditions track what the prose actually said rather than
// decorating every room with something.
//
// THE RESULT, three runs on a 26B Q4: three usable places out of three — "A low-ceilinged room
// filled with ankle-deep water and the smell of mould", carrying `pitch-dark`/`dim`,
// `waterlogged` and `cramped` between them, which is precisely what the beat described and
// nothing it did not.
func TestLiveChroniclerPlaces(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	base := ChronicleInput{
		NarrativeLang:   "en",
		PlayerName:      "Trancos",
		Present:         []string{"Torvin"},
		KnownPlaces:     []string{"The Forge"},
		PlaceVocabulary: rules.PlaceConditionSlugs(),
	}

	cases := []struct {
		name       string
		transcript []Exchange
		want       bool
	}{
		{
			name: "a scene set somewhere new",
			want: true,
			transcript: []Exchange{
				{Role: "player", Content: "I follow the steps down under the mill."},
				{Role: "narrator", Content: "*The stair drops into the old grain cellar. There " +
					"is no lamp and the air is thick with mould; water stands ankle-deep across " +
					"the whole floor and the roof beams are low enough to stoop under.*"},
				{Role: "player", Content: "I feel along the wall for a door."},
				{Role: "npc", Speaker: "Torvin", Content: "*Torvin stays on the bottom step.* " +
					"\"Nobody's been down the Salt Cellar since the flood.\""},
			},
		},
		{
			// The control. A pass that proposes a place every scene end fills the review with
			// the same tavern forever, which is what KnownPlaces exists to stop.
			name: "a scene in a room the map already has",
			want: false,
			transcript: []Exchange{
				{Role: "player", Content: "I ask Torvin at the forge what he charges for a rivet."},
				{Role: "npc", Speaker: "Torvin", Content: "*Torvin turns the bracket over.* " +
					"\"Two coppers, back tomorrow.\""},
			},
		},
	}

	runs := 3
	if n, err := strconv.Atoi(os.Getenv("IPG_PLACE_RUNS")); err == nil && n > 0 {
		runs = n
	}
	vocabulary := map[string]bool{}
	for _, slug := range rules.PlaceConditionSlugs() {
		vocabulary[slug] = true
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
				// The arrays are last in the root rule, so a truncated answer loses the title
				// and the summary along with them. `places` growing from a name to an object is
				// what MaxTokens went to 980 for, and this is what says whether that was enough.
				if strings.TrimSpace(ch.Title) == "" || strings.TrimSpace(ch.Summary) == "" {
					t.Errorf("run %d lost the title or the summary — the answer truncated before "+
						"the arrays: %+v", run, ch)
				}
				if len(ch.Places) > 0 {
					proposed++
				}
				for _, pl := range ch.Places {
					if tc.want && strings.TrimSpace(pl.Description) == "" {
						t.Errorf("run %d: %q arrived with no description, which is the whole "+
							"point of the change", run, pl.Name)
					}
					// The grammar makes an off-catalog slug unemittable and the parser drops one
					// anyway, because a grammar KoboldCpp cannot parse is discarded silently.
					for _, slug := range pl.Conditions {
						if !vocabulary[slug] {
							t.Errorf("run %d: %q carries %q, which is not a place condition",
								run, pl.Name, slug)
						}
					}
					if len(pl.Conditions) > MaxProposedConditions {
						t.Errorf("run %d: %q carries %d conditions, over the cap",
							run, pl.Name, len(pl.Conditions))
					}
				}
				t.Logf("run %d  places=%+v", run, ch.Places)
			}
			t.Logf("%-38s proposed on %d of %d", tc.name, proposed, runs)

			if tc.want && proposed == 0 {
				t.Errorf("%s: nothing was proposed in %d runs, so somewhere the story invented "+
					"still never reaches the map", tc.name, runs)
			}
			if !tc.want && proposed > 0 {
				t.Errorf("%s: a place was proposed on %d of %d runs for a room the map already "+
					"holds — the review fills with the same tavern every scene",
					tc.name, proposed, runs)
			}
		})
	}
}
