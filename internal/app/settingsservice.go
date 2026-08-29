package app

import (
	"context"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/apperr"
	"ipg/internal/kobold"
	"ipg/internal/store"
)

// Settings keys.
const (
	keyEndpoint = "kobold.endpoint"
	keyUILang   = "ui.lang"

	defaultEndpoint = "http://localhost:5001"
	defaultUILang   = "en"
)

// Settings is the app-level configuration surfaced to the UI.
type Settings struct {
	Endpoint string `json:"endpoint"`
	UILang   string `json:"uiLang"`
}

// ConnectionStatus reports whether KoboldCpp is reachable and what it is serving.
//
// Failure is returned as data, not as an error: an unreachable server is an ordinary state
// the settings screen renders, and ErrorCode keeps translation on the frontend where it
// belongs. Only programmer errors come back as a Go error.
type ConnectionStatus struct {
	Connected  bool   `json:"connected"`
	Endpoint   string `json:"endpoint"`
	Model      string `json:"model"`
	MaxContext int    `json:"maxContext"`
	Version    string `json:"version"`
	Embeddings bool   `json:"embeddings"`
	ErrorCode  string `json:"errorCode"`
}

// SettingsService owns app configuration and the live KoboldCpp client.
type SettingsService struct {
	st *store.Store

	mu     sync.RWMutex
	client *kobold.Client

	// The last Health answer, and which client gave it. Health is THREE sequential HTTP
	// round trips (kobold.Client.Health) behind a 5s deadline, and PlayView.View called it
	// uncached — so every turn, retry, edit, delete, travel, presence toggle and pace change
	// paid for it, on the tail of the request, after the last token, which is exactly where
	// the player reads a pause as the app still working. With an endpoint that is wrong
	// rather than merely quiet it was worse than three round trips: it was up to five seconds
	// of timeout on the end of every one of those actions.
	//
	// Keyed on the client pointer as well as the clock so a SetEndpoint cannot be answered
	// from the previous server's cache, which is the one staleness a user would actually be
	// looking at when it mattered.
	info     kobold.Info
	infoErr  error
	infoAt   time.Time
	infoFrom *kobold.Client
}

// healthTTL is how long a Health answer stands before it is asked again.
//
// Sized against a turn rather than against a clock: a turn is ~10s, so this is a handful of
// them, and the cost of being wrong is small in both directions. A server that has died reports
// connected for up to a minute — but the player learns it died from their own turn failing,
// which is immediate and specific, not from a status pill going grey. A server that has come
// back reports unreachable for up to a minute, and the settings screen's own button is a forced
// refresh for exactly that.
const healthTTL = 60 * time.Second

// NewSettingsService builds the service over an open store.
func NewSettingsService(st *store.Store) *SettingsService {
	return &SettingsService{st: st}
}

// ServiceStartup restores the saved endpoint and builds the client.
// Wails calls this in registration order with a context live for the app's lifetime.
func (s *SettingsService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	endpoint, err := s.st.Setting(ctx, keyEndpoint, defaultEndpoint)
	if err != nil {
		return err
	}
	// A bad saved endpoint must not prevent the app from starting: the user needs the
	// settings screen precisely in order to fix it.
	if c, err := kobold.New(endpoint); err == nil {
		s.mu.Lock()
		s.client = c
		s.mu.Unlock()
	}
	return nil
}

// koboldClient returns the current KoboldCpp client, or nil when the endpoint is unusable.
// Sibling services take the client from here so a settings change is picked up everywhere.
func (s *SettingsService) koboldClient() *kobold.Client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.client
}

// serverInfo answers what the server is serving, from cache when it is fresh.
//
// The read path for anything that wants the model name, the context window or simply whether
// KoboldCpp is up, on a schedule it does not control — PlayView.View above all. Callers that
// need the truth right now (SetEndpoint, CheckConnection) call probe directly, which refreshes
// this on the way past.
func (s *SettingsService) serverInfo(ctx context.Context) (kobold.Info, error) {
	c := s.koboldClient()
	if c == nil {
		return kobold.Info{}, apperr.New(apperr.CodeInvalidEndpoint, "no endpoint configured")
	}

	s.mu.RLock()
	fresh := s.infoFrom == c && time.Since(s.infoAt) < healthTTL
	info, infoErr := s.info, s.infoErr
	s.mu.RUnlock()
	if fresh {
		return info, infoErr
	}

	info, infoErr = c.Health(ctx)
	s.rememberHealth(c, info, infoErr)
	return info, infoErr
}

// rememberHealth stores an answer, successful or not. A failure is cached like a success on
// purpose: a wrong endpoint is the case where the uncached probe hurt most, since every call
// spent the full 5s deadline before reporting what the last one already knew.
func (s *SettingsService) rememberHealth(c *kobold.Client, info kobold.Info, err error) {
	s.mu.Lock()
	s.info, s.infoErr, s.infoAt, s.infoFrom = info, err, time.Now(), c
	s.mu.Unlock()
}

// GetSettings returns the persisted configuration.
func (s *SettingsService) GetSettings(ctx context.Context) (Settings, error) {
	endpoint, err := s.st.Setting(ctx, keyEndpoint, defaultEndpoint)
	if err != nil {
		return Settings{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	lang, err := s.st.Setting(ctx, keyUILang, defaultUILang)
	if err != nil {
		return Settings{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	return Settings{Endpoint: endpoint, UILang: lang}, nil
}

// SetUILanguage persists the interface language. Unlike a campaign's narrative language,
// this is global and may change at any time.
func (s *SettingsService) SetUILanguage(ctx context.Context, lang string) error {
	if lang == "" {
		return apperr.New(apperr.CodeInvalidInput, "language is empty")
	}
	if err := s.st.SetSetting(ctx, keyUILang, lang); err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	return nil
}

// SetEndpoint persists a new endpoint and immediately reports connectivity.
//
// The endpoint is saved even when unreachable, so the user can configure the app before
// starting KoboldCpp.
func (s *SettingsService) SetEndpoint(ctx context.Context, endpoint string) (ConnectionStatus, error) {
	c, err := kobold.New(endpoint)
	if err != nil {
		return ConnectionStatus{Endpoint: endpoint, ErrorCode: apperr.CodeOf(err)}, nil
	}
	if err := s.st.SetSetting(ctx, keyEndpoint, c.Endpoint()); err != nil {
		return ConnectionStatus{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	s.mu.Lock()
	s.client = c
	s.mu.Unlock()

	return s.probe(ctx, c), nil
}

// CheckConnection probes the configured server.
func (s *SettingsService) CheckConnection(ctx context.Context) (ConnectionStatus, error) {
	c := s.koboldClient()
	if c == nil {
		return ConnectionStatus{ErrorCode: apperr.CodeInvalidEndpoint}, nil
	}
	return s.probe(ctx, c), nil
}

// probe asks the server directly and refreshes the cache with what it says. This is the
// forced-refresh path: the settings screen's button, and saving a new endpoint.
func (s *SettingsService) probe(ctx context.Context, c *kobold.Client) ConnectionStatus {
	info, err := c.Health(ctx)
	s.rememberHealth(c, info, err)
	if err != nil {
		return ConnectionStatus{Endpoint: c.Endpoint(), ErrorCode: apperr.CodeOf(err)}
	}
	return ConnectionStatus{
		Connected:  true,
		Endpoint:   c.Endpoint(),
		Model:      info.Model,
		MaxContext: info.MaxContext,
		Version:    info.Version,
		Embeddings: info.Embeddings,
	}
}
