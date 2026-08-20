// Package kobold talks to a user-run KoboldCpp server.
//
// The server holds ONE model and generates SEQUENTIALLY (--multiuser only queues, up to 5).
// Callers must therefore serialise their own work: the four agents are one model wearing
// four hats, never four things happening at once.
package kobold

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ipg/internal/apperr"
)

// Client is a KoboldCpp HTTP client. Safe for concurrent use, but see the package note:
// the server itself is sequential.
type Client struct {
	base string
	http *http.Client
}

// New builds a client for a base URL such as http://localhost:5001.
func New(endpoint string) (*Client, error) {
	e := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if e == "" {
		return nil, apperr.New(apperr.CodeInvalidEndpoint, "endpoint is empty")
	}
	u, err := url.Parse(e)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, apperr.New(apperr.CodeInvalidEndpoint, "not an absolute URL: %q", endpoint)
	}
	return &Client{
		base: e,
		// No global timeout: a generation legitimately runs for minutes on local
		// hardware. Cancellation is the caller's ctx, or Abort.
		http: &http.Client{},
	}, nil
}

// Endpoint returns the configured base URL.
func (c *Client) Endpoint() string { return c.base }

// Info describes the connected server.
type Info struct {
	Model      string `json:"model"`
	MaxContext int    `json:"maxContext"`
	Version    string `json:"version"`
	Embeddings bool   `json:"embeddings"` // whether an embeddings model is loaded
}

// Health probes the server and reports what it is serving. Used by the settings screen and
// at startup; deliberately short-deadlined so a wrong URL fails fast.
func (c *Client) Health(ctx context.Context) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var info Info

	var model struct {
		Result string `json:"result"`
	}
	if err := c.getJSON(ctx, "/api/v1/model", &model); err != nil {
		return info, err
	}
	info.Model = strings.TrimPrefix(model.Result, "koboldcpp/")

	var maxCtx struct {
		Value int `json:"value"`
	}
	if err := c.getJSON(ctx, "/api/extra/true_max_context_length", &maxCtx); err != nil {
		return info, err
	}
	info.MaxContext = maxCtx.Value

	// /api/extra/version doubles as the capability report, and is the ONLY reliable
	// source for embeddings support: POST /api/extra/embeddings answers 200 with
	// {"model":"inactive"} and an empty vector when no embeddings model is loaded, so
	// probing that route reports a false positive. Verified against KoboldCpp 1.119.
	//
	// An older build lacking this route is still usable; embeddings then stay off and
	// retrieval falls back to FTS5, which is the safe direction to fail.
	var ver struct {
		Version    string `json:"version"`
		LLM        bool   `json:"llm"`
		Embeddings bool   `json:"embeddings"`
	}
	if err := c.getJSON(ctx, "/api/extra/version", &ver); err == nil {
		info.Version = ver.Version
		info.Embeddings = ver.Embeddings
	}
	return info, nil
}

// TokenCount measures text with the loaded model's tokenizer. Prompt budgeting depends on
// this rather than on character-count guesses.
func (c *Client) TokenCount(ctx context.Context, text string) (int, error) {
	var out struct {
		Value int `json:"value"`
	}
	if err := c.postJSON(ctx, "/api/extra/tokencount",
		map[string]any{"prompt": text}, &out); err != nil {
		return 0, err
	}
	return out.Value, nil
}

// Request is a generation request. Grammar constrains output to a GBNF grammar, which is how
// every structured agent response is kept parseable.
type Request struct {
	Prompt       string   `json:"prompt"`
	Memory       string   `json:"memory,omitempty"` // persistent context, injected each call
	MaxLength    int      `json:"max_length,omitempty"`
	MaxContext   int      `json:"max_context_length,omitempty"`
	Temperature  float64  `json:"temperature,omitempty"`
	TopP         float64  `json:"top_p,omitempty"`
	TopK         int      `json:"top_k,omitempty"`
	RepPen       float64  `json:"rep_pen,omitempty"`
	StopSequence []string `json:"stop_sequence,omitempty"` // server caps this at 16
	Grammar      string   `json:"grammar,omitempty"`
	GenKey       string   `json:"genkey,omitempty"` // lets Abort target this generation
}

// Generate runs a blocking generation.
func (c *Client) Generate(ctx context.Context, req Request) (string, error) {
	var out struct {
		Results []struct {
			Text string `json:"text"`
		} `json:"results"`
	}
	if err := c.postJSON(ctx, "/api/v1/generate", req, &out); err != nil {
		return "", err
	}
	if len(out.Results) == 0 {
		return "", apperr.New(apperr.CodeKoboldBadResponse, "no results in response")
	}
	return out.Results[0].Text, nil
}

// Stream runs a generation, calling onChunk for each chunk of text as it arrives.
// Returning an error from onChunk stops consumption. Used for narration so the first words
// land fast.
//
// Despite the wire field being named "token", a frame carries a multi-token chunk of text
// (a leading blank line plus "The tavern" arrived as a single frame against 1.119).
// Never treat one callback as one token.
func (c *Client) Stream(ctx context.Context, req Request, onChunk func(string) error) error {
	body, err := json.Marshal(req)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.base+"/api/extra/generate/stream", bytes.NewReader(body))
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return apperr.Wrap(apperr.CodeKoboldUnreachable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return apperr.New(apperr.CodeKoboldBadStatus, "stream: %s", resp.Status)
	}

	// SSE: blank-line-separated records of "data: {...}" lines.
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var ev struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			continue // tolerate keep-alives and unknown event shapes
		}
		// The final frame is {"token":"","finish_reason":"stop"}; nothing to emit.
		if ev.Token == "" {
			continue
		}
		if err := onChunk(ev.Token); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		if ctx.Err() != nil {
			return apperr.New(apperr.CodeKoboldAborted, "stream cancelled")
		}
		return apperr.Wrap(apperr.CodeKoboldBadResponse, err)
	}
	return nil
}

// Abort stops the in-flight generation. genkey may be empty to abort whatever is running.
func (c *Client) Abort(ctx context.Context, genkey string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	payload := map[string]any{}
	if genkey != "" {
		payload["genkey"] = genkey
	}
	var out struct {
		Success bool `json:"success"`
	}
	return c.postJSON(ctx, "/api/extra/abort", payload, &out)
}

// JSONToGrammar converts a JSON schema to GBNF using the server. Availability varies by
// KoboldCpp version, so callers must be ready to fall back to a static grammar.
func (c *Client) JSONToGrammar(ctx context.Context, schema string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var out struct {
		Result string `json:"result"`
	}
	if err := c.postJSON(ctx, "/api/extra/json_to_grammar",
		map[string]any{"schema": json.RawMessage(schema)}, &out); err != nil {
		return "", err
	}
	return out.Result, nil
}

// ---------------------------------------------------------------- transport

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, err)
	}
	return c.do(req, out)
}

func (c *Client) postJSON(ctx context.Context, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(body))
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, err)
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req, out)
}

func (c *Client) do(req *http.Request, out any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return apperr.New(apperr.CodeKoboldAborted, "request cancelled")
		}
		return apperr.Wrap(apperr.CodeKoboldUnreachable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return apperr.New(apperr.CodeKoboldBadStatus, "%s %s: %s",
			req.Method, req.URL.Path, strings.TrimSpace(string(snippet)))
	}
	if out == nil {
		io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return apperr.New(apperr.CodeKoboldBadResponse, "decoding %s: %v", req.URL.Path, err)
	}
	return nil
}
