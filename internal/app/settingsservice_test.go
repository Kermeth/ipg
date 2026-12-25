package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/apperr"
	"ipg/internal/llm"
)

func newSettingsService(t *testing.T) (*SettingsService, context.Context) {
	t.Helper()
	st := openTestStore(t)
	s := NewSettingsService(st)
	ctx := context.Background()
	if err := s.ServiceStartup(ctx, applicationOptions()); err != nil {
		t.Fatal(err)
	}
	return s, ctx
}

// fakeEndpoint answers /v1/models and nothing else, recording the Authorization header.
func fakeEndpoint(t *testing.T, auth *string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*auth = r.Header.Get("Authorization")
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"data":[{"id":"m"}]}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFreshInstallPointsAtLocalKobold(t *testing.T) {
	s, ctx := newSettingsService(t)
	got, err := s.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.BaseURL != defaultBaseURL || got.HasAPIKey || got.UILang != "" {
		t.Errorf("defaults = %+v", got)
	}
	if s.llmClient() == nil {
		t.Error("the default endpoint should yield a client at startup")
	}
}

// With no language saved, only an install without worlds takes the system's: one in use has been
// in English, and an update must not change that.
func TestLanguageOfAnInstallInUse(t *testing.T) {
	s, ctx := newSettingsService(t)
	if _, err := s.st.CreateWorld(ctx, "Varra", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetSettings(ctx); got.UILang != defaultUILang {
		t.Errorf("in use, none saved: %q", got.UILang)
	}
	if err := s.SetUILanguage(ctx, "es"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetSettings(ctx); got.UILang != "es" {
		t.Errorf("saved: %q", got.UILang)
	}
}

func TestOnlyOpenRouterNeedsAModelChosen(t *testing.T) {
	for _, c := range []struct {
		url, model string
		want       bool
	}{
		{openRouterURL, "", true},
		{openRouterURL, "google/gemma", false},
		{defaultBaseURL, "", false},
		{"https://api.example.com", "", false},
	} {
		if got := needsModel(llm.Config{BaseURL: c.url, ChatModel: c.model}); got != c.want {
			t.Errorf("needsModel(%q, %q) = %v", c.url, c.model, got)
		}
	}
}

// The key is write-only from the UI's point of view, and a blank field keeps it.
func TestAPIKeyIsKeptClearedAndNeverReturned(t *testing.T) {
	s, ctx := newSettingsService(t)
	var auth string
	srv := fakeEndpoint(t, &auth)

	st, err := s.SaveConnection(ctx, ConnectionInput{BaseURL: srv.URL + "/v1/", APIKey: "sk-1", ChatModel: " m "})
	if err != nil {
		t.Fatal(err)
	}
	if !st.Connected || auth != "Bearer sk-1" {
		t.Fatalf("status=%+v auth=%q", st, auth)
	}
	got, _ := s.GetSettings(ctx)
	if !got.HasAPIKey || got.BaseURL != srv.URL || got.ChatModel != "m" {
		t.Errorf("after save = %+v (URL should be normalised, model trimmed)", got)
	}

	// Saving again with the field blank keeps the key.
	if _, err := s.SaveConnection(ctx, ConnectionInput{BaseURL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer sk-1" {
		t.Errorf("blank field dropped the key: auth=%q", auth)
	}

	if _, err := s.SaveConnection(ctx, ConnectionInput{BaseURL: srv.URL, ClearAPIKey: true}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetSettings(ctx); got.HasAPIKey || auth != "" {
		t.Errorf("clear did not clear: %+v auth=%q", got, auth)
	}
}

func TestInvalidURLIsReportedAndNotSaved(t *testing.T) {
	s, ctx := newSettingsService(t)
	st, err := s.SaveConnection(ctx, ConnectionInput{BaseURL: "localhost:5001"})
	if err != nil {
		t.Fatal(err)
	}
	if st.Connected || st.ErrorCode != apperr.CodeInvalidEndpoint {
		t.Errorf("status = %+v", st)
	}
	if got, _ := s.GetSettings(ctx); got.BaseURL != defaultBaseURL {
		t.Errorf("an invalid URL replaced the saved one: %q", got.BaseURL)
	}
}

func TestUnreachableIsAStateNotAnError(t *testing.T) {
	s, ctx := newSettingsService(t)
	var auth string
	srv := fakeEndpoint(t, &auth)
	url := srv.URL
	srv.Close()

	st, err := s.SaveConnection(ctx, ConnectionInput{BaseURL: url})
	if err != nil {
		t.Fatalf("an unreachable server must come back as data: %v", err)
	}
	if st.Connected || st.ErrorCode != apperr.CodeLLMUnreachable {
		t.Errorf("status = %+v", st)
	}
	// Saved anyway, so the app can be configured before the server starts.
	if got, _ := s.GetSettings(ctx); got.BaseURL != url {
		t.Errorf("saved URL = %q", got.BaseURL)
	}
}

func applicationOptions() application.ServiceOptions { return application.ServiceOptions{} }

// A screen's status read must not probe again once an answer is known: the probe sends an
// embedding, and KoboldCpp serves one request at a time, so a stale cache made the Memory
// tab wait behind a background generation.
func TestKnownServerInfoNeverReprobes(t *testing.T) {
	s, ctx := newSettingsService(t)
	var auth string
	srv := fakeEndpoint(t, &auth)
	var probes int
	counting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probes++
		srv.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(counting.Close)
	if _, err := s.SaveConnection(ctx, ConnectionInput{BaseURL: counting.URL, ChatModel: "m"}); err != nil {
		t.Fatal(err)
	}
	// No answer for this client yet: it probes once.
	s.mu.Lock()
	s.infoAt = time.Time{}
	s.mu.Unlock()
	probes = 0
	if _, err := s.knownServerInfo(ctx); err != nil {
		t.Fatal(err)
	}
	if probes == 0 {
		t.Fatal("no known answer, yet nothing was asked")
	}
	// An answer far older than healthTTL is still what a screen shows.
	s.mu.Lock()
	s.infoAt = time.Now().Add(-10 * healthTTL)
	s.mu.Unlock()
	probes = 0
	if _, err := s.knownServerInfo(ctx); err != nil {
		t.Fatal(err)
	}
	if probes != 0 {
		t.Errorf("a stale answer sent %d requests", probes)
	}
}

// The "Connect a model" card waits on this, so it must see a server come and go.
func TestAnswering(t *testing.T) {
	s, ctx := newSettingsService(t)
	var auth string
	srv := fakeEndpoint(t, &auth)
	if _, err := s.SaveConnection(ctx, ConnectionInput{BaseURL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	if !s.Answering(ctx) {
		t.Error("a listening server is not seen")
	}
	srv.Close()
	if s.Answering(ctx) {
		t.Error("a closed server still answers")
	}
}
