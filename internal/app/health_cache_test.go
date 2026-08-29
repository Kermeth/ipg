package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/kobold"
	"ipg/internal/store"
)

// A probe is three HTTP round trips behind a 5s deadline, and PlayView.View asked for one on
// every refresh — after every turn, retry, edit, delete, travel, presence toggle and pace
// change. This is the guard that it now asks once.
//
// Counting REQUESTS rather than calls is the point: Health is /api/v1/model plus
// /api/extra/true_max_context_length plus /api/extra/version, so a regression here is three
// times as expensive as it looks, and on an endpoint that is wrong rather than quiet it is up
// to five seconds of timeout rather than three quick 200s.
func TestServerInfoIsCachedAcrossCalls(t *testing.T) {
	var hits int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&hits, 1)
		switch r.URL.Path {
		case "/api/v1/model":
			fmt.Fprint(w, `{"result":"koboldcpp/test-model"}`)
		case "/api/extra/true_max_context_length":
			fmt.Fprint(w, `{"value":8192}`)
		case "/api/extra/version":
			fmt.Fprint(w, `{"version":"1.119","llm":true,"embeddings":false}`)
		}
	}))
	defer srv.Close()

	s := newSettingsFor(t, srv.URL)
	ctx := context.Background()

	info, err := s.serverInfo(ctx)
	if err != nil {
		t.Fatalf("serverInfo: %v", err)
	}
	if info.Model != "test-model" || info.MaxContext != 8192 {
		t.Fatalf("serverInfo = %+v", info)
	}
	first := atomic.LoadInt64(&hits)
	if first != 3 {
		t.Fatalf("a cold probe made %d requests, want 3", first)
	}

	// Ten more reads, the shape of ten turns' worth of refreshes.
	for range 10 {
		if _, err := s.serverInfo(ctx); err != nil {
			t.Fatalf("cached serverInfo: %v", err)
		}
	}
	if got := atomic.LoadInt64(&hits); got != first {
		t.Errorf("ten cached reads made %d further requests, want 0", got-first)
	}

	// The settings screen's own button must still see the server, not the cache.
	st, err := s.CheckConnection(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.ErrorCode != "" {
		t.Fatalf("CheckConnection reported %q", st.ErrorCode)
	}
	if got := atomic.LoadInt64(&hits); got != first+3 {
		t.Errorf("CheckConnection made %d requests, want 3", got-first)
	}
}

// The cache is keyed on the client as well as the clock, so pointing the app at a different
// server cannot be answered out of the previous one's answer — which is the single moment a
// user is actually looking at this value.
func TestChangingTheEndpointDropsTheCachedHealth(t *testing.T) {
	model := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/model":
				fmt.Fprintf(w, `{"result":"koboldcpp/%s"}`, name)
			case "/api/extra/true_max_context_length":
				fmt.Fprint(w, `{"value":4096}`)
			case "/api/extra/version":
				fmt.Fprint(w, `{"version":"1.119","llm":true}`)
			}
		}))
	}
	a, b := model("first"), model("second")
	defer a.Close()
	defer b.Close()

	s := newSettingsFor(t, a.URL)
	ctx := context.Background()
	if info, _ := s.serverInfo(ctx); info.Model != "first" {
		t.Fatalf("model = %q", info.Model)
	}
	if _, err := s.SetEndpoint(ctx, b.URL); err != nil {
		t.Fatal(err)
	}
	if info, _ := s.serverInfo(ctx); info.Model != "second" {
		t.Errorf("after SetEndpoint the cache still answered for the old server")
	}
}

// With no endpoint at all the answer is a coded state rather than an exception, matching what
// PlayView.View rendered before the cache existed.
func TestServerInfoWithNoClientIsACode(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	s := NewSettingsService(st)
	if _, err := s.serverInfo(context.Background()); apperr.CodeOf(err) != apperr.CodeInvalidEndpoint {
		t.Errorf("CodeOf = %q, want %q", apperr.CodeOf(err), apperr.CodeInvalidEndpoint)
	}
}

func newSettingsFor(t *testing.T, endpoint string) *SettingsService {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	c, err := kobold.New(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSettingsService(st)
	s.client = c
	return s
}
