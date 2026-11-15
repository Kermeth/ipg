package app

import "testing"

// Each profile keeps its own key and models: switching to OpenRouter and back to local loses
// neither, and the key never returns over the bridge.
func TestProfilesKeepTheirOwnConnection(t *testing.T) {
	s, ctx := newSettingsService(t)
	var auth string
	local := fakeEndpoint(t, &auth)

	if got, _ := s.GetSettings(ctx); got.Profile != ProfileLocal {
		t.Fatalf("fresh install profile = %q", got.Profile)
	}
	if _, err := s.SaveConnection(ctx, ConnectionInput{BaseURL: local.URL, ChatModel: "kobold-m"}); err != nil {
		t.Fatal(err)
	}

	// OpenRouter: the address is fixed whatever the screen sends.
	if _, err := s.SwitchProfile(ctx, ProfileOpenRouter); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveConnection(ctx, ConnectionInput{Profile: ProfileOpenRouter, BaseURL: "http://elsewhere", APIKey: "sk-or", ChatModel: "google/gemma"}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetSettings(ctx)
	if got.Profile != ProfileOpenRouter || got.BaseURL != openRouterURL || !got.HasAPIKey || got.ChatModel != "google/gemma" {
		t.Fatalf("openrouter = %+v", got)
	}

	// Back to local: its own address and model, no key.
	st, err := s.SwitchProfile(ctx, ProfileLocal)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetSettings(ctx)
	if !st.Connected || got.BaseURL != local.URL || got.HasAPIKey || got.ChatModel != "kobold-m" || auth != "" {
		t.Fatalf("local = %+v status=%+v auth=%q", got, st, auth)
	}

	// And to OpenRouter again: the key came along.
	if _, err := s.SwitchProfile(ctx, ProfileOpenRouter); err != nil {
		t.Fatal(err)
	}
	if c := s.llmClient(); c == nil || c.Config().APIKey != "sk-or" || c.Config().ChatModel != "google/gemma" {
		t.Fatalf("openrouter client after switching back = %+v", c)
	}

	// A custom profile never saved starts empty: no client, an error to show, nothing lost.
	st, err = s.SwitchProfile(ctx, ProfileCustom)
	if err != nil {
		t.Fatal(err)
	}
	if st.Connected || st.ErrorCode == "" || s.llmClient() != nil {
		t.Fatalf("empty custom = %+v", st)
	}
	if _, err := s.SwitchProfile(ctx, "nope"); err == nil {
		t.Error("an unknown profile should be refused")
	}
}

// A connection saved before profiles belongs to the profile its address names.
func TestProfileOfOldConnection(t *testing.T) {
	for url, want := range map[string]string{
		"http://localhost:5001":      ProfileLocal,
		"http://127.0.0.1:1234":      ProfileLocal,
		"https://openrouter.ai/api":  ProfileOpenRouter,
		"http://192.168.1.20:5001":   ProfileCustom,
		"https://api.example.com/v1": ProfileCustom,
		"":                           ProfileCustom,
	} {
		if got := profileOf(url); got != want {
			t.Errorf("profileOf(%q) = %q, want %q", url, got, want)
		}
	}
}
