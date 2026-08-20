package kobold

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"ipg/internal/apperr"
)

// Message roles.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

// Message is one turn in a chat request.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatRequest targets the OpenAI-compatible endpoint.
//
// Agents use this rather than /api/v1/generate because KoboldCpp applies the loaded model's
// own chat template here (it reports jinja support in /api/extra/version). Measured against
// KoboldCpp 1.119 with an instruct model, raw completion returned an EMPTY string for a
// plain instruction while this endpoint answered correctly — the raw path bypasses the
// template, so the model sees text in a shape it was never tuned on and emits EOS at once.
//
// Grammar works here too, which is what keeps every structured agent response parseable.
type ChatRequest struct {
	Messages    []Message `json:"messages"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
	Temperature float64   `json:"temperature,omitempty"`
	TopP        float64   `json:"top_p,omitempty"`
	Stop        []string  `json:"stop,omitempty"`
	Grammar     string    `json:"grammar,omitempty"`
	Stream      bool      `json:"stream,omitempty"`
}

// Chat runs a blocking chat completion.
func (c *Client) Chat(ctx context.Context, req ChatRequest) (string, error) {
	req.Stream = false
	var out struct {
		Choices []struct {
			Message      Message `json:"message"`
			FinishReason string  `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := c.postJSON(ctx, "/v1/chat/completions", req, &out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 {
		return "", apperr.New(apperr.CodeKoboldBadResponse, "no choices in response")
	}
	return out.Choices[0].Message.Content, nil
}

// ChatStream runs a chat completion, calling onChunk for each delta as it arrives.
// Returning an error from onChunk stops consumption.
//
// Frames differ from the Kobold-native stream: this endpoint sends
// {"choices":[{"delta":{"content":"..."}}]} and terminates with a literal "data: [DONE]".
func (c *Client) ChatStream(ctx context.Context, req ChatRequest, onChunk func(string) error) error {
	req.Stream = true
	body, err := json.Marshal(req)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.base+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return apperr.New(apperr.CodeKoboldAborted, "stream cancelled")
		}
		return apperr.Wrap(apperr.CodeKoboldUnreachable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return apperr.New(apperr.CodeKoboldBadStatus, "chat stream: %s", resp.Status)
	}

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
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			continue // tolerate keep-alives and unknown shapes
		}
		if len(ev.Choices) == 0 || ev.Choices[0].Delta.Content == "" {
			continue // the final frame carries an empty delta
		}
		if err := onChunk(ev.Choices[0].Delta.Content); err != nil {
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
