package agents

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"ipg/internal/kobold"
	"ipg/internal/rules"
)

// Live narration against a real KoboldCpp. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run Live -v
//
// The unit tests prove the prompt is assembled correctly; only this proves a real model
// answers it. Raw /api/v1/generate returned an empty string for the same content, which is
// why agents use the chat endpoint.
func liveClient(t *testing.T) *kobold.Client {
	t.Helper()
	url := os.Getenv("IPG_KOBOLD_URL")
	if url == "" {
		t.Skip("IPG_KOBOLD_URL not set; skipping live narration test")
	}
	c, err := kobold.New(url)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func TestLiveNarrationStreams(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	in := NarratorInput{
		NarrativeLang: "en",
		Canon:         "- [law] Magic is chaotic\n- [tone] Grim and folkloric",
		Brief:         "A kingdom rots from its capital outward.",
		CharacterName: "Aria",
		Persona:       "A disgraced knight seeking her stolen name.",
		Tags: []rules.Tag{
			{Slug: "sword-training", Label: "sword training", Polarity: 1},
			{Slug: "exhausted", Label: "exhausted", Polarity: -1},
		},
		PlayerInput: "I push open the tavern door and look for the barkeep.",
	}

	var sb strings.Builder
	chunks := 0
	err := NewNarrator(c).Narrate(ctx, in, func(chunk string) error {
		chunks++
		sb.WriteString(chunk)
		return nil
	})
	if err != nil {
		t.Fatalf("Narrate: %v", err)
	}

	got := strings.TrimSpace(sb.String())
	if got == "" {
		t.Fatal("the model returned nothing — the chat template is not being applied")
	}
	if chunks < 2 {
		t.Errorf("only %d chunks; narration is not streaming incrementally", chunks)
	}
	t.Logf("%d chunks, %d chars:\n%s", chunks, len(got), got)
}

// The language directive is the whole localisation strategy for narration: prompts stay
// English, only the output language changes.
func TestLiveNarrationRespectsLanguage(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	in := NarratorInput{
		NarrativeLang: "es",
		Brief:         "Un reino se pudre desde su capital.",
		CharacterName: "Aria",
		PlayerInput:   "Abro la puerta de la taberna.",
	}

	var sb strings.Builder
	if err := NewNarrator(c).Narrate(ctx, in, func(chunk string) error {
		sb.WriteString(chunk)
		return nil
	}); err != nil {
		t.Fatalf("Narrate: %v", err)
	}

	got := strings.TrimSpace(sb.String())
	if got == "" {
		t.Fatal("no output")
	}
	// Not a language classifier: just a signal that Spanish was attempted at all. Reported
	// rather than failed, since prose quality in a second language is model-dependent.
	spanishHints := []string{" el ", " la ", " los ", " las ", " de ", " que ", " se ", " un ", " una "}
	hits := 0
	lower := strings.ToLower(" " + got + " ")
	for _, h := range spanishHints {
		if strings.Contains(lower, h) {
			hits++
		}
	}
	if hits < 2 {
		t.Errorf("output does not look like Spanish (%d markers); the directive may be ignored by this model:\n%s", hits, got)
	}
	t.Logf("es narration:\n%s", got)
}

// Aborting must stop consumption promptly, since it backs the Stop button.
func TestLiveNarrationAborts(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	in := NarratorInput{
		NarrativeLang: "en",
		CharacterName: "Aria",
		PlayerInput:   "Describe the whole kingdom in exhaustive detail.",
	}

	start := time.Now()
	chunks := 0
	err := NewNarrator(c).Narrate(ctx, in, func(string) error {
		chunks++
		if chunks == 2 {
			cancel()
		}
		return nil
	})
	elapsed := time.Since(start)

	if err == nil {
		t.Log("stream finished before the abort landed; not a failure")
	}
	if elapsed > 90*time.Second {
		t.Errorf("abort took %v", elapsed)
	}
	t.Logf("stopped after %d chunks in %v (err: %v)", chunks, elapsed, err)
}
