package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"ipg/internal/apperr"
	"ipg/internal/trace"
)

// Message roles.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

// Message is one entry in a chat request. Name is optional; servers that support it use it
// to tell group-chat speakers apart.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	Name    string `json:"name,omitempty"`
	// Images are data URLs sent with the text as OpenAI image_url parts. Only a server with a
	// vision model reads them (Info.Vision); send them nowhere else.
	Images []string `json:"-"`
}

// MarshalJSON sends a message with images as content parts (text first), and any other as
// plain string content, which every server takes.
func (m Message) MarshalJSON() ([]byte, error) {
	type plain struct {
		Role    string `json:"role"`
		Content any    `json:"content"`
		Name    string `json:"name,omitempty"`
	}
	if len(m.Images) == 0 {
		return json.Marshal(plain{m.Role, m.Content, m.Name})
	}
	parts := []map[string]any{{"type": "text", "text": m.Content}}
	for _, img := range m.Images {
		parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": img}})
	}
	return json.Marshal(plain{m.Role, parts, m.Name})
}

// WithoutImages copies msgs with every image dropped, for a record that must stay small.
func WithoutImages(msgs []Message) []Message {
	out := make([]Message, len(msgs))
	for i, m := range msgs {
		m.Images = nil
		out[i] = m
	}
	return out
}

// Samplers are pointers so that zero is sendable: temperature 0 is a real setting, and
// omitting a field must mean "server default", not "zero".
type Samplers struct {
	Temperature       *float64 `json:"temperature,omitempty"`
	TopP              *float64 `json:"top_p,omitempty"`
	TopK              *int     `json:"top_k,omitempty"`
	MinP              *float64 `json:"min_p,omitempty"`
	FrequencyPenalty  *float64 `json:"frequency_penalty,omitempty"`
	PresencePenalty   *float64 `json:"presence_penalty,omitempty"`
	RepetitionPenalty *float64 `json:"repetition_penalty,omitempty"`
	Seed              *int64   `json:"seed,omitempty"`
}

// ChatRequest targets /v1/chat/completions. The server applies the model's own chat template,
// which matters for small instruct models: raw completion bypasses the template and was
// measured returning an empty string for a plain instruction on KoboldCpp 1.119.
type ChatRequest struct {
	// Purpose names the call in the trace log (a capture purpose such as "tracker"). It is
	// never sent.
	Purpose   string
	Messages  []Message
	MaxTokens int
	Samplers  Samplers
	Stop      []string
	// Grammar is GBNF, honoured by KoboldCpp and llama.cpp servers and ignored elsewhere.
	// A grammar the server cannot parse is dropped SILENTLY, so output is parsed as untrusted
	// text regardless.
	Grammar string
	// JSONSchema, when set, is sent as response_format json_schema for servers that support
	// structured output. Same caveat as Grammar.
	JSONSchema map[string]any
	// Extra fields merged into the body last, for samplers a preset names that this struct
	// does not: a preset is the user's to write.
	Extra map[string]any
	// OnReasoning, when set, receives reasoning deltas from servers that send thinking in a
	// separate reasoning_content field. Inline <think> tags arrive as content instead.
	OnReasoning func(string)
}

// postChat sends one chat completion and returns the open response. When it sent a reasoning
// setting and the server refused the request (400), the call is sent once more with none,
// keeping the headroom, and the model is not sent one again.
func (c *Client) postChat(ctx context.Context, req ChatRequest, stream bool) (*http.Response, error) {
	plan := c.thinkingFor(ctx, req)
	resp, err := c.postChatOnce(ctx, req, stream, plan)
	if err != nil && plan.field != nil && apperr.CodeOf(err) == apperr.CodeLLMBadStatus && ctx.Err() == nil &&
		strings.Contains(err.Error(), " 400 ") {
		plan.field = nil
		c.setThinking(plan)
		resp, err = c.postChatOnce(ctx, req, stream, plan)
	}
	return resp, err
}

func (c *Client) postChatOnce(ctx context.Context, req ChatRequest, stream bool, plan thinkPlan) (*http.Response, error) {
	body, err := c.body(req, stream, plan)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, err)
	}
	httpReq, err := c.newRequest(ctx, http.MethodPost, c.v1+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if stream {
		httpReq.Header.Set("Accept", "text/event-stream")
	}
	return c.send(httpReq)
}

// body assembles the JSON payload for one call. plan is the call's reasoning setting and the
// headroom added to max_tokens for a model whose thinking shares that budget.
func (c *Client) body(req ChatRequest, stream bool, plan thinkPlan) ([]byte, error) {
	m := map[string]any{}
	if plan.field != nil {
		m["reasoning"] = plan.field
	}
	for k, v := range req.Extra {
		m[k] = v
	}
	// Samplers marshal through their tags so omitempty decides what is sent.
	raw, err := json.Marshal(req.Samplers)
	if err != nil {
		return nil, err
	}
	var samplers map[string]any
	if err := json.Unmarshal(raw, &samplers); err != nil {
		return nil, err
	}
	for k, v := range samplers {
		m[k] = v
	}
	m["messages"] = req.Messages
	m["stream"] = stream
	if c.cfg.ChatModel != "" {
		m["model"] = c.cfg.ChatModel
	}
	if req.MaxTokens > 0 {
		m["max_tokens"] = req.MaxTokens + plan.headroom
	}
	if len(req.Stop) > 0 {
		m["stop"] = req.Stop
	}
	if req.Grammar != "" {
		m["grammar"] = req.Grammar
	}
	if req.JSONSchema != nil {
		m["response_format"] = map[string]any{
			"type":        "json_schema",
			"json_schema": map[string]any{"name": "answer", "schema": req.JSONSchema, "strict": true},
		}
	}
	return json.Marshal(m)
}

// Result is a finished generation.
type Result struct {
	Text string
	// FinishReason is "stop", "length" and so on, as the server reported it. "length" means
	// the answer was cut off by MaxTokens.
	FinishReason string
}

// Chat runs a blocking chat completion.
func (c *Client) Chat(ctx context.Context, req ChatRequest) (Result, error) {
	end := traceCall(trace.OpChat, req)
	res, err := c.chat(ctx, req)
	end(err, trace.N("outChars", len(res.Text)), trace.Finish(res.FinishReason), trace.N("status", apperr.StatusOf(err)))
	return res, err
}

func (c *Client) chat(ctx context.Context, req ChatRequest) (Result, error) {
	resp, err := c.postChat(ctx, req, false)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxChatBody))
	if err != nil {
		if ctx.Err() != nil {
			return Result{}, apperr.New(apperr.CodeLLMAborted, "request cancelled")
		}
		return Result{}, apperr.Wrap(apperr.CodeLLMBadResponse, err)
	}
	var out struct {
		Choices []struct {
			Message      Message `json:"message"`
			Text         string  `json:"text"`
			FinishReason string  `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return Result{}, apperr.New(apperr.CodeLLMBadResponse, "decoding /chat/completions: %v: %s", err, clip(string(body)))
	}
	// OpenRouter answers 200 with an error object, and no choices, when the model behind it
	// fails; a choice may also carry one, with finish_reason "error".
	if pe := providerError(body); pe != nil {
		return Result{}, pe
	}
	if len(out.Choices) == 0 {
		return Result{}, apperr.New(apperr.CodeLLMBadResponse, "no choices in response: %s", clip(string(body)))
	}
	ch := out.Choices[0]
	text := ch.Message.Content
	if text == "" {
		text = ch.Text
	}
	if text == "" && ch.FinishReason == "error" {
		return Result{}, apperr.New(apperr.CodeLLMBadStatus, "provider ended the answer with finish_reason error")
	}
	return Result{Text: text, FinishReason: ch.FinishReason}, nil
}

// ChatStream runs a chat completion, calling onChunk with each content delta as it arrives.
// Returning an error from onChunk stops consumption and closes the connection, which is how a
// caller cuts a generation at a marker; that error is returned as is.
//
// A delta is a chunk, not a token: KoboldCpp sends several tokens per frame. Reasoning
// deltas (reasoning_content, from thinking models) are not content: they go to
// req.OnReasoning when set, and are dropped otherwise.
func (c *Client) ChatStream(ctx context.Context, req ChatRequest, onChunk func(string) error) (Result, error) {
	end := traceCall(trace.OpStream, req)
	start := time.Now()
	var first time.Duration
	chunks := 0
	var cut error
	res, err := c.chatStream(ctx, req, func(chunk string) error {
		if chunks == 0 {
			first = time.Since(start)
		}
		chunks++
		cut = onChunk(chunk)
		return cut
	})
	// An error from onChunk is the caller cutting the stream at a marker, not a failure.
	traced := err
	if cut != nil && err == cut {
		traced = nil
	}
	end(traced, trace.Ms("firstMs", first), trace.N("chunks", chunks), trace.N("outChars", len(res.Text)),
		trace.Finish(res.FinishReason), trace.B("cut", traced == nil && err != nil), trace.N("status", apperr.StatusOf(traced)))
	return res, err
}

// traceCall starts a model call's span: what it is for and how big it is, never what it says.
func traceCall(op trace.Op, req ChatRequest) func(error, ...trace.Field) {
	tokens, images := 0, 0
	for _, m := range req.Messages {
		tokens += Estimate(m.Content)
		images += len(m.Images)
	}
	return trace.Span(op, trace.Word("purpose", req.Purpose), trace.N("messages", len(req.Messages)),
		trace.N("estTokens", tokens), trace.N("maxTokens", req.MaxTokens), trace.N("images", images),
		trace.B("grammar", req.Grammar != ""), trace.B("schema", req.JSONSchema != nil),
		trace.N("stops", len(req.Stop)))
}

func (c *Client) chatStream(ctx context.Context, req ChatRequest, onChunk func(string) error) (Result, error) {
	resp, err := c.postChat(ctx, req, true)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()

	var text, plain strings.Builder
	var finish string
	sawData := false
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			// event:, id:, comments and keep-alives; a server that answers a stream request
			// with a plain JSON body (an error, say) is kept to read after.
			if !sawData && plain.Len() < maxChatBody && !strings.HasPrefix(line, ":") {
				plain.WriteString(line)
				plain.WriteByte('\n')
			}
			continue
		}
		sawData = true
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" {
			continue
		}
		if payload == "[DONE]" {
			break
		}
		var ev struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
				} `json:"delta"`
				Text         string  `json:"text"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			continue // tolerate shapes we do not know
		}
		if ev.Error != nil {
			if pe := providerError([]byte(payload)); pe != nil {
				pe.Detail = "stream: " + pe.Detail
				return Result{Text: text.String()}, pe
			}
			return Result{Text: text.String()}, apperr.New(apperr.CodeLLMBadStatus, "stream error: %s", clip(ev.Error.Message))
		}
		if len(ev.Choices) == 0 {
			continue
		}
		ch := ev.Choices[0]
		if ch.FinishReason != nil && *ch.FinishReason != "" {
			finish = *ch.FinishReason
		}
		if req.OnReasoning != nil {
			if r := ch.Delta.ReasoningContent + ch.Delta.Reasoning; r != "" {
				req.OnReasoning(r)
			}
		}
		chunk := ch.Delta.Content
		if chunk == "" {
			chunk = ch.Text
		}
		if chunk == "" {
			continue
		}
		text.WriteString(chunk)
		if err := onChunk(chunk); err != nil {
			return Result{Text: text.String(), FinishReason: finish}, err
		}
	}
	if err := sc.Err(); err != nil {
		if ctx.Err() != nil {
			return Result{Text: text.String()}, apperr.New(apperr.CodeLLMAborted, "stream cancelled")
		}
		return Result{Text: text.String()}, apperr.Wrap(apperr.CodeLLMBadResponse, err)
	}
	if ctx.Err() != nil {
		return Result{Text: text.String()}, apperr.New(apperr.CodeLLMAborted, "stream cancelled")
	}
	if text.Len() == 0 {
		if !sawData && plain.Len() > 0 {
			if pe := providerError([]byte(plain.String())); pe != nil {
				return Result{}, pe
			}
			return Result{}, apperr.New(apperr.CodeLLMBadResponse, "not an event stream: %s", clip(plain.String()))
		}
		if finish == "error" {
			return Result{FinishReason: finish}, apperr.New(apperr.CodeLLMBadStatus, "provider ended the stream with finish_reason error")
		}
	}
	return Result{Text: text.String(), FinishReason: finish}, nil
}

// maxChatBody caps how much of a blocking answer, or of a stream answered with plain JSON,
// is read.
const maxChatBody = 16 << 20
