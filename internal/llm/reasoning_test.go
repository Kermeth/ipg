package llm

import (
	"context"
	"fmt"
	"net/http"
	"testing"
)

// On OpenRouter a thinking model's reasoning counts against max_tokens (GLM 5.3 answered a
// 700-token reply with "length" and no content), so every call asks for no reasoning.
func TestOpenRouterAsksForNoReasoning(t *testing.T) {
	var seen []any
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		seen = append(seen, body["reasoning"])
		sse(w, `{"choices":[{"delta":{"content":"Hi"},"finish_reason":"stop"}]}`)
	}}
	srv := f.start(t)
	c := client(t, srv, Config{ChatModel: "z-ai/glm-5.3-flash"})
	c.openRouter = true
	if _, err := c.ChatStream(context.Background(), ChatRequest{}, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	// A preset that sets reasoning itself wins.
	if _, err := c.ChatStream(context.Background(), ChatRequest{Extra: map[string]any{"reasoning": map[string]any{"effort": "high"}}},
		func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || fmt.Sprint(seen[0]) != "map[effort:none]" || fmt.Sprint(seen[1]) != "map[effort:high]" {
		t.Fatalf("reasoning sent = %v", seen)
	}
}

// Elsewhere nothing is added: OpenAI-style servers may reject an unknown field.
func TestOtherServersGetNoReasoningField(t *testing.T) {
	var sent bool
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		_, sent = body["reasoning"]
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}}
	srv := f.start(t)
	if _, err := client(t, srv, Config{}).Chat(context.Background(), ChatRequest{}); err != nil || sent {
		t.Fatalf("err %v, reasoning sent %v", err, sent)
	}
}

// A model whose reasoning is mandatory rejects effort "none": the call is sent again without
// it, and the model is not asked again.
func TestMandatoryReasoningRetriesWithoutAndRemembers(t *testing.T) {
	var seen []bool
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		_, asked := body["reasoning"]
		seen = append(seen, asked)
		if asked {
			http.Error(w, `{"error":{"message":"Reasoning is mandatory for this endpoint and cannot be disabled."}}`, http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}}
	srv := f.start(t)
	c := client(t, srv, Config{ChatModel: "some/thinker"})
	c.openRouter = true
	for range 2 {
		res, err := c.Chat(context.Background(), ChatRequest{})
		if err != nil || res.Text != "ok" {
			t.Fatalf("res %+v err %v", res, err)
		}
	}
	if fmt.Sprint(seen) != "[true false false]" {
		t.Fatalf("asked for no reasoning = %v", seen)
	}
}
