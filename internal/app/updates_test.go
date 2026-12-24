package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

func TestUpdatesAskOnlyWhenTurnedOn(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	s := NewSettingsService(st)
	asked, answer, fail := 0, "999.0.0", error(nil)
	s.latestRelease = func(context.Context) (string, error) { asked++; return answer, fail }

	if got, err := s.DailyUpdateCheck(ctx); err != nil || got.Check != "" || asked != 0 {
		t.Fatalf("before the user was asked: %+v, %v, %d requests", got, err, asked)
	}
	s.SetUpdateCheck(ctx, false)
	if got, _ := s.DailyUpdateCheck(ctx); got.Check != "off" || asked != 0 {
		t.Fatalf("off: %+v, %d requests", got, asked)
	}
	// What a screen reads first never waits for GitHub.
	if got, _ := s.SetUpdateCheck(ctx, true); got.Check != "on" || asked != 0 {
		t.Fatalf("turning it on: %+v, %d requests", got, asked)
	}
	if s.Updates(ctx); asked != 0 {
		t.Fatalf("Updates asked %d times", asked)
	}
	got, err := s.DailyUpdateCheck(ctx)
	if err != nil || got.Newer != "999.0.0" || asked != 1 {
		t.Fatalf("on: %+v, %v, %d requests", got, err, asked)
	}
	if got, _ := s.DailyUpdateCheck(ctx); got.Newer != "999.0.0" || asked != 1 {
		t.Errorf("the same day: %+v, %d requests", got, asked)
	}
	// A day later, with no answer: silence, and the last one stands.
	st.SetSetting(ctx, keyUpdateAt, "0")
	fail = errors.New("offline")
	for range 2 { // the failure counts as the day's check
		if got, err := s.DailyUpdateCheck(ctx); err != nil || got.Newer != "999.0.0" || asked != 2 {
			t.Errorf("offline: %+v, %v, %d requests", got, err, asked)
		}
	}
	if _, err := s.CheckUpdates(ctx); apperr.CodeOf(err) != apperr.CodeUpdateCheck {
		t.Errorf("the button offline: %v", err)
	}
	fail, answer = nil, "0.0.1"
	if got, err := s.CheckUpdates(ctx); err != nil || got.Newer != "" {
		t.Errorf("an older release: %+v, %v", got, err)
	}
}

func TestVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.10.0", "0.9.9", true}, {"0.3.0", "0.3.0", false}, {"0.3.0", "0.3.1", false}, {"1.0.0", "0.9.0", true}, {"", "0.3.0", false}, {"1.0.0-beta", "0.3.0", false}} {
		if got := newerVersion(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
	if v, err := parseRelease(strings.NewReader(`{"tag_name":"v0.4.0","html_url":"x"}`)); err != nil || v != "0.4.0" {
		t.Errorf("parseRelease = %q, %v", v, err)
	}
	for _, bad := range []string{`{}`, `{"tag_name":"<b>"}`, `no`} {
		if _, err := parseRelease(strings.NewReader(bad)); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
}
