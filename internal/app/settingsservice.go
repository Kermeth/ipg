package app

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/apperr"
	"ipg/internal/llm"
	"ipg/internal/store"
)

// Settings keys.
const (
	keyBaseURL    = "llm.baseUrl"
	keyAPIKey     = "llm.apiKey"
	keyChatModel  = "llm.chatModel"
	keyEmbedModel = "llm.embedModel"
	keyUILang     = "ui.lang"

	defaultBaseURL = "http://localhost:5001"
	defaultUILang  = "en"
)

// Settings is the app-level configuration surfaced to the UI. The API key itself never
// crosses back over the bridge once saved: the screen only needs to know one is set.
type Settings struct {
	BaseURL    string `json:"baseUrl"`
	HasAPIKey  bool   `json:"hasApiKey"`
	ChatModel  string `json:"chatModel"`
	EmbedModel string `json:"embedModel"`
	UILang     string `json:"uiLang"`
}

// ConnectionInput is what the settings screen saves. An empty APIKey keeps the stored one,
// so the field can stay blank on every later visit; ClearAPIKey removes it.
type ConnectionInput struct {
	BaseURL     string `json:"baseUrl"`
	APIKey      string `json:"apiKey"`
	ClearAPIKey bool   `json:"clearApiKey"`
	ChatModel   string `json:"chatModel"`
	EmbedModel  string `json:"embedModel"`
}

// ConnectionStatus reports whether the endpoint is reachable and what it serves.
//
// Failure is returned as data, not as an error: an unreachable server is an ordinary state the
// settings screen renders, and ErrorCode keeps translation on the frontend.
type ConnectionStatus struct {
	Connected bool     `json:"connected"`
	BaseURL   string   `json:"baseUrl"`
	Server    llm.Info `json:"server"`
	ErrorCode string   `json:"errorCode"`
}

// SettingsService owns app configuration and the live model client.
type SettingsService struct {
	st *store.Store

	mu     sync.RWMutex
	client *llm.Client

	// The last Probe answer, and which client gave it. A probe is several round trips plus an
	// embedding call, so anything reading it on its own schedule reads the cache. Keyed on the
	// client pointer so a saved change is never answered from the old server.
	info     llm.Info
	infoErr  error
	infoAt   time.Time
	infoFrom *llm.Client
}

// healthTTL is how long a probe answer stands before it is asked again. The settings screen's
// button is a forced refresh, so a server that came back is never more than one click away.
const healthTTL = 60 * time.Second

// NewSettingsService builds the service over an open store.
func NewSettingsService(st *store.Store) *SettingsService {
	return &SettingsService{st: st}
}

// ServiceStartup restores the saved connection and builds the client. A bad saved endpoint
// must not prevent startup: the settings screen is where it gets fixed.
func (s *SettingsService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return err
	}
	if c, err := llm.New(cfg); err == nil {
		s.mu.Lock()
		s.client = c
		s.mu.Unlock()
	}
	return nil
}

// loadConfig reads the stored connection settings.
func (s *SettingsService) loadConfig(ctx context.Context) (llm.Config, error) {
	var cfg llm.Config
	for _, f := range []struct {
		key, def string
		dst      *string
	}{
		{keyBaseURL, defaultBaseURL, &cfg.BaseURL},
		{keyAPIKey, "", &cfg.APIKey},
		{keyChatModel, "", &cfg.ChatModel},
		{keyEmbedModel, "", &cfg.EmbedModel},
	} {
		v, err := s.st.Setting(ctx, f.key, f.def)
		if err != nil {
			return llm.Config{}, apperr.Wrap(apperr.CodeStorage, err)
		}
		*f.dst = v
	}
	return cfg, nil
}

// llmClient returns the current client, or nil when the endpoint is unusable. Sibling services
// take it from here so a settings change is picked up everywhere. Unexported on purpose: Wails
// binds every exported method, and the model client is not frontend API.
func (s *SettingsService) llmClient() *llm.Client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.client
}

// serverInfo answers what the server serves, from cache when it is fresh.
func (s *SettingsService) serverInfo(ctx context.Context) (llm.Info, error) {
	c := s.llmClient()
	if c == nil {
		return llm.Info{}, apperr.New(apperr.CodeInvalidEndpoint, "no endpoint configured")
	}
	s.mu.RLock()
	fresh := s.infoFrom == c && time.Since(s.infoAt) < healthTTL
	info, infoErr := s.info, s.infoErr
	s.mu.RUnlock()
	if fresh {
		return info, infoErr
	}
	info, infoErr = c.Probe(ctx)
	s.remember(c, info, infoErr)
	return info, infoErr
}

// remember stores an answer, failures included: a wrong endpoint is where an uncached probe
// hurts most, since every call spends the full deadline to learn what the last one knew.
func (s *SettingsService) remember(c *llm.Client, info llm.Info, err error) {
	s.mu.Lock()
	s.info, s.infoErr, s.infoAt, s.infoFrom = info, err, time.Now(), c
	s.mu.Unlock()
}

// GetSettings returns the persisted configuration, without the key.
func (s *SettingsService) GetSettings(ctx context.Context) (Settings, error) {
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return Settings{}, err
	}
	lang, err := s.st.Setting(ctx, keyUILang, defaultUILang)
	if err != nil {
		return Settings{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	return Settings{
		BaseURL:    cfg.BaseURL,
		HasAPIKey:  cfg.APIKey != "",
		ChatModel:  cfg.ChatModel,
		EmbedModel: cfg.EmbedModel,
		UILang:     lang,
	}, nil
}

// SetUILanguage persists the interface language. It is global and may change at any time.
func (s *SettingsService) SetUILanguage(ctx context.Context, lang string) error {
	if blank(lang) {
		return apperr.New(apperr.CodeInvalidInput, "language is empty")
	}
	if err := s.st.SetSetting(ctx, keyUILang, lang); err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	return nil
}

// SaveConnection persists the connection settings and immediately reports connectivity.
//
// Saved even when unreachable, so the app can be configured before the server is started. An
// invalid URL is not saved: it is reported on the status and the previous settings stand.
func (s *SettingsService) SaveConnection(ctx context.Context, in ConnectionInput) (ConnectionStatus, error) {
	stored, err := s.loadConfig(ctx)
	if err != nil {
		return ConnectionStatus{}, err
	}
	cfg := llm.Config{
		BaseURL:    in.BaseURL,
		APIKey:     stored.APIKey,
		ChatModel:  in.ChatModel,
		EmbedModel: in.EmbedModel,
	}
	switch {
	case in.ClearAPIKey:
		cfg.APIKey = ""
	case strings.TrimSpace(in.APIKey) != "":
		cfg.APIKey = in.APIKey
	}

	c, err := llm.New(cfg)
	if err != nil {
		return ConnectionStatus{BaseURL: in.BaseURL, ErrorCode: apperr.CodeOf(err)}, nil
	}
	saved := c.Config()
	for key, value := range map[string]string{
		keyBaseURL:    saved.BaseURL,
		keyAPIKey:     saved.APIKey,
		keyChatModel:  saved.ChatModel,
		keyEmbedModel: saved.EmbedModel,
	} {
		if err := s.st.SetSetting(ctx, key, value); err != nil {
			return ConnectionStatus{}, apperr.Wrap(apperr.CodeStorage, err)
		}
	}

	s.mu.Lock()
	s.client = c
	s.mu.Unlock()
	return s.probe(ctx, c), nil
}

// CheckConnection probes the configured server, bypassing the cache.
func (s *SettingsService) CheckConnection(ctx context.Context) (ConnectionStatus, error) {
	c := s.llmClient()
	if c == nil {
		return ConnectionStatus{ErrorCode: apperr.CodeInvalidEndpoint}, nil
	}
	return s.probe(ctx, c), nil
}

// probe asks the server directly and refreshes the cache.
func (s *SettingsService) probe(ctx context.Context, c *llm.Client) ConnectionStatus {
	info, err := c.Probe(ctx)
	s.remember(c, info, err)
	st := ConnectionStatus{BaseURL: c.Config().BaseURL, Server: info}
	if err != nil {
		st.ErrorCode = apperr.CodeOf(err)
		return st
	}
	st.Connected = true
	return st
}
