package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ipg/internal/apperr"
)

// fake is a minimal OpenAI-compatible server. Each test sets only the handlers it needs.
type fake struct {
	models      func(w http.ResponseWriter, r *http.Request)
	chat        func(w http.ResponseWriter, r *http.Request, body map[string]any)
	embed       func(w http.ResponseWriter, r *http.Request, body map[string]any)
	version     string // non-empty makes it look like KoboldCpp
	embedModels string // the /v1/embeddings/models answer; empty is 404
	vision      bool
	maxCtx      int
	tokens      int
	lastAuth    string
	lastBody    map[string]any
	lastPaths   []string
	keyStatus   int // the /v1/key answer (OpenRouter); 0 is 404
}

func (f *fake) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.lastAuth = r.Header.Get("Authorization")
		f.lastPaths = append(f.lastPaths, r.URL.Path)
		var body map[string]any
		if r.Body != nil {
			raw, _ := io.ReadAll(r.Body)
			if len(raw) > 0 {
				_ = json.Unmarshal(raw, &body)
			}
		}
		f.lastBody = body
		switch r.URL.Path {
		case "/v1/models":
			if f.models != nil {
				f.models(w, r)
				return
			}
			fmt.Fprint(w, `{"object":"list","data":[{"id":"koboldcpp/Test-26B"}]}`)
		case "/v1/key":
			if f.keyStatus == 0 {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(f.keyStatus)
		case "/v1/chat/completions":
			if f.chat == nil {
				http.NotFound(w, r)
				return
			}
			f.chat(w, r, body)
		case "/v1/embeddings":
			if f.embed == nil {
				http.NotFound(w, r)
				return
			}
			f.embed(w, r, body)
		case "/v1/embeddings/models":
			if f.embedModels == "" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprint(w, f.embedModels)
		case "/api/extra/version":
			if f.version == "" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, `{"result":"KoboldCpp","version":%q,"vision":%t}`, f.version, f.vision)
		case "/api/extra/true_max_context_length":
			fmt.Fprintf(w, `{"value":%d}`, f.maxCtx)
		case "/api/extra/tokencount":
			if f.tokens == 0 {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, `{"value":%d}`, f.tokens)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func client(t *testing.T, srv *httptest.Server, cfg Config) *Client {
	t.Helper()
	cfg.BaseURL = srv.URL
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func ptr[T any](v T) *T { return &v }

func TestBaseURLIsNormalised(t *testing.T) {
	for in, want := range map[string]string{
		"http://localhost:5001":         "http://localhost:5001",
		" http://localhost:5001/ ":      "http://localhost:5001",
		"http://localhost:5001/v1":      "http://localhost:5001",
		"https://api.example.com/v1/":   "https://api.example.com",
		"https://openrouter.ai/api/v1":  "https://openrouter.ai/api",
		"http://192.168.1.20:5001/v1//": "http://192.168.1.20:5001",
	} {
		c, err := New(Config{BaseURL: in})
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got := c.Config().BaseURL; got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
	for _, bad := range []string{"", "   ", "localhost:5001", "ftp://x", "not a url"} {
		if _, err := New(Config{BaseURL: bad}); apperr.CodeOf(err) != apperr.CodeInvalidEndpoint {
			t.Errorf("%q: %v, want %s", bad, err, apperr.CodeInvalidEndpoint)
		}
	}
}

func TestAPIKeyIsSentAsBearer(t *testing.T) {
	f := &fake{}
	srv := f.start(t)
	if _, err := client(t, srv, Config{APIKey: " sk-test "}).Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.lastAuth != "Bearer sk-test" {
		t.Errorf("Authorization = %q", f.lastAuth)
	}
	if _, err := client(t, srv, Config{}).Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.lastAuth != "" {
		t.Errorf("no key configured but Authorization = %q", f.lastAuth)
	}
}

func TestStatusCodesMapToCodes(t *testing.T) {
	for status, want := range map[int]string{
		http.StatusUnauthorized:        apperr.CodeLLMAuth,
		http.StatusForbidden:           apperr.CodeLLMAuth,
		http.StatusServiceUnavailable:  apperr.CodeLLMBadStatus,
		http.StatusInternalServerError: apperr.CodeLLMBadStatus,
	} {
		f := &fake{models: func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"error":"nope"}`, status)
		}}
		srv := f.start(t)
		if _, err := client(t, srv, Config{}).Models(context.Background()); apperr.CodeOf(err) != want {
			t.Errorf("status %d: %v, want %s", status, err, want)
		}
	}
}

func TestUnreachableIsCoded(t *testing.T) {
	f := &fake{}
	srv := f.start(t)
	c := client(t, srv, Config{})
	srv.Close()
	if _, err := c.Models(context.Background()); apperr.CodeOf(err) != apperr.CodeLLMUnreachable {
		t.Errorf("closed server: %v", err)
	}
}

func TestChatSendsModelSamplersAndExtras(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Hello."},"finish_reason":"stop"}]}`)
	}}
	srv := f.start(t)
	c := client(t, srv, Config{ChatModel: "my-model"})

	res, err := c.Chat(context.Background(), ChatRequest{
		Messages:  []Message{{Role: RoleUser, Content: "hi"}},
		MaxTokens: 64,
		Samplers:  Samplers{Temperature: ptr(0.0), MinP: ptr(0.05)},
		Stop:      []string{"]]"},
		Grammar:   `root ::= "x"`,
		Extra:     map[string]any{"rep_pen": 1.1, "model": "overridden-by-config"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "Hello." || res.FinishReason != "stop" {
		t.Errorf("result = %+v", res)
	}

	b := f.lastBody
	if b["model"] != "my-model" {
		t.Errorf("model = %v: the configured model must win over Extra", b["model"])
	}
	// Temperature zero is a setting, not an absence.
	if v, ok := b["temperature"]; !ok || v != 0.0 {
		t.Errorf("temperature = %v (present %v), want an explicit 0", v, ok)
	}
	if b["min_p"] != 0.05 || b["rep_pen"] != 1.1 || b["max_tokens"] != 64.0 || b["grammar"] == nil {
		t.Errorf("body = %v", b)
	}
	if _, ok := b["top_p"]; ok {
		t.Error("an unset sampler was sent")
	}
	if b["stream"] != false {
		t.Errorf("stream = %v", b["stream"])
	}
}

func TestChatWithNoModelConfiguredOmitsIt(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}}
	srv := f.start(t)
	if _, err := client(t, srv, Config{}).Chat(context.Background(), ChatRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.lastBody["model"]; ok {
		t.Error("model sent although none was configured; KoboldCpp uses whatever is loaded")
	}
}

func TestChatWithNoChoicesIsABadResponse(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		fmt.Fprint(w, `{"choices":[]}`)
	}}
	srv := f.start(t)
	if _, err := client(t, srv, Config{}).Chat(context.Background(), ChatRequest{}); apperr.CodeOf(err) != apperr.CodeLLMBadResponse {
		t.Errorf("err = %v", err)
	}
}

func sse(w http.ResponseWriter, frames ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	fl := w.(http.Flusher)
	for _, f := range frames {
		fmt.Fprintf(w, "data: %s\n\n", f)
		fl.Flush()
	}
}

func TestChatStreamDeliversChunksAndFinishReason(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": keep-alive\n\n")
		sse(w,
			`{"choices":[{"delta":{"role":"assistant"}}]}`,
			`{"choices":[{"delta":{"reasoning_content":"thinking..."}}]}`,
			`{"choices":[{"delta":{"content":"\n\nThe tavern"}}]}`,
			`not json`,
			`{"choices":[{"delta":{"content":" is loud."}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"length"}]}`,
			`[DONE]`,
			`{"choices":[{"delta":{"content":"after done"}}]}`,
		)
	}}
	srv := f.start(t)

	var got []string
	var thought string
	res, err := client(t, srv, Config{}).ChatStream(context.Background(), ChatRequest{
		OnReasoning: func(s string) { thought += s },
	}, func(s string) error {
		got = append(got, s)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "|") != "\n\nThe tavern| is loud." {
		t.Errorf("chunks = %q", got)
	}
	if res.Text != "\n\nThe tavern is loud." || res.FinishReason != "length" {
		t.Errorf("result = %+v", res)
	}
	if thought != "thinking..." {
		t.Errorf("reasoning = %q", thought)
	}
	if f.lastBody["stream"] != true {
		t.Error("stream flag not set")
	}
}

// Cutting a generation at a marker is done by returning an error from the callback, and the
// caller must get its own error back alongside the text so far.
func TestChatStreamStopsWhenTheCallbackSaysSo(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		sse(w,
			`{"choices":[{"delta":{"content":"She draws "}}]}`,
			`{"choices":[{"delta":{"content":"[[roll"}}]}`,
			`{"choices":[{"delta":{"content":" never seen"}}]}`,
		)
	}}
	srv := f.start(t)
	stop := errors.New("marker")
	res, err := client(t, srv, Config{}).ChatStream(context.Background(), ChatRequest{}, func(s string) error {
		if strings.Contains(s, "[[") {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) {
		t.Fatalf("err = %v, want the callback's own error", err)
	}
	if res.Text != "She draws [[roll" {
		t.Errorf("text = %q", res.Text)
	}
}

func TestChatStreamErrorFrame(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		sse(w, `{"choices":[{"delta":{"content":"Hi"}}]}`, `{"error":{"message":"context overflow"}}`)
	}}
	srv := f.start(t)
	res, err := client(t, srv, Config{}).ChatStream(context.Background(), ChatRequest{}, func(string) error { return nil })
	if apperr.CodeOf(err) != apperr.CodeLLMBadStatus || res.Text != "Hi" {
		t.Errorf("res=%+v err=%v", res, err)
	}
}

func TestChatStreamCancelledIsAborted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		sse(w, `{"choices":[{"delta":{"content":"one"}}]}`)
		<-r.Context().Done() // hold the stream open until the client goes away
	}}
	srv := f.start(t)
	_, err := client(t, srv, Config{}).ChatStream(ctx, ChatRequest{}, func(string) error {
		cancel()
		return nil
	})
	if apperr.CodeOf(err) != apperr.CodeLLMAborted {
		t.Errorf("err = %v, want %s", err, apperr.CodeLLMAborted)
	}
}

func TestJSONSchemaBecomesResponseFormat(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{}"}}]}`)
	}}
	srv := f.start(t)
	schema := map[string]any{"type": "object"}
	if _, err := client(t, srv, Config{}).Chat(context.Background(), ChatRequest{JSONSchema: schema}); err != nil {
		t.Fatal(err)
	}
	rf, _ := f.lastBody["response_format"].(map[string]any)
	if rf["type"] != "json_schema" {
		t.Errorf("response_format = %v", f.lastBody["response_format"])
	}
}

func TestEmbedKeepsInputOrder(t *testing.T) {
	f := &fake{embed: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		// Out of order on purpose: index decides placement, not position.
		fmt.Fprint(w, `{"model":"bge-m3","data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]}`)
	}}
	srv := f.start(t)
	got, err := client(t, srv, Config{EmbedModel: "bge-m3"}).Embed(context.Background(), []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "bge-m3" || got.Vectors[0][0] != 1 || got.Vectors[1][1] != 1 {
		t.Errorf("got %+v", got)
	}
	if f.lastBody["model"] != "bge-m3" {
		t.Errorf("model = %v", f.lastBody["model"])
	}
}

// The KoboldCpp trap: 200, model "inactive", empty vectors.
func TestEmbedInactiveIsNoEmbeddings(t *testing.T) {
	for name, payload := range map[string]string{
		"inactive": `{"model":"inactive","data":[{"index":0,"embedding":[]}]}`,
		"empty":    `{"model":"x","data":[{"index":0,"embedding":[]}]}`,
	} {
		f := &fake{embed: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			fmt.Fprint(w, payload)
		}}
		srv := f.start(t)
		if _, err := client(t, srv, Config{}).Embed(context.Background(), []string{"a"}); apperr.CodeOf(err) != apperr.CodeNoEmbeddings {
			t.Errorf("%s: %v, want %s", name, err, apperr.CodeNoEmbeddings)
		}
	}
}

func TestEmbedRejectsMalformedBatches(t *testing.T) {
	for name, payload := range map[string]string{
		"short":     `{"model":"x","data":[{"index":0,"embedding":[1]}]}`,
		"dup index": `{"model":"x","data":[{"index":0,"embedding":[1]},{"index":0,"embedding":[1]}]}`,
		"mixed":     `{"model":"x","data":[{"index":0,"embedding":[1]},{"index":1,"embedding":[1,2]}]}`,
	} {
		f := &fake{embed: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			fmt.Fprint(w, payload)
		}}
		srv := f.start(t)
		if _, err := client(t, srv, Config{}).Embed(context.Background(), []string{"a", "b"}); apperr.CodeOf(err) != apperr.CodeLLMBadResponse {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestProbeOnKoboldCpp(t *testing.T) {
	f := &fake{version: "1.119", maxCtx: 16384, embed: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		fmt.Fprint(w, `{"model":"bge-m3","data":[{"index":0,"embedding":[0.1,0.2,0.3]}]}`)
	}}
	srv := f.start(t)
	info, err := client(t, srv, Config{}).Probe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !info.Kobold || info.Version != "1.119" || info.MaxContext != 16384 || info.Vision {
		t.Errorf("kobold extras: %+v", info)
	}
	if !info.Embeddings || info.EmbedDims != 3 || info.EmbedModel != "bge-m3" || info.EmbedErrorCode != "" {
		t.Errorf("embeddings: %+v", info)
	}
	if len(info.Models) != 1 {
		t.Errorf("models: %v", info.Models)
	}
}

// A plain OpenAI-compatible server: no extras, no embeddings, and still connected.
func TestProbeOnAPlainServer(t *testing.T) {
	f := &fake{}
	srv := f.start(t)
	info, err := client(t, srv, Config{}).Probe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.Kobold || info.MaxContext != 0 {
		t.Errorf("phantom extras: %+v", info)
	}
	if info.Embeddings || info.EmbedErrorCode == "" {
		t.Errorf("embeddings should be off with a code: %+v", info)
	}
}

func TestProbeFailsWhenModelsFail(t *testing.T) {
	f := &fake{models: func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad key", http.StatusUnauthorized)
	}}
	srv := f.start(t)
	if _, err := client(t, srv, Config{}).Probe(context.Background()); apperr.CodeOf(err) != apperr.CodeLLMAuth {
		t.Errorf("err = %v", err)
	}
}

// OpenRouter lists models to anyone, so a probe asks about the key itself. The models still come
// back for the picker, and only a refusal fails the probe.
func TestProbeChecksTheOpenRouterKey(t *testing.T) {
	for _, c := range []struct {
		status     int
		openRouter bool
		want       string
	}{
		{http.StatusUnauthorized, true, apperr.CodeLLMAuth},
		{http.StatusOK, true, ""},
		{0, true, ""},
		{http.StatusInternalServerError, true, ""},
		{http.StatusUnauthorized, false, ""},
	} {
		f := &fake{keyStatus: c.status}
		cl := client(t, f.start(t), Config{})
		cl.openRouter = c.openRouter
		info, err := cl.Probe(context.Background())
		if (err != nil) != (c.want != "") || (err != nil && apperr.CodeOf(err) != c.want) {
			t.Errorf("%+v: err = %v", c, err)
		}
		if len(info.Models) != 1 {
			t.Errorf("%+v: models = %v", c, info.Models)
		}
	}
}

func TestTokenCountFallsBackToEstimate(t *testing.T) {
	f := &fake{tokens: 42}
	srv := f.start(t)
	if n, exact := client(t, srv, Config{}).TokenCount(context.Background(), "whatever"); n != 42 || !exact {
		t.Errorf("kobold count = %d exact=%v", n, exact)
	}
	f.tokens = 0
	text := strings.Repeat("a", 70)
	if n, exact := client(t, srv, Config{}).TokenCount(context.Background(), text); n != Estimate(text) || exact {
		t.Errorf("fallback = %d exact=%v", n, exact)
	}
	if Estimate(text) != 20 {
		t.Errorf("Estimate(70 runes) = %d, want 20", Estimate(text))
	}
}

func TestProbeReadsVision(t *testing.T) {
	f := &fake{version: "1.124", vision: true}
	info, err := client(t, f.start(t), Config{}).Probe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !info.Vision {
		t.Errorf("vision not read: %+v", info)
	}
	c := client(t, f.start(t), Config{})
	if !c.Vision(context.Background()) {
		t.Error("Vision: false with a projector loaded")
	}
	f.vision = false
	if c.Vision(context.Background()) {
		t.Error("Vision: true after the projector went")
	}
	if client(t, (&fake{}).start(t), Config{}).Vision(context.Background()) {
		t.Error("Vision: true from a server that does not say")
	}
}

// openRouterModels lists models the way OpenRouter does, with their input modalities.
func openRouterModels(w http.ResponseWriter, r *http.Request) {
	fmt.Fprint(w, `{"data":[
		{"id":"vendor/text-only","architecture":{"input_modalities":["text"]}},
		{"id":"vendor/sees","architecture":{"input_modalities":["text","image"]}},
		{"id":"vendor/plain"}]}`)
}

// A server that is not KoboldCpp says through its model list which models take images.
func TestVisionFromTheModelList(t *testing.T) {
	f := &fake{models: openRouterModels}
	srv := f.start(t)
	for model, want := range map[string]bool{
		"vendor/sees": true, "vendor/text-only": false, "vendor/plain": false, "vendor/absent": false, "": false,
	} {
		c := client(t, srv, Config{ChatModel: model})
		if got := c.Vision(context.Background()); got != want {
			t.Errorf("Vision(%q) = %v, want %v", model, got, want)
		}
		info, err := c.Probe(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if info.Vision != want || info.Kobold {
			t.Errorf("Probe(%q): vision %v kobold %v", model, info.Vision, info.Kobold)
		}
	}
}

// With no model configured, the only model listed is the one in use.
func TestVisionOfTheOnlyListedModel(t *testing.T) {
	f := &fake{models: func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"local/vl","architecture":{"input_modalities":["image","text"]}}]}`)
	}}
	if !client(t, f.start(t), Config{}).Vision(context.Background()) {
		t.Error("Vision: false for the only listed model, which takes images")
	}
}

// The list is read once per client; a failed listing is not remembered.
func TestListedVisionIsCachedButNotFailures(t *testing.T) {
	fail := true
	reads := 0
	f := &fake{models: func(w http.ResponseWriter, r *http.Request) {
		reads++
		if fail {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		openRouterModels(w, r)
	}}
	c := client(t, f.start(t), Config{ChatModel: "vendor/sees"})
	if c.Vision(context.Background()) {
		t.Error("Vision: true while the list fails")
	}
	fail = false
	if !c.Vision(context.Background()) || !c.Vision(context.Background()) {
		t.Error("Vision: false once the list answers")
	}
	if reads != 2 {
		t.Errorf("model list read %d times, want 2", reads)
	}
}

// OpenRouter lists embedding models apart from chat models; other servers have no such list.
func TestProbeListsEmbeddingModels(t *testing.T) {
	f := &fake{models: openRouterModels,
		embedModels: `{"data":[{"id":"qwen/qwen3-embedding-8b"},{"id":""},{"id":"baai/bge-m3"}]}`}
	info, err := client(t, f.start(t), Config{}).Probe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(info.EmbedModels, ",") != "qwen/qwen3-embedding-8b,baai/bge-m3" {
		t.Errorf("embed models = %v", info.EmbedModels)
	}
	info, err = client(t, (&fake{}).start(t), Config{}).Probe(context.Background())
	if err != nil || len(info.EmbedModels) != 0 {
		t.Errorf("plain server: %v %v", info.EmbedModels, err)
	}
}

// KoboldCpp's own answer wins over anything its model list might say.
func TestKoboldVersionDecidesVision(t *testing.T) {
	f := &fake{version: "1.124", vision: false, models: func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"koboldcpp/x","architecture":{"input_modalities":["image"]}}]}`)
	}}
	c := client(t, f.start(t), Config{})
	if c.Vision(context.Background()) {
		t.Error("Vision: true although KoboldCpp says no projector")
	}
	if info, _ := c.Probe(context.Background()); info.Vision {
		t.Error("Probe: vision although KoboldCpp says no projector")
	}
}

// Images go as content parts after the text; a message without them stays a plain string.
func TestImagesAreSentAsContentParts(t *testing.T) {
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}}
	c := client(t, f.start(t), Config{})
	_, err := c.Chat(context.Background(), ChatRequest{Messages: []Message{
		{Role: RoleSystem, Content: "look"},
		{Role: RoleUser, Content: "who is this", Images: []string{"data:image/jpeg;base64,AAAA"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	msgs := f.lastBody["messages"].([]any)
	if s, ok := msgs[0].(map[string]any)["content"].(string); !ok || s != "look" {
		t.Errorf("plain message: %v", msgs[0])
	}
	parts, ok := msgs[1].(map[string]any)["content"].([]any)
	if !ok || len(parts) != 2 {
		t.Fatalf("parts: %v", msgs[1])
	}
	text, img := parts[0].(map[string]any), parts[1].(map[string]any)
	if text["type"] != "text" || text["text"] != "who is this" || img["type"] != "image_url" ||
		img["image_url"].(map[string]any)["url"] != "data:image/jpeg;base64,AAAA" {
		t.Errorf("parts: %v", parts)
	}
	if got := WithoutImages([]Message{{Content: "x", Images: []string{"y"}}}); got[0].Images != nil {
		t.Error("WithoutImages kept the image")
	}
}

// OpenRouter's models list their window; a prompt takes it up to HostedContext. Any other
// server's list is not read for it.
func TestProbeReadsTheHostedContext(t *testing.T) {
	for _, tc := range []struct {
		model  string
		hosted bool
		want   int
	}{
		{"v/huge", true, HostedContext},
		{"v/small", true, 16000},
		{"v/silent", true, 0},
		{"v/unlisted", true, 0},
		{"", true, 0},
		{"v/huge", false, 0},
	} {
		f := &fake{models: func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"data":[{"id":"v/huge","context_length":1048576},{"id":"v/small","context_length":16000},{"id":"v/silent"}]}`)
		}}
		c := client(t, f.start(t), Config{ChatModel: tc.model})
		c.openRouter = tc.hosted
		info, err := c.Probe(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if info.MaxContext != tc.want {
			t.Errorf("%q, hosted %v: context = %d, want %d", tc.model, tc.hosted, info.MaxContext, tc.want)
		}
	}
}
