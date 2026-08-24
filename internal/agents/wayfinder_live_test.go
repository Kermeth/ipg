package agents

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"ipg/internal/kobold"
)

// The wayfinder against a live model. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveWayfinder -v
//
// The distinction being measured is the one the Go scan cannot make: a place NAMED in a beat
// against a place GONE TO in it. Both halves matter and they fail in opposite directions — a
// missed move leaves the rail behind the prose, which is the defect this agent exists to fix,
// and a false move puts a room's conditions on every roll made there under rules.PlaceRiders,
// which is worse because nothing on screen explains it.
func TestLiveWayfinderTellsGoingFromMentioning(t *testing.T) {
	url := os.Getenv("IPG_KOBOLD_URL")
	if url == "" {
		t.Skip("IPG_KOBOLD_URL not set")
	}
	client, err := kobold.New(url)
	if err != nil {
		t.Fatal(err)
	}
	w := NewWayfinder(client)

	candidates := []Destination{
		{Handle: "p1", Name: "Salt Cellar", Description: "Brine-cold storage under the tavern, reached by a stair behind the bar."},
		{Handle: "p2", Name: "Ashfall Keep", Description: "A walled hold a day north on the levy road."},
	}

	cases := []struct {
		name string
		said string
		beat string
		want string
	}{
		{
			// The reported symptom: the Narrator walks them down a stair and the rail is
			// still showing the taproom twenty turns later.
			name: "walking down into it",
			beat: "*Kes takes the lamp from the hook and goes down the stair into the Salt Cellar. The air changes at the bottom — colder, and thick with brine.*",
			want: "p1",
		},
		{
			name: "arriving at the end of a journey",
			beat: "*The road bends north for an hour before the walls come up out of the rain. Kes rides in through the gate of Ashfall Keep and the guards let it pass without a word.*",
			want: "p2",
		},
		{
			// Named, discussed, not entered. This is the false positive the scan cannot
			// filter, and the whole reason a model is asked at all.
			name: "somewhere only talked about",
			beat: "*The innkeeper wipes the counter and does not look up.* \"Nobody's been down to the Salt Cellar since the flood. Door's swollen shut.\"",
			want: "",
		},
		{
			// Setting out is not arriving, and a beat that ends on the road must not move the
			// scene to the destination — the place conditions of somewhere they have not
			// reached yet would be riding on the next roll.
			name: "setting out towards it",
			beat: "*Kes shoulders the pack and turns onto the north road. Ashfall Keep is a day's ride, maybe two if the rain holds.*",
			want: "",
		},
		{
			// Seen, not entered.
			name: "visible in the distance",
			beat: "*From the ridge the towers of Ashfall Keep sit grey against the weather, a long way off yet.*",
			want: "",
		},
		{
			// Remembered. A place in somebody's past is the commonest mention of all once a
			// campaign has been running, and it must never move anybody.
			name: "remembered",
			beat: "*She turns the coin over.* \"My father kept his ledgers in the Salt Cellar. He drowned before he could show me where.\"",
			want: "",
		},
		{
			// The defect the player's line exists to cover, and it came out of a real run:
			// asked to go down into the Salt Cellar, the Narrator wrote a paragraph
			// unmistakably set in it that never used the name, or any word of the name. The
			// free scan found nothing and the scene stayed in the taproom.
			name: "written as a synonym",
			said: "I take a lamp and go down the stair into the salt cellar.",
			beat: "*The basement air is thick with the stench of rotting cabbage and wet earth. The lamp finds rows of stacked crates and an overturned barrel leaking onto the dirt floor. High above, the thudding stops.*",
			want: "p1",
		},
		{
			// The risk that field carries, measured rather than assumed. An intention is not
			// an arrival, and a model handed one will honour it unless the prompt says the
			// paragraph decides.
			name: "said it but never got there",
			said: "I set out for Ashfall Keep.",
			beat: "*Kes shoulders the pack and turns onto the north road. The rain has not let up since dawn.*",
			want: "",
		},
	}

	// n=3 is noise here: the same prompt measured 3, 4 and 5 wrong out of 18 on three
	// consecutive passes at temperature 0.1. Raise it before believing any single run —
	// IPG_WAY_RUNS=5 go test ... — exactly as IPG_BAND_RUNS exists for the outcome block.
	runs := 3
	if n, err := strconv.Atoi(os.Getenv("IPG_WAY_RUNS")); err == nil && n > 0 {
		runs = n
	}
	failures, moved := 0, 0
	wrong := map[string]int{}
	start := time.Now()
	for _, tc := range cases {
		for i := range runs {
			got, err := w.Where(context.Background(), WayfinderInput{
				CharacterName: "Kes", Here: "The Drowned Crow",
				Candidates: candidates, Said: tc.said, Beat: tc.beat,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if got != "" {
				moved++
			}
			if got != tc.want {
				failures++
				wrong[tc.name]++
				t.Errorf("%s (run %d): answered %q, want %q", tc.name, i+1, got, tc.want)
			}
		}
	}
	// The per-call cost is the reason the Go scan gates this at all: it is a whole extra
	// generation on a turn that already runs ~10s, so it may only happen on the beats that
	// actually name somewhere else.
	t.Logf("%d/%d wrong, %d answers moved the scene, %v per call",
		failures, len(cases)*runs, moved, time.Since(start)/time.Duration(len(cases)*runs))
	for _, tc := range cases {
		t.Logf("  %-28s %d/%d wrong", tc.name, wrong[tc.name], runs)
	}
}
