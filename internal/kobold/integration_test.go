package kobold

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Live checks against a real KoboldCpp. Skipped unless IPG_KOBOLD_URL is set, so the
// normal `go test ./internal/...` run stays hermetic:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/kobold/ -run Live -v
//
// These exist because the fake-server tests encode what the docs say, and the real server
// has already disagreed once: it answers /api/extra/embeddings with 200 and an empty
// vector when no embeddings model is loaded.
func liveClient(t *testing.T) *Client {
	t.Helper()
	url := os.Getenv("IPG_KOBOLD_URL")
	if url == "" {
		t.Skip("IPG_KOBOLD_URL not set; skipping live KoboldCpp test")
	}
	c, err := New(url)
	if err != nil {
		t.Fatalf("New(%q): %v", url, err)
	}
	return c
}

func TestLiveHealth(t *testing.T) {
	c := liveClient(t)
	info, err := c.Health(context.Background())
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if info.Model == "" {
		t.Error("no model reported")
	}
	if strings.HasPrefix(info.Model, "koboldcpp/") {
		t.Errorf("model %q still carries the koboldcpp/ prefix", info.Model)
	}
	if info.MaxContext <= 0 {
		t.Errorf("maxContext %d", info.MaxContext)
	}
	t.Logf("model=%s context=%d version=%s embeddings=%v",
		info.Model, info.MaxContext, info.Version, info.Embeddings)
}

func TestLiveTokenCount(t *testing.T) {
	c := liveClient(t)
	n, err := c.TokenCount(context.Background(), "The bandit reels back in shock.")
	if err != nil {
		t.Fatalf("TokenCount: %v", err)
	}
	// Exact tokenisation is model-specific; only sanity matters here.
	if n < 3 || n > 40 {
		t.Errorf("implausible token count %d", n)
	}
	t.Logf("tokens=%d", n)
}

func TestLiveGenerate(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	out, err := c.Generate(ctx, Request{
		Prompt:      "Reply with exactly one word: ready",
		MaxLength:   8,
		Temperature: 0.1,
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	t.Logf("generated %q", out)
}

// The riskiest path: SSE framing was implemented from documentation. The real server sends
// "event: message" lines, a final frame with an empty token and finish_reason "stop", and
// LF-only line endings.
func TestLiveStream(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	var sb strings.Builder
	tokens := 0
	err := c.Stream(ctx, Request{
		Prompt:      "Continue this sentence in a few words: The bandit reels",
		MaxLength:   16,
		Temperature: 0.1,
	}, func(tok string) error {
		tokens++
		sb.WriteString(tok)
		return nil
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if tokens == 0 {
		t.Fatal("stream produced no tokens — SSE framing is wrong")
	}
	t.Logf("streamed %d tokens: %q", tokens, sb.String())
}
