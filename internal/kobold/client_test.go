package kobold

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ipg/internal/apperr"
)

func TestNewRejectsBadEndpoints(t *testing.T) {
	for _, in := range []string{"", "   ", "localhost:5001", "not a url"} {
		if _, err := New(in); err == nil {
			t.Fatalf("New(%q): expected rejection", in)
		} else if got := apperr.CodeOf(err); got != apperr.CodeInvalidEndpoint {
			t.Fatalf("New(%q): code %s", in, got)
		}
	}
	c, err := New("http://localhost:5001/")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.Endpoint() != "http://localhost:5001" {
		t.Fatalf("trailing slash not trimmed: %q", c.Endpoint())
	}
}

func TestHealthReportsModelAndContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/model":
			fmt.Fprint(w, `{"result":"koboldcpp/Mistral-Nemo-12B"}`)
		case "/api/extra/true_max_context_length":
			fmt.Fprint(w, `{"value":16384}`)
		case "/api/extra/version":
			fmt.Fprint(w, `{"result":"KoboldCpp","version":"1.119","llm":true,"embeddings":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, _ := New(srv.URL)
	info, err := c.Health(context.Background())
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if info.Model != "Mistral-Nemo-12B" {
		t.Errorf("model %q: koboldcpp/ prefix should be stripped", info.Model)
	}
	if info.MaxContext != 16384 {
		t.Errorf("maxContext %d", info.MaxContext)
	}
	if info.Version != "1.119" {
		t.Errorf("version %q", info.Version)
	}
	// A missing embeddings model is normal, not an error: retrieval stays on FTS5.
	if info.Embeddings {
		t.Error("embeddings should be reported unavailable")
	}
}

// Regression: KoboldCpp answers POST /api/extra/embeddings with 200 and an empty vector
// even when no embeddings model is loaded (verified against 1.119), so HTTP status is not
// a capability signal. Only /api/extra/version tells the truth. Probing the route made the
// settings screen claim semantic recall was enabled when it was not.
func TestEmbeddingsProbeIgnoresMisleading200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/model":
			fmt.Fprint(w, `{"result":"koboldcpp/Melody1437-26B"}`)
		case "/api/extra/true_max_context_length":
			fmt.Fprint(w, `{"value":12288}`)
		case "/api/extra/version":
			fmt.Fprint(w, `{"version":"1.119","llm":true,"embeddings":false}`)
		case "/api/extra/embeddings":
			// Exactly what a real server without an embeddings model returns.
			fmt.Fprint(w, `{"object":"list","data":[{"object":"embedding","index":0,`+
				`"embedding":[]}],"model":"inactive"}`)
		}
	}))
	defer srv.Close()

	c, _ := New(srv.URL)
	info, err := c.Health(context.Background())
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if info.Embeddings {
		t.Fatal("reported embeddings available despite version saying otherwise")
	}
}

// The inverse: a loaded embeddings model must switch semantic recall on.
func TestEmbeddingsReportedWhenLoaded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/model":
			fmt.Fprint(w, `{"result":"koboldcpp/Model"}`)
		case "/api/extra/true_max_context_length":
			fmt.Fprint(w, `{"value":8192}`)
		case "/api/extra/version":
			fmt.Fprint(w, `{"version":"1.119","llm":true,"embeddings":true}`)
		}
	}))
	defer srv.Close()

	c, _ := New(srv.URL)
	info, _ := c.Health(context.Background())
	if !info.Embeddings {
		t.Fatal("embeddings should be reported available")
	}
}

func TestHealthUnreachableIsCoded(t *testing.T) {
	// Port 1 on loopback refuses connections immediately.
	c, _ := New("http://127.0.0.1:1")
	if _, err := c.Health(context.Background()); apperr.CodeOf(err) != apperr.CodeKoboldUnreachable {
		t.Fatalf("code %s (err %v)", apperr.CodeOf(err), err)
	}
}

func TestStreamParsesSSETokens(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		// Interleave the shapes a real server emits: named events, keep-alives,
		// an unparseable payload, and a terminator.
		fmt.Fprint(w, "event: message\ndata: {\"token\":\"You \"}\n\n")
		fmt.Fprint(w, ": keep-alive\n\n")
		fmt.Fprint(w, "data: {\"token\":\"land \"}\n\n")
		fmt.Fprint(w, "data: not-json\n\n")
		fmt.Fprint(w, "data: {\"token\":\"hard.\"}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c, _ := New(srv.URL)
	var sb strings.Builder
	err := c.Stream(context.Background(), Request{Prompt: "x"}, func(tok string) error {
		sb.WriteString(tok)
		return nil
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if got := sb.String(); got != "You land hard." {
		t.Fatalf("got %q", got)
	}
}

func TestStreamStopsWhenCallbackErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 100; i++ {
			fmt.Fprintf(w, "data: {\"token\":\"t%d\"}\n\n", i)
		}
	}))
	defer srv.Close()

	c, _ := New(srv.URL)
	seen := 0
	sentinel := fmt.Errorf("stop")
	err := c.Stream(context.Background(), Request{}, func(string) error {
		seen++
		if seen == 3 {
			return sentinel
		}
		return nil
	})
	if err != sentinel {
		t.Fatalf("expected sentinel, got %v", err)
	}
	if seen != 3 {
		t.Fatalf("consumed %d tokens after stop", seen)
	}
}

func TestGenerateAndTokenCount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/generate":
			fmt.Fprint(w, `{"results":[{"text":"the bandit reels"}]}`)
		case "/api/extra/tokencount":
			fmt.Fprint(w, `{"value":42}`)
		}
	}))
	defer srv.Close()

	c, _ := New(srv.URL)
	got, err := c.Generate(context.Background(), Request{Prompt: "x"})
	if err != nil || got != "the bandit reels" {
		t.Fatalf("Generate: %q %v", got, err)
	}
	n, err := c.TokenCount(context.Background(), "x")
	if err != nil || n != 42 {
		t.Fatalf("TokenCount: %d %v", n, err)
	}
}

func TestBadStatusIsCoded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "model still loading", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	c, _ := New(srv.URL)
	_, err := c.Generate(context.Background(), Request{})
	if apperr.CodeOf(err) != apperr.CodeKoboldBadStatus {
		t.Fatalf("code %s (err %v)", apperr.CodeOf(err), err)
	}
}
