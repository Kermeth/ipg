package agents

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Live off-screen progress. Skipped unless IPG_KOBOLD_URL is set.
func TestLiveTickAdvancesAGoal(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	start := time.Now()
	got, err := NewTick(c).Advance(ctx, TickInput{
		NarrativeLang: "en",
		Canon:         "- [tone] Grim and folkloric\n- [premise] The guilds rule the capital",
		Kind:          TickFaction,
		Name:          "Warriors of Winda",
		Description:   "A martial order sworn to a legendary sorceress.",
		LongTermGoal:  "Restore Winda's name to the histories",
		ShortTermGoal: "Recover the stolen reliquary",
		GoalStatus:    "blocked",
		NextStep:      "Question the caravan master",
		Others:        []string{"Torvin", "the Iron Concord"},
		PlayerName:    "Aria",
		Elapsed:       "Three days",
	})
	if err != nil {
		t.Fatalf("Advance: %v", err)
	}
	t.Logf("ticked in %v", time.Since(start))
	t.Logf("event: %s", got.Event)
	t.Logf("goal: %q (%s), next: %q, involves player: %v",
		got.ShortTermGoal, got.GoalStatus, got.NextStep, got.InvolvesPlayer)

	if got.Event == "" {
		t.Fatal("nothing happened")
	}
	// One beat, not a chapter: a runaway tick would rewrite the campaign off-screen.
	if len(got.Event) > 400 {
		t.Errorf("event is %d chars; a tick should be one beat", len(got.Event))
	}
	if got.GoalStatus != "" {
		switch got.GoalStatus {
		case "active", "blocked", "achieved", "abandoned":
		default:
			t.Errorf("invalid status survived: %q", got.GoalStatus)
		}
	}
}

// Failure must be a real possibility, or the world only ever ratchets toward every goal
// being achieved.
func TestLiveTicksCanFailNotJustSucceed(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()

	tk := NewTick(c)
	statuses := map[string]int{}
	events := []string{}

	for i := 0; i < 5; i++ {
		got, err := tk.Advance(ctx, TickInput{
			NarrativeLang: "en",
			Kind:          TickNPC,
			Name:          "Torvin",
			Description:   "A greying smith who lost his family's forge to the guild.",
			LongTermGoal:  "Reclaim his family's forge",
			ShortTermGoal: "Find leverage over the guild master",
			GoalStatus:    "active",
			NextStep:      "Question the caravan master",
			Others:        []string{"the guild master", "the caravan master"},
			PlayerName:    "Aria",
			Elapsed:       "A week",
		})
		if err != nil {
			t.Fatalf("Advance %d: %v", i, err)
		}
		statuses[got.GoalStatus]++
		events = append(events, got.Event)
	}

	for _, e := range events {
		t.Logf("- %s", e)
	}
	t.Logf("statuses across five ticks: %v", statuses)

	// Not asserted: whether a small model finds failure interesting is exactly what this
	// reveals, and forcing it would only make the test lie.
	if statuses["achieved"] == 5 {
		t.Log("every tick achieved the goal; the world may be too obliging")
	}

	// Events must be distinct, or the world is a loop rather than a story.
	unique := map[string]bool{}
	for _, e := range events {
		unique[strings.ToLower(strings.TrimSpace(e))] = true
	}
	if len(unique) < 3 {
		t.Errorf("only %d distinct events in five ticks; the world is repeating itself", len(unique))
	}
}

// The anti-loop fix, measured. Feeding each tick what was already tried should produce a
// chain of distinct beats rather than the same beat five times.
func TestLiveTicksDoNotLoopWhenGivenHistory(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	tk := NewTick(c)
	in := TickInput{
		NarrativeLang: "en",
		Kind:          TickNPC,
		Name:          "Torvin",
		Description:   "A greying smith who lost his family's forge to the guild.",
		LongTermGoal:  "Reclaim his family's forge",
		ShortTermGoal: "Find leverage over the guild master",
		GoalStatus:    "active",
		NextStep:      "Question the caravan master",
		Others:        []string{"the guild master", "the caravan master"},
		PlayerName:    "Aria",
		Elapsed:       "A week",
	}

	var events []string
	for i := 0; i < 4; i++ {
		got, err := tk.Advance(ctx, in)
		if err != nil {
			t.Fatalf("Advance %d: %v", i, err)
		}
		events = append(events, got.Event)
		t.Logf("[%d] %s", i, got.Event)
		t.Logf("    -> goal %q (%s), next %q", got.ShortTermGoal, got.GoalStatus, got.NextStep)

		// Feed the state forward exactly as the service does.
		if got.ShortTermGoal != "" {
			in.ShortTermGoal = got.ShortTermGoal
		}
		if got.GoalStatus != "" {
			in.GoalStatus = got.GoalStatus
		}
		if got.NextStep != "" {
			in.NextStep = got.NextStep
		}
		in.Recent = append([]string{got.Event}, in.Recent...)
		if len(in.Recent) > 4 {
			in.Recent = in.Recent[:4]
		}
	}

	// Crude overlap check: heavy word reuse between consecutive beats means the world is
	// circling rather than moving.
	for i := 1; i < len(events); i++ {
		if overlap(events[i-1], events[i]) > 0.7 {
			t.Errorf("beats %d and %d are near-identical (%.0f%% overlap):\n  %s\n  %s",
				i-1, i, overlap(events[i-1], events[i])*100, events[i-1], events[i])
		}
	}
}

// overlap is the fraction of the shorter beat's words that also appear in the longer one.
func overlap(a, b string) float64 {
	wa, wb := words(a), words(b)
	if len(wa) == 0 || len(wb) == 0 {
		return 0
	}
	if len(wa) > len(wb) {
		wa, wb = wb, wa
	}
	shared := 0
	for w := range wa {
		if wb[w] {
			shared++
		}
	}
	return float64(shared) / float64(len(wa))
}

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(strings.ToLower(s)) {
		w = strings.Trim(w, ".,;:!?'\"")
		if len(w) > 3 {
			out[w] = true
		}
	}
	return out
}
