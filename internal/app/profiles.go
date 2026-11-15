package app

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/llm"
	"ipg/internal/secret"
)

// Connection profiles: a quick switch between a local server, OpenRouter and an endpoint of
// the user's own. Each profile keeps its own address, key and models, so switching never
// loses the OpenRouter key or the local model. The llm.* keys stay the live connection (what
// startup and every call read); a profile's slot is a copy written on every save, read back
// on a switch.
const (
	ProfileLocal      = "local"
	ProfileOpenRouter = "openrouter"
	ProfileCustom     = "custom"

	keyProfile       = "llm.profile"
	keyProfilePrefix = "llm.profile."

	// openRouterURL is OpenRouter's root, as llm.New normalises it (no /v1).
	openRouterURL = "https://openrouter.ai/api"
)

// storedProfile is a profile's slot. The key is sealed like llm.apiKey (keys.go).
type storedProfile struct {
	BaseURL    string `json:"baseUrl"`
	APIKey     string `json:"apiKey"`
	ChatModel  string `json:"chatModel"`
	EmbedModel string `json:"embedModel"`
}

func validProfile(id string) bool {
	return id == ProfileLocal || id == ProfileOpenRouter || id == ProfileCustom
}

// profileOf names the profile an address belongs to, for a connection saved before profiles.
func profileOf(baseURL string) string {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return ProfileCustom
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "openrouter.ai" || strings.HasSuffix(host, ".openrouter.ai"):
		return ProfileOpenRouter
	case host == "localhost" || host == "127.0.0.1" || host == "::1":
		return ProfileLocal
	}
	return ProfileCustom
}

// activeProfile is the profile the live connection belongs to.
func (s *SettingsService) activeProfile(ctx context.Context) (string, error) {
	id, err := s.st.Setting(ctx, keyProfile, "")
	if err != nil {
		return "", apperr.Wrap(apperr.CodeStorage, err)
	}
	if validProfile(id) {
		return id, nil
	}
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return "", err
	}
	return profileOf(cfg.BaseURL), nil
}

// profileConfig reads a profile's slot. A profile never saved starts from its own address,
// except the active one, which is the live connection (a connection saved before profiles).
func (s *SettingsService) profileConfig(ctx context.Context, id string) (llm.Config, error) {
	raw, err := s.st.Setting(ctx, keyProfilePrefix+id, "")
	if err != nil {
		return llm.Config{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	var p storedProfile
	if raw != "" && json.Unmarshal([]byte(raw), &p) == nil {
		key, _ := openKey(p.APIKey)
		cfg := llm.Config{BaseURL: p.BaseURL, APIKey: key, ChatModel: p.ChatModel, EmbedModel: p.EmbedModel}
		if id == ProfileOpenRouter {
			cfg.BaseURL = openRouterURL
		}
		return cfg, nil
	}
	if active, err := s.activeProfile(ctx); err != nil {
		return llm.Config{}, err
	} else if active == id {
		return s.loadConfig(ctx)
	}
	switch id {
	case ProfileLocal:
		return llm.Config{BaseURL: defaultBaseURL}, nil
	case ProfileOpenRouter:
		return llm.Config{BaseURL: openRouterURL}, nil
	}
	return llm.Config{}, nil
}

// useConfig writes cfg as the live connection and profile id's slot, and swaps the client.
// An unusable address is still saved (a custom profile starts empty): the client is then
// nil and the status says why, as at startup.
func (s *SettingsService) useConfig(ctx context.Context, id string, cfg llm.Config) (ConnectionStatus, error) {
	c, newErr := llm.New(cfg)
	if newErr == nil {
		cfg = c.Config()
	}
	sealed, err := secret.Seal(cfg.APIKey)
	if err != nil {
		return ConnectionStatus{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	slot, _ := json.Marshal(storedProfile{BaseURL: cfg.BaseURL, APIKey: sealed, ChatModel: cfg.ChatModel, EmbedModel: cfg.EmbedModel})
	for _, kv := range [][2]string{
		{keyBaseURL, cfg.BaseURL},
		{keyAPIKey, sealed},
		{keyChatModel, cfg.ChatModel},
		{keyEmbedModel, cfg.EmbedModel},
		{keyProfilePrefix + id, string(slot)},
		{keyProfile, id},
	} {
		if err := s.st.SetSetting(ctx, kv[0], kv[1]); err != nil {
			return ConnectionStatus{}, apperr.Wrap(apperr.CodeStorage, err)
		}
	}
	s.mu.Lock()
	s.client = c
	s.mu.Unlock()
	if newErr != nil {
		return ConnectionStatus{BaseURL: cfg.BaseURL, ErrorCode: apperr.CodeOf(newErr)}, nil
	}
	return s.probe(ctx, c), nil
}

// SwitchProfile makes a profile the live connection, with what it last saved, and reports
// whether its server answers.
func (s *SettingsService) SwitchProfile(ctx context.Context, id string) (ConnectionStatus, error) {
	if !validProfile(id) {
		return ConnectionStatus{}, apperr.New(apperr.CodeInvalidInput, "unknown profile")
	}
	cfg, err := s.profileConfig(ctx, id)
	if err != nil {
		return ConnectionStatus{}, err
	}
	return s.useConfig(ctx, id, cfg)
}
