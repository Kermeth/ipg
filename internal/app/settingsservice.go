package app

import (
	"context"
	"ipg/internal/trace"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/apperr"
	"ipg/internal/buildinfo"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/secret"
	"ipg/internal/store"
)

// Settings keys.
const (
	keyBaseURL    = "llm.baseUrl"
	keyAPIKey     = "llm.apiKey"
	keyChatModel  = "llm.chatModel"
	keyEmbedModel = "llm.embedModel"
	keyUILang     = "ui.lang"
	keyCapture    = "debug.capture"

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
	// UILang is the interface language, or "" on a first launch: the screen then takes the
	// system's and saves it.
	UILang string `json:"uiLang"`
	// Profile is the connection profile in use: local, openrouter or custom.
	Profile string `json:"profile"`
	// KeyLost: a key is stored but does not open here (the database came from another account
	// or machine, or the keyring holding its seal is locked or was reset), so it has to be
	// entered again.
	KeyLost bool `json:"keyLost"`
	// KeyStorage is how the stored key is kept, for the screen to say so: "dpapi" (sealed for
	// the Windows account), "keyring" (sealed with a key in the desktop keyring), "plain" (no
	// keyring could seal it, so it is plain text), or "" when no key is stored. With KeyLost it
	// is the scheme that failed to open.
	KeyStorage string `json:"keyStorage"`
	// Version is the app's version, with the commit when the build carries one.
	Version string `json:"version"`
}

// ConnectionInput is what the settings screen saves. An empty APIKey keeps the stored one,
// so the field can stay blank on every later visit; ClearAPIKey removes it.
type ConnectionInput struct {
	BaseURL     string `json:"baseUrl"`
	APIKey      string `json:"apiKey"`
	ClearAPIKey bool   `json:"clearApiKey"`
	ChatModel   string `json:"chatModel"`
	EmbedModel  string `json:"embedModel"`
	// Profile is the profile saved to; empty means the one in use. OpenRouter's address is
	// fixed, so BaseURL is ignored for it.
	Profile string `json:"profile"`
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
	// latestRelease asks for the latest version; nil is GitHub (tests answer themselves).
	latestRelease func(context.Context) (string, error)

	mu     sync.RWMutex
	client *llm.Client

	// The last Probe answer, and which client gave it. A probe is several round trips plus an
	// embedding call, so anything reading it on its own schedule reads the cache. Keyed on the
	// client pointer so a saved change is never answered from the old server.
	info     llm.Info
	infoErr  error
	infoAt   time.Time
	infoFrom *llm.Client

	// rec keeps the model's answers for the replay bench, while the user has it on.
	rec *capture.Recorder
}

// healthTTL is how long a probe answer stands before it is asked again. The settings screen's
// button is a forced refresh, so a server that came back is never more than one click away.
const healthTTL = 60 * time.Second

// NewSettingsService builds the service over an open store.
func NewSettingsService(st *store.Store) *SettingsService {
	return &SettingsService{st: st, rec: capture.New("", 0)}
}

// SetCaptureDir says where captured model answers go (main sets it beside the database).
// A function, not a method, so Wails does not bind it.
// A release build (captureBuild false) ignores it: it never keeps answers.
func SetCaptureDir(s *SettingsService, dir string) {
	if !captureBuild {
		dir = ""
	}
	s.rec = capture.New(dir, capture.DefaultKeep)
}

// ServiceStartup restores the saved connection and builds the client. A bad saved endpoint
// must not prevent startup: the settings screen is where it gets fixed.
func (s *SettingsService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	// A key that cannot be sealed now stays as it was and still works; the next start tries
	// again. Never a reason not to start.
	_ = s.sealStoredKeys(ctx)
	s.traceKeys(ctx)
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return err
	}
	if c, err := llm.New(cfg); err == nil {
		s.mu.Lock()
		s.client = c
		s.mu.Unlock()
	}
	if on, err := s.st.Setting(ctx, keyCapture, ""); err == nil {
		s.rec.SetOn(on == "1")
	}
	if on, err := s.st.Setting(ctx, keyTraceDetailed, ""); err == nil {
		trace.SetDetailed(on == "1")
	}
	return nil
}

// loadConfig reads the stored connection settings, the key opened.
func (s *SettingsService) loadConfig(ctx context.Context) (llm.Config, error) {
	cfg, _, err := s.loadStored(ctx)
	return cfg, err
}

// loadStored reads the stored connection settings, and says whether a stored key failed to
// open (it then reads as no key).
func (s *SettingsService) loadStored(ctx context.Context) (llm.Config, bool, error) {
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
			return llm.Config{}, false, apperr.Wrap(apperr.CodeStorage, err)
		}
		*f.dst = v
	}
	var lost bool
	cfg.APIKey, lost = openKey(cfg.APIKey)
	return cfg, lost, nil
}

// llmClient returns the current client, or nil when the endpoint is unusable. Sibling services
// take it from here so a settings change is picked up everywhere. Unexported on purpose: Wails
// binds every exported method, and the model client is not frontend API.
func (s *SettingsService) llmClient() *llm.Client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.client
}

// modelName is the chat model in use for the record: the configured one, else the first the
// server listed when last probed. It never probes.
func (s *SettingsService) modelName() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.client != nil {
		if m := s.client.Config().ChatModel; m != "" {
			return m
		}
	}
	if s.infoFrom == s.client && len(s.info.Models) > 0 {
		return s.info.Models[0]
	}
	return ""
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
	info, infoErr = probeTraced(ctx, c)
	s.remember(c, info, infoErr)
	return info, infoErr
}

// knownServerInfo is the last probe answer for the current client, however old, probing only
// when there is none. It is for what a screen merely shows: a probe sends a one-word
// embedding, and KoboldCpp serves one request at a time, so once serverInfo's answer went
// stale a screen load waited behind whatever was generating (the Memory tab sat empty for
// half a minute during a background run).
func (s *SettingsService) knownServerInfo(ctx context.Context) (llm.Info, error) {
	c := s.llmClient()
	s.mu.RLock()
	known := c != nil && s.infoFrom == c && !s.infoAt.IsZero()
	info, infoErr := s.info, s.infoErr
	s.mu.RUnlock()
	if known {
		return info, infoErr
	}
	return s.serverInfo(ctx)
}

// vision says the model reads images (KoboldCpp with a vision projector loaded, or a model
// list that declares image input, as OpenRouter's does), asked now rather than from the
// probe cache: KoboldCpp may have been restarted without its projector a moment ago. Any doubt, a failed request included, is no: images are never sent on a guess.
func (s *SettingsService) vision(ctx context.Context) bool {
	c := s.llmClient()
	return c != nil && c.Vision(ctx)
}

// CanSee tells the screen whether to offer reading a character's look from their portrait.
func (s *SettingsService) CanSee(ctx context.Context) bool { return s.vision(ctx) }

// probeTraced asks what the server serves and traces the answer: the kind of server, the
// model it names, its context and abilities, never the URL beyond host and port.
func probeTraced(ctx context.Context, c *llm.Client) (llm.Info, error) {
	cfg := c.Config()
	end := trace.Span(trace.OpProbe, trace.Host("host", cfg.BaseURL))
	info, err := c.Probe(ctx)
	model := cfg.ChatModel
	if model == "" && len(info.Models) > 0 {
		model = info.Models[0]
	}
	end(err, trace.B("kobold", info.Kobold), trace.Env("version", info.Version),
		trace.Env("model", model), trace.N("models", len(info.Models)),
		trace.N("maxContext", info.MaxContext), trace.B("vision", info.Vision),
		trace.B("embeddings", info.Embeddings), trace.N("embedDims", info.EmbedDims),
		trace.Env("embedModel", info.EmbedModel), trace.ErrCode("embedCode", info.EmbedErrorCode),
		trace.B("apiKey", cfg.APIKey != ""))
	return info, err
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
	cfg, lost, err := s.loadStored(ctx)
	if err != nil {
		return Settings{}, err
	}
	lang, err := s.uiLang(ctx)
	if err != nil {
		return Settings{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	profile, err := s.activeProfile(ctx)
	if err != nil {
		return Settings{}, err
	}
	raw, err := s.st.Setting(ctx, keyAPIKey, "")
	if err != nil {
		return Settings{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	return Settings{
		Profile:    profile,
		BaseURL:    cfg.BaseURL,
		HasAPIKey:  cfg.APIKey != "",
		ChatModel:  cfg.ChatModel,
		EmbedModel: cfg.EmbedModel,
		UILang:     lang,
		KeyLost:    lost,
		KeyStorage: secret.Scheme(raw),
		Version:    buildinfo.String(),
	}, nil
}

// uiLang is the saved interface language. With none saved, an install that has worlds has been
// used in English and stays so; a new one reads as "" and starts in the system's language.
func (s *SettingsService) uiLang(ctx context.Context) (string, error) {
	lang, err := s.st.Setting(ctx, keyUILang, "")
	if err != nil || lang != "" {
		return lang, err
	}
	worlds, err := s.st.Worlds(ctx)
	if err != nil || len(worlds) == 0 {
		return "", err
	}
	return defaultUILang, nil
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
	id := in.Profile
	if id == "" {
		active, err := s.activeProfile(ctx)
		if err != nil {
			return ConnectionStatus{}, err
		}
		id = active
	}
	if !validProfile(id) {
		return ConnectionStatus{}, apperr.New(apperr.CodeInvalidInput, "unknown profile")
	}
	stored, err := s.profileConfig(ctx, id)
	if err != nil {
		return ConnectionStatus{}, err
	}
	cfg := llm.Config{
		BaseURL:    in.BaseURL,
		APIKey:     stored.APIKey,
		ChatModel:  in.ChatModel,
		EmbedModel: in.EmbedModel,
	}
	if id == ProfileOpenRouter {
		cfg.BaseURL = openRouterURL
	}
	switch {
	case in.ClearAPIKey:
		cfg.APIKey = ""
	case strings.TrimSpace(in.APIKey) != "":
		cfg.APIKey = in.APIKey
	}

	if _, err := llm.New(cfg); err != nil {
		return ConnectionStatus{BaseURL: in.BaseURL, ErrorCode: apperr.CodeOf(err)}, nil
	}
	return s.useConfig(ctx, id, cfg)
}

// CheckConnection probes the configured server, bypassing the cache.
func (s *SettingsService) CheckConnection(ctx context.Context) (ConnectionStatus, error) {
	c := s.llmClient()
	if c == nil {
		return ConnectionStatus{ErrorCode: apperr.CodeInvalidEndpoint}, nil
	}
	return s.probe(ctx, c), nil
}

// Answering says whether anything listens at the model server's address: one bare connection,
// no request, no trace line. The "Connect a model" card asks it every few seconds while the
// player waits for their model to load, and only a yes is worth CheckConnection's full probe.
func (s *SettingsService) Answering(ctx context.Context) bool {
	c := s.llmClient()
	if c == nil {
		return false
	}
	u, err := url.Parse(c.Config().BaseURL)
	if err != nil || u.Hostname() == "" {
		return false
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// probe asks the server directly and refreshes the cache.
func (s *SettingsService) probe(ctx context.Context, c *llm.Client) ConnectionStatus {
	info, err := probeTraced(ctx, c)
	s.remember(c, info, err)
	st := ConnectionStatus{BaseURL: c.Config().BaseURL, Server: info}
	if err != nil {
		st.ErrorCode = apperr.CodeOf(err)
		return st
	}
	if needsModel(c.Config()) {
		st.ErrorCode = apperr.CodeChooseModel
		return st
	}
	st.Connected = true
	return st
}

// needsModel says whether a chat model has to be chosen before the connection is usable.
// OpenRouter serves hundreds: with none named, the account's default (or nothing) would write
// the story. Generation is not refused for it, only the status says so.
func needsModel(cfg llm.Config) bool {
	return cfg.ChatModel == "" && profileOf(cfg.BaseURL) == ProfileOpenRouter
}

// CaptureStatus is the replay bench's state for the settings screen.
type CaptureStatus struct {
	// Available is false when the app has nowhere to keep captures.
	Available bool   `json:"available"`
	On        bool   `json:"on"`
	Dir       string `json:"dir"`
	Records   int    `json:"records"`
	Flagged   int    `json:"flagged"`
}

func (s *SettingsService) captureStatus() CaptureStatus {
	st := CaptureStatus{Available: s.rec.Dir() != "", On: s.rec.On(), Dir: s.rec.Dir()}
	st.Records, st.Flagged = s.rec.Count()
	return st
}

// GetCapture reports whether model answers are being kept, where, and how many there are.
func (s *SettingsService) GetCapture(ctx context.Context) (CaptureStatus, error) {
	return s.captureStatus(), nil
}

// SetCapture turns keeping model answers on or off. They are kept for debugging only, on
// this machine.
func (s *SettingsService) SetCapture(ctx context.Context, on bool) (CaptureStatus, error) {
	if s.rec.Dir() == "" {
		return s.captureStatus(), apperr.New(apperr.CodeInvalidInput, "no capture folder")
	}
	v := "0"
	if on {
		v = "1"
	}
	if err := s.st.SetSetting(ctx, keyCapture, v); err != nil {
		return CaptureStatus{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	s.rec.SetOn(on)
	return s.captureStatus(), nil
}

// ClearCaptures deletes the kept answers, except the ones flagged as wrong.
func (s *SettingsService) ClearCaptures(ctx context.Context) (CaptureStatus, error) {
	if err := s.rec.Clear(); err != nil {
		return s.captureStatus(), apperr.Wrap(apperr.CodeStorage, err)
	}
	return s.captureStatus(), nil
}

// OpenCaptureFolder opens the folder of kept answers in the system's file manager.
func (s *SettingsService) OpenCaptureFolder(ctx context.Context) error {
	dir := s.rec.Dir()
	if dir == "" {
		return apperr.New(apperr.CodeInvalidInput, "no capture folder")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	app := application.Get()
	if app == nil {
		return apperr.New(apperr.CodeInvalidInput, "no window")
	}
	if err := app.Env.OpenFileManager(dir, false); err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	return nil
}
