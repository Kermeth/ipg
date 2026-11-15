package llm

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Live tests run against a real server and skip unless IPG_LLM_URL is set, so the default
// `go test ./internal/...` stays hermetic and offline:
//
//	IPG_LLM_URL=http://localhost:5001 go test ./internal/llm/ -run Live -v
//
// IPG_LLM_KEY, IPG_LLM_MODEL and IPG_LLM_EMBED_MODEL are optional, for hosted endpoints.
func liveClient(t *testing.T) *Client {
	t.Helper()
	base := os.Getenv("IPG_LLM_URL")
	if base == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	c, err := New(Config{
		BaseURL:    base,
		APIKey:     os.Getenv("IPG_LLM_KEY"),
		ChatModel:  os.Getenv("IPG_LLM_MODEL"),
		EmbedModel: os.Getenv("IPG_LLM_EMBED_MODEL"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestLiveProbe(t *testing.T) {
	c := liveClient(t)
	info, err := c.Probe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("models=%v kobold=%v version=%s maxCtx=%d embeddings=%v dims=%d embedModel=%s embedErr=%s",
		info.Models, info.Kobold, info.Version, info.MaxContext,
		info.Embeddings, info.EmbedDims, info.EmbedModel, info.EmbedErrorCode)
	if len(info.Models) == 0 {
		t.Error("server lists no models")
	}
}

func TestLiveChatStream(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	chunks := 0
	start := time.Now()
	res, err := c.ChatStream(ctx, ChatRequest{
		Messages: []Message{
			{Role: RoleSystem, Content: "You are a terse narrator."},
			{Role: RoleUser, Content: "Describe a tavern in one sentence."},
		},
		MaxTokens: 80,
	}, func(string) error { chunks++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d chunks in %s, finish=%q: %q", chunks, time.Since(start).Round(time.Millisecond), res.FinishReason, res.Text)
	if strings.TrimSpace(res.Text) == "" {
		t.Error("empty reply")
	}
}

func TestLiveEmbed(t *testing.T) {
	c := liveClient(t)
	emb, err := c.Embed(context.Background(), []string{"the tavern is loud", "a quiet library"})
	if err != nil {
		t.Skipf("no embeddings on this server: %v", err)
	}
	t.Logf("model=%s dims=%d", emb.Model, len(emb.Vectors[0]))
}

// TestLiveBannedPhrases checks KoboldCpp's phrase ban through the chat endpoint the app uses:
// the model is told to write two phrases, once freely and once with them banned. The ban was
// also measured ignoring case ("A MIX OF" blocked "a mix of" on 1.124.2).
func TestLiveBannedPhrases(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	info, err := c.Probe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Kobold {
		t.Skip("phrase bans are KoboldCpp's")
	}
	temp := 0.0
	ask := func(extra map[string]any) string {
		res, err := c.ChatStream(ctx, ChatRequest{
			Messages: []Message{
				{Role: RoleUser, Content: "Write two sentences about a woman alone in a cold house at night. The first sentence must start with exactly: \"A shiver ran down her spine\". The second must contain the words \"a mix of fear and longing\"."},
			},
			MaxTokens: 120,
			Samplers:  Samplers{Temperature: &temp},
			Extra:     extra,
		}, func(string) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		return res.Text
	}
	free := ask(nil)
	banned := ask(map[string]any{"banned_tokens": []string{"shiver ran down her spine", "a mix of"}})
	t.Logf("free:   %q", free)
	t.Logf("banned: %q", banned)
	low := strings.ToLower(banned)
	if strings.Contains(low, "a mix of") {
		t.Error(`"a mix of" got through the ban`)
	}
	if strings.Contains(low, "shiver ran down her spine") {
		t.Error(`"shiver ran down her spine" got through the ban`)
	}
}
