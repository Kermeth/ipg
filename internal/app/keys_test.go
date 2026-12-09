package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/secret"
)

// A saved key is sealed in the live setting and in its profile's slot, and still reaches the
// server.
func TestSavedKeyIsSealed(t *testing.T) {
	if !secret.Supported() {
		t.Skip("no sealing on this OS")
	}
	s, ctx := newSettingsService(t)
	var auth string
	srv := fakeEndpoint(t, &auth)
	const key = "sk-or-v1-secret"
	if _, err := s.SaveConnection(ctx, ConnectionInput{BaseURL: srv.URL, APIKey: key}); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer "+key {
		t.Fatalf("server got %q", auth)
	}
	for _, k := range []string{keyAPIKey, keyProfilePrefix + ProfileLocal} {
		raw, _ := s.st.Setting(ctx, k, "")
		if raw == "" || strings.Contains(raw, key) {
			t.Fatalf("%s stored %q", k, raw)
		}
	}
	// A restart reads it back.
	s2 := NewSettingsService(s.st)
	if err := s2.ServiceStartup(ctx, applicationOptions()); err != nil {
		t.Fatal(err)
	}
	if c := s2.llmClient(); c == nil || c.Config().APIKey != key {
		t.Fatalf("after restart: %+v", c)
	}
	// The screen is told how it is kept, never the key.
	got, err := s2.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.KeyStorage == "" || got.KeyStorage == secret.SchemePlain || got.KeyLost {
		t.Fatalf("settings = %+v", got)
	}
}

// Settings says when a key is plain text (no keyring could seal it), and says nothing about
// storage with no key.
func TestKeyStorageReported(t *testing.T) {
	s, ctx := newSettingsService(t)
	got, err := s.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.KeyStorage != "" {
		t.Fatalf("no key, storage %q", got.KeyStorage)
	}
	if err := s.st.SetSetting(ctx, keyAPIKey, "sk-plain"); err != nil {
		t.Fatal(err)
	}
	if got, err = s.GetSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if got.KeyStorage != secret.SchemePlain || !got.HasAPIKey || got.KeyLost {
		t.Fatalf("plain key: %+v", got)
	}
}

// Keys stored in plain text by an older build are sealed at startup and keep working.
func TestPlainKeysAreSealedAtStartup(t *testing.T) {
	if !secret.Supported() {
		t.Skip("no sealing on this OS")
	}
	s, ctx := newSettingsService(t)
	slot, _ := json.Marshal(storedProfile{BaseURL: openRouterURL, APIKey: "sk-old", ChatModel: "m"})
	for k, v := range map[string]string{
		keyBaseURL:                           openRouterURL,
		keyAPIKey:                            "sk-old",
		keyProfilePrefix + ProfileOpenRouter: string(slot),
		keyProfile:                           ProfileOpenRouter,
	} {
		if err := s.st.SetSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ServiceStartup(ctx, applicationOptions()); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{keyAPIKey, keyProfilePrefix + ProfileOpenRouter} {
		if raw, _ := s.st.Setting(ctx, k, ""); strings.Contains(raw, "sk-old") {
			t.Fatalf("%s still plain: %q", k, raw)
		}
	}
	if c := s.llmClient(); c == nil || c.Config().APIKey != "sk-old" {
		t.Fatalf("live client lost the key: %+v", c)
	}
	// Nor does the plain text linger in the file or its WAL (secure_delete, checkpoint).
	var seq int
	var name, file string
	if err := s.st.DB().QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &file); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{file, file + "-wal"} {
		if raw, err := os.ReadFile(f); err == nil && bytes.Contains(raw, []byte("sk-old")) {
			t.Fatalf("%s still holds the plain key", filepath.Base(f))
		}
	}
	cfg, err := s.profileConfig(ctx, ProfileOpenRouter)
	if err != nil || cfg.APIKey != "sk-old" {
		t.Fatalf("profile slot: %+v, %v", cfg, err)
	}
}

// A key sealed for another account reads as none, and Settings says it was lost.
func TestUnreadableKeyIsReportedLost(t *testing.T) {
	s, ctx := newSettingsService(t)
	if err := s.st.SetSetting(ctx, keyAPIKey, "dpapi:v1:AAAA"); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.HasAPIKey || !got.KeyLost || got.KeyStorage != secret.SchemeDPAPI {
		t.Fatalf("settings = %+v", got)
	}
	if got.Version == "" {
		t.Error("no version")
	}
}
