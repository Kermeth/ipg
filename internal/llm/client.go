// Package llm talks to an OpenAI-compatible endpoint: KoboldCpp locally, or anything else that
// serves /v1/chat/completions, /v1/embeddings and /v1/models.
//
// A local server holds ONE model and generates sequentially, so callers serialise their own
// work through internal/session. Nothing here assumes KoboldCpp, but when the server turns out
// to be KoboldCpp (its /api/extra/version answers) a few extras light up: the real context
// window, the model's own tokeniser, and GBNF grammars.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"ipg/internal/apperr"
	"ipg/internal/trace"
)

// Config is what a client is built from. Models may be empty, in which case the request omits
// the field and the server uses whatever it has loaded, which is the KoboldCpp case.
type Config struct {
	BaseURL    string
	APIKey     string
	ChatModel  string
	EmbedModel string
}

// Client is safe for concurrent use; the server it talks to may not be.
type Client struct {
	cfg  Config
	v1   string // base + "/v1"
	root string // base without "/v1", where KoboldCpp's /api/extra routes live
	http *http.Client

	// sees caches what the model list said about each model's inputs (see listedVision).
	// A model's modalities do not change, and OpenRouter's list runs to hundreds of
	// kilobytes, so it is read once per client. Failed listings are not cached.
	seesMu sync.Mutex
	sees   map[string]bool

	// openRouter is set for openrouter.ai, where a thinking model's reasoning counts against
	// max_tokens: GLM 5.3 flash spent a whole 700-token reply thinking and wrote no content
	// ("length", empty). Each model's thinking is planned from the model list (thinkingFor).
	openRouter bool
	thinkMu    sync.Mutex
	thinks     map[string]thinkPlan
}

// New validates the base URL and builds a client. The URL may be given with or without a
// trailing /v1: "http://localhost:5001" and "https://api.example.com/v1" both work.
func New(cfg Config) (*Client, error) {
	root, err := normaliseBase(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	cfg.BaseURL = root
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.ChatModel = strings.TrimSpace(cfg.ChatModel)
	cfg.EmbedModel = strings.TrimSpace(cfg.EmbedModel)
	host := ""
	if u, err := url.Parse(root); err == nil {
		host = strings.ToLower(u.Hostname())
	}
	return &Client{
		cfg:        cfg,
		v1:         root + "/v1",
		root:       root,
		openRouter: host == "openrouter.ai" || strings.HasSuffix(host, ".openrouter.ai"),
		// No global timeout: a generation legitimately runs for minutes on local hardware.
		// Cancellation is the caller's ctx.
		http: &http.Client{},
	}, nil
}

// normaliseBase trims whitespace, trailing slashes and a trailing /v1.
func normaliseBase(raw string) (string, error) {
	e := strings.TrimRight(strings.TrimSpace(raw), "/")
	if e == "" {
		return "", apperr.New(apperr.CodeInvalidEndpoint, "endpoint is empty")
	}
	u, err := url.Parse(e)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", apperr.New(apperr.CodeInvalidEndpoint, "not an absolute http(s) URL: %q", raw)
	}
	e = strings.TrimSuffix(e, "/v1")
	return strings.TrimRight(e, "/"), nil
}

// Config returns the configuration the client was built with, base URL normalised.
func (c *Client) Config() Config { return c.cfg }

// ---------------------------------------------------------------- models

// Models lists the ids the server offers. KoboldCpp lists the one loaded model (and the
// embeddings model, when one is loaded, under its own id).
func (c *Client) Models(ctx context.Context) ([]string, error) {
	listed, err := c.listModels(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(listed))
	for _, m := range listed {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

// EmbedModels lists the embedding models a server offers apart from its chat models.
// OpenRouter keeps them out of /v1/models, in /v1/embeddings/models; most servers have no
// such route, which is an error here and an empty list on Info.
func (c *Client) EmbedModels(ctx context.Context) ([]string, error) {
	var out struct {
		Data []listedModel `json:"data"`
	}
	if err := c.getJSON(ctx, c.v1+"/embeddings/models", &out); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(out.Data))
	for _, m := range out.Data {
		if m.ID != "" {
			ids = append(ids, m.ID)
		}
	}
	return ids, nil
}

// listedModel is one entry of /v1/models. Architecture is OpenRouter's: it lists what each
// model takes in ("text", "image", ...). Other servers leave it out.
type listedModel struct {
	ID string `json:"id"`
	// ContextLength is OpenRouter's: the model's whole window.
	ContextLength int `json:"context_length"`
	Architecture  struct {
		InputModalities []string `json:"input_modalities"`
	} `json:"architecture"`
	// Reasoning is OpenRouter's: whether the model thinks, whether it must, and the efforts it
	// takes. A model listed without it does not reason.
	Reasoning *struct {
		Mandatory        bool     `json:"mandatory"`
		SupportedEfforts []string `json:"supported_efforts"`
	} `json:"reasoning"`
}

func (c *Client) listModels(ctx context.Context) ([]listedModel, error) {
	var out struct {
		Data []listedModel `json:"data"`
	}
	if err := c.getJSON(ctx, c.v1+"/models", &out); err != nil {
		return nil, err
	}
	kept := out.Data[:0]
	for _, m := range out.Data {
		if m.ID != "" {
			kept = append(kept, m)
		}
	}
	return kept, nil
}

// visionIn says whether the model list declares that the model in use takes images: the
// configured chat model, or the only model listed when none is configured. A model the list
// does not name, or names without modalities, does not see.
func (c *Client) visionIn(listed []listedModel) bool {
	model := c.cfg.ChatModel
	if model == "" {
		if len(listed) != 1 {
			return false
		}
		model = listed[0].ID
	}
	for _, m := range listed {
		if m.ID != model {
			continue
		}
		for _, in := range m.Architecture.InputModalities {
			if strings.EqualFold(strings.TrimSpace(in), "image") {
				return true
			}
		}
		return false
	}
	return false
}

// HostedContext caps the window used on OpenRouter. Its models take up to a million tokens, and
// every reply is paid by the prompt's length.
const HostedContext = 32768

// hostedContext is the configured model's listed window, capped; zero when the list does not say.
func (c *Client) hostedContext(listed []listedModel) int {
	for _, m := range listed {
		if m.ID == c.cfg.ChatModel {
			return min(m.ContextLength, HostedContext)
		}
	}
	return 0
}

// listedVision asks the model list, once per client and model, whether the model in use
// takes images. A failed listing is false and is asked again next time.
func (c *Client) listedVision(ctx context.Context) bool {
	key := c.cfg.ChatModel
	c.seesMu.Lock()
	sees, known := c.sees[key]
	c.seesMu.Unlock()
	if known {
		return sees
	}
	listed, err := c.listModels(ctx)
	if err != nil {
		return false
	}
	sees = c.visionIn(listed)
	c.seesMu.Lock()
	if c.sees == nil {
		c.sees = map[string]bool{}
	}
	c.sees[key] = sees
	c.seesMu.Unlock()
	c.learnThinking(listed)
	return sees
}

// ---------------------------------------------------------------- embeddings

// Embedding is one batch answer.
type Embedding struct {
	Model   string
	Vectors [][]float32 // same order as the input
}

// Embed returns one vector per input, in input order.
//
// An EMPTY vector is reported as ERR_NO_EMBEDDINGS rather than returned: KoboldCpp answers
// 200 with "model":"inactive" and empty vectors when no embeddings model is loaded, so the
// status code says nothing about capability.
func (c *Client) Embed(ctx context.Context, inputs []string) (Embedding, error) {
	chars := 0
	for _, in := range inputs {
		chars += len(in)
	}
	end := trace.Span(trace.OpEmbed, trace.N("inputs", len(inputs)), trace.N("chars", chars))
	emb, err := c.embed(ctx, inputs)
	dims := 0
	if len(emb.Vectors) > 0 {
		dims = len(emb.Vectors[0])
	}
	end(err, trace.N("dims", dims))
	return emb, err
}

func (c *Client) embed(ctx context.Context, inputs []string) (Embedding, error) {
	if len(inputs) == 0 {
		return Embedding{}, nil
	}
	req := map[string]any{"input": inputs}
	if c.cfg.EmbedModel != "" {
		req["model"] = c.cfg.EmbedModel
	}
	var out struct {
		Model string `json:"model"`
		Data  []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := c.postJSON(ctx, c.v1+"/embeddings", req, &out); err != nil {
		return Embedding{}, err
	}
	if out.Model == "inactive" {
		return Embedding{}, apperr.New(apperr.CodeNoEmbeddings, "server reports no embeddings model")
	}
	if len(out.Data) != len(inputs) {
		return Embedding{}, apperr.New(apperr.CodeLLMBadResponse,
			"embeddings: %d vectors for %d inputs", len(out.Data), len(inputs))
	}
	vecs := make([][]float32, len(inputs))
	dims := -1
	for _, d := range out.Data {
		if d.Index < 0 || d.Index >= len(vecs) || vecs[d.Index] != nil {
			return Embedding{}, apperr.New(apperr.CodeLLMBadResponse, "embeddings: bad index %d", d.Index)
		}
		if len(d.Embedding) == 0 {
			return Embedding{}, apperr.New(apperr.CodeNoEmbeddings, "server returned an empty vector")
		}
		if dims >= 0 && len(d.Embedding) != dims {
			return Embedding{}, apperr.New(apperr.CodeLLMBadResponse, "embeddings: mixed dimensions")
		}
		dims = len(d.Embedding)
		vecs[d.Index] = d.Embedding
	}
	return Embedding{Model: out.Model, Vectors: vecs}, nil
}

// ---------------------------------------------------------------- probing

// Info describes the connected server. Everything beyond Models is best-effort.
type Info struct {
	Models []string `json:"models"`
	// Kobold is true when /api/extra/version answered, which unlocks the extras below.
	Kobold  bool   `json:"kobold"`
	Version string `json:"version"`
	// MaxContext is the window a prompt may fill when the preset sets none: what KoboldCpp has
	// loaded, or on OpenRouter the model's own, up to HostedContext. Zero when unknown.
	MaxContext int `json:"maxContext"`
	// Vision is true only when the server says the model reads images: KoboldCpp with a
	// vision projector loaded, or a model list that declares "image" among the model's
	// input modalities (OpenRouter). Servers that do not say read as false: images are never
	// sent on a guess.
	Vision bool `json:"vision"`
	// EmbedModels are the embedding models listed apart from Models (OpenRouter's
	// /v1/embeddings/models); empty when the server has no such list.
	EmbedModels []string `json:"embedModels"`
	// Embeddings is known only from an actual embed call: see Embed.
	Embeddings     bool   `json:"embeddings"`
	EmbedDims      int    `json:"embedDims"`
	EmbedModel     string `json:"embedModel"`
	EmbedErrorCode string `json:"embedErrorCode"`
}

// Probe asks what the server serves. A failure to list models is the connection failing; a
// failure to embed is recorded on Info and is not an error, since chat works without it.
func (c *Client) Probe(ctx context.Context) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var info Info
	listed, err := c.listModels(ctx)
	if err != nil {
		return info, err
	}
	for _, m := range listed {
		info.Models = append(info.Models, m.ID)
	}
	// OpenRouter lists its models to anyone, so the list says nothing about the key. Only a
	// refusal counts: any other failure of this route is not the connection failing.
	if c.openRouter {
		if err := c.getJSON(ctx, c.v1+"/key", nil); apperr.CodeOf(err) == apperr.CodeLLMAuth {
			return info, err
		}
	}

	var ver struct {
		Version string `json:"version"`
		Vision  bool   `json:"vision"`
	}
	if err := c.getJSON(ctx, c.root+"/api/extra/version", &ver); err == nil && ver.Version != "" {
		info.Kobold = true
		info.Version = ver.Version
		info.Vision = ver.Vision
		var maxCtx struct {
			Value int `json:"value"`
		}
		if err := c.getJSON(ctx, c.root+"/api/extra/true_max_context_length", &maxCtx); err == nil {
			info.MaxContext = maxCtx.Value
		}
	} else {
		info.Vision = c.visionIn(listed)
		if c.openRouter {
			info.MaxContext = c.hostedContext(listed)
		}
		if ids, err := c.EmbedModels(ctx); err == nil {
			info.EmbedModels = ids
		}
	}

	emb, err := c.Embed(ctx, []string{"ping"})
	if err != nil {
		info.EmbedErrorCode = apperr.CodeOf(err)
	} else {
		info.Embeddings = true
		info.EmbedDims = len(emb.Vectors[0])
		info.EmbedModel = emb.Model
	}
	return info, nil
}

// Vision asks the server whether the model reads images. KoboldCpp says so in
// /api/extra/version, asked now and uncached, since it may have restarted without its
// projector. Any other server is asked through its model list (OpenRouter declares each
// model's input modalities), cached per model by listedVision. Any failure, or a server that
// does not say, is false.
func (c *Client) Vision(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var ver struct {
		Version string `json:"version"`
		Vision  bool   `json:"vision"`
	}
	if c.getJSON(ctx, c.root+"/api/extra/version", &ver) == nil && ver.Version != "" {
		return ver.Vision
	}
	if ctx.Err() != nil {
		return false
	}
	return c.listedVision(ctx)
}

// TokenCount measures text with the loaded model's tokenizer when the server is KoboldCpp,
// and falls back to Estimate otherwise. The bool reports whether the count is exact.
func (c *Client) TokenCount(ctx context.Context, text string) (int, bool) {
	var out struct {
		Value int `json:"value"`
	}
	if err := c.postJSON(ctx, c.root+"/api/extra/tokencount", map[string]any{"prompt": text}, &out); err == nil && out.Value > 0 {
		return out.Value, true
	}
	return Estimate(text), false
}

// Estimate approximates a token count at 3.5 characters a token. Measured English prose runs
// nearer 4.5 on common tokenisers, so this over-counts, which is the safe direction for a
// budget: a prompt that fits by this measure fits for real.
func Estimate(text string) int {
	n := len([]rune(text))
	return (n*2 + 6) / 7
}

// ---------------------------------------------------------------- transport

func (c *Client) newRequest(ctx context.Context, method, u string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	return req, nil
}

func (c *Client) getJSON(ctx context.Context, u string, out any) error {
	req, err := c.newRequest(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	return c.do(req, out)
}

func (c *Client) postJSON(ctx context.Context, u string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, err)
	}
	req, err := c.newRequest(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	return c.do(req, out)
}

// send performs the request and maps transport and status failures to codes. The caller owns
// the returned body.
func (c *Client) send(req *http.Request) (*http.Response, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			if errors.Is(req.Context().Err(), context.DeadlineExceeded) {
				return nil, apperr.New(apperr.CodeLLMUnreachable, "%s %s: timed out", req.Method, req.URL.Path)
			}
			return nil, apperr.New(apperr.CodeLLMAborted, "request cancelled")
		}
		return nil, apperr.Wrap(apperr.CodeLLMUnreachable, err)
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	defer resp.Body.Close()
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	code := apperr.CodeLLMBadStatus
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		code = apperr.CodeLLMAuth
	}
	e := apperr.New(code, "%s %s: %s: %s", req.Method, req.URL.Path, resp.Status,
		strings.TrimSpace(string(snippet)))
	e.Status = resp.StatusCode
	return nil, e
}

func (c *Client) do(req *http.Request, out any) error {
	resp, err := c.send(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return apperr.New(apperr.CodeLLMBadResponse, "decoding %s: %v", req.URL.Path, err)
	}
	return nil
}
