package llm

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"ipg/internal/apperr"
)

// openRouterFailure is the 200 OpenRouter answers when the model behind it fails.
const openRouterFailure = `{"error":{"code":502,"message":"Provider returned error",` +
	`"metadata":{"provider_name":"Chutes","raw":"{\"detail\":\"upstream timed out\"}"}},"user_id":"u"}`

func TestChatReadsAProviderErrorInA200(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		fmt.Fprint(w, openRouterFailure)
	}}
	srv := f.start(t)
	_, err := client(t, srv, Config{}).Chat(context.Background(), ChatRequest{})
	if apperr.CodeOf(err) != apperr.CodeLLMBadStatus || apperr.StatusOf(err) != 502 {
		t.Fatalf("err = %v, status %d", err, apperr.StatusOf(err))
	}
	for _, want := range []string{"502", "Chutes", "Provider returned error", "upstream timed out"} {
		if !strings.Contains(apperr.DetailOf(err), want) {
			t.Errorf("detail %q lacks %q", apperr.DetailOf(err), want)
		}
	}
}

func TestChatStreamReadsAProviderErrorFrame(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		sse(w, `{"choices":[{"delta":{"content":"Hel"}}]}`,
			`{"error":{"code":429,"message":"Rate limit exceeded"},"choices":[{"delta":{"content":""},"finish_reason":"error"}]}`)
	}}
	srv := f.start(t)
	res, err := client(t, srv, Config{}).ChatStream(context.Background(), ChatRequest{}, func(string) error { return nil })
	if apperr.StatusOf(err) != 429 || !strings.Contains(apperr.DetailOf(err), "Rate limit exceeded") {
		t.Fatalf("err = %v", err)
	}
	if res.Text != "Hel" {
		t.Errorf("text = %q, want what came before the error", res.Text)
	}
}

func TestChatStreamAnsweredWithPlainJSONError(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, openRouterFailure)
	}}
	srv := f.start(t)
	_, err := client(t, srv, Config{}).ChatStream(context.Background(), ChatRequest{}, func(string) error { return nil })
	if apperr.StatusOf(err) != 502 {
		t.Fatalf("err = %v", err)
	}
}

func TestChatStreamEndedWithFinishReasonError(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		sse(w, `{"choices":[{"delta":{"content":""},"finish_reason":"error"}]}`, `[DONE]`)
	}}
	srv := f.start(t)
	_, err := client(t, srv, Config{}).ChatStream(context.Background(), ChatRequest{}, func(string) error { return nil })
	if apperr.CodeOf(err) != apperr.CodeLLMBadStatus || !strings.Contains(err.Error(), "finish_reason error") {
		t.Fatalf("err = %v", err)
	}
}

func TestChatNoChoicesKeepsTheBody(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		fmt.Fprint(w, `{"choices":[],"note":"odd server"}`)
	}}
	srv := f.start(t)
	_, err := client(t, srv, Config{}).Chat(context.Background(), ChatRequest{})
	if apperr.CodeOf(err) != apperr.CodeLLMBadResponse || !strings.Contains(err.Error(), "odd server") {
		t.Fatalf("err = %v", err)
	}
}

func TestHTTPErrorCarriesItsStatus(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"error":{"message":"no capacity"}}`)
	}}
	srv := f.start(t)
	_, err := client(t, srv, Config{}).Chat(context.Background(), ChatRequest{})
	if apperr.StatusOf(err) != 503 || !strings.Contains(err.Error(), "no capacity") {
		t.Fatalf("err = %v", err)
	}
}

func TestProviderErrorShapes(t *testing.T) {
	cases := []struct {
		body   string
		code   string
		status int
		want   string
	}{
		{`{"choices":[{"message":{"content":"hi"}}]}`, "", 0, ""},
		{`{"error":{"code":"context_length_exceeded","message":"too long","type":"invalid_request_error"}}`,
			apperr.CodeLLMBadStatus, 0, "(context_length_exceeded): too long"},
		{`{"error":{"code":401,"message":"No auth credentials found"}}`, apperr.CodeLLMAuth, 401, "401 Unauthorized"},
		{`{"error":{"code":403,"message":"flagged","metadata":{"reasons":["violence"]}}}`,
			apperr.CodeLLMBadStatus, 403, "flagged: violence"},
		{`{"error":{"code":"500","message":"` + strings.Repeat("x", 2000) + `"}}`, apperr.CodeLLMBadStatus, 500, "…"},
	}
	for _, c := range cases {
		e := providerError([]byte(c.body))
		if c.code == "" {
			if e != nil {
				t.Errorf("%s: got %v, want none", c.body, e)
			}
			continue
		}
		if e == nil || e.Code != c.code || e.Status != c.status || !strings.Contains(e.Detail, c.want) {
			t.Errorf("%.60s: got %+v", c.body, e)
		}
		if e != nil && len(e.Detail) > maxErrorText+len("…") {
			t.Errorf("detail not clipped: %d bytes", len(e.Detail))
		}
	}
}
