package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

func newSettingsService(t *testing.T) (*SettingsService, context.Context) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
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
	if got.BaseURL != defaultBaseURL || got.HasAPIKey || got.UILang != defaultUILang {
		t.Errorf("defaults = %+v", got)
	}
	if s.llmClient() == nil {
		t.Error("the default endpoint should yield a client at startup")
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
