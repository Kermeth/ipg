package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// The reported symptom was "Thinking… flashes on the play screen while I am editing a
// character in a different campaign". The model genuinely was busy, so the event was honest —
// and indistinguishable from a bug, because it did not say whose turn it was about.
func TestTheQueueSaysWhichCampaignItIsBusyFor(t *testing.T) {
	queues := NewModelQueues()

	var mu sync.Mutex
	var states []TurnState
	queues.setEmitter(func(name string, data any) {
		if name != EventTurnState {
			return
		}
		st, ok := data.(TurnState)
		if !ok {
			t.Errorf("turn.state carried %T, not a TurnState", data)
			return
		}
		mu.Lock()
		states = append(states, st)
		mu.Unlock()
	})

	if err := queues.For("cmp_one").Run(context.Background(), func(context.Context) error {
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(states) == 0 {
		t.Fatal("no state reported")
	}
	for _, st := range states {
		if st.CampaignID != "cmp_one" {
			t.Errorf("state %+v is not addressed to the campaign that is busy", st)
		}
	}
	// Thinking on the way in, idle on the way out. The play screen clears its stage on idle,
	// so a run that never reported idle would leave a stage on screen for ever.
	if states[0].State != "thinking" || states[len(states)-1].State != "idle" {
		t.Errorf("states = %+v, want thinking … idle", states)
	}
}

// Two campaigns are two games. They contend for one model and KoboldCpp queues them, but
// neither play screen should be told about the other's turn.
func TestOneCampaignsQueueDoesNotReportForAnother(t *testing.T) {
	queues := NewModelQueues()

	var mu sync.Mutex
	seen := map[string]int{}
	queues.setEmitter(func(name string, data any) {
		if st, ok := data.(TurnState); ok {
			mu.Lock()
			seen[st.CampaignID]++
			mu.Unlock()
		}
	})

	if err := queues.For("cmp_one").Run(context.Background(), func(context.Context) error {
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if seen["cmp_one"] == 0 {
		t.Error("the busy campaign reported nothing")
	}
	if seen["cmp_two"] != 0 {
		t.Errorf("the idle campaign was reported %d times", seen["cmp_two"])
	}
}

// Every stage the frontend can be handed needs a word for it. A stage with no catalog entry
// renders as its own key — "play.stage.directing" — in the one place the player is waiting
// and reading.
func TestEveryStageHasAWordInEveryCatalog(t *testing.T) {
	stages := []string{
		StageRouting, StageChecking, StageDirecting,
		StageNarrating, StageChronicling, StageOpening,
	}
	// Two levels up: a test runs in its package directory, and this package moved from the
	// repo root to internal/app. internal/i18n/catalog_test.go walks the same tree and
	// hardcodes the same climb, so both break together if the layout moves again.
	dir := filepath.Join("..", "..", "frontend", "src", "lib", "i18n")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("listing %s: %v", dir, err)
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("reading %s: %v", entry.Name(), err)
		}
		var catalog map[string]string
		if err := json.Unmarshal(raw, &catalog); err != nil {
			t.Fatalf("parsing %s: %v", entry.Name(), err)
		}
		for _, stage := range stages {
			key := "play.stage." + stage
			if catalog[key] == "" {
				t.Errorf("%s has no %q", entry.Name(), key)
			}
		}
	}
}
