package llm

import (
	"context"
	"fmt"
	"net/http"
	"testing"
)

// openRouterList is a slice of OpenRouter's model list as it read on 2026-11-16: GLM 5.3 flash
// must think (efforts max, high, low), GLM 5.2 may stop, GLM 5 may stop and lists no efforts.
const openRouterList = `{"data":[
 {"id":"z-ai/glm-5.3-flash","reasoning":{"mandatory":true,"default_enabled":true,"supported_efforts":["max","high","low"],"default_effort":"max"}},
 {"id":"z-ai/glm-5.2","reasoning":{"mandatory":false,"default_enabled":true,"supported_efforts":["xhigh","high","none"],"default_effort":"high"}},
 {"id":"z-ai/glm-5","reasoning":{"mandatory":false,"default_enabled":true}},
 {"id":"plain/model"}]}`

// sent runs one streamed and one blocking call against a fake OpenRouter and returns the
// reasoning and max_tokens each sent.
func sent(t *testing.T, model, list string, extra map[string]any) (reasoning []string, maxTokens []any) {
	t.Helper()
	f := &fake{
		models: func(w http.ResponseWriter, r *http.Request) {
			if list == "" {
				http.Error(w, "down", http.StatusBadGateway)
				return
			}
			fmt.Fprint(w, list)
		},
		chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			reasoning = append(reasoning, fmt.Sprint(body["reasoning"]))
			maxTokens = append(maxTokens, body["max_tokens"])
			if body["stream"] == true {
				sse(w, `{"choices":[{"delta":{"content":"Hi"},"finish_reason":"stop"}]}`)
				return
			}
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
		},
	}
	srv := f.start(t)
	c := client(t, srv, Config{ChatModel: model})
	c.openRouter = true
	req := ChatRequest{MaxTokens: 700, Extra: extra}
	if _, err := c.ChatStream(context.Background(), req, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Chat(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	return reasoning, maxTokens
}

// On OpenRouter a thinking model's reasoning counts against max_tokens (GLM 5.3 flash answered
// a 700-token reply with "length" and no content, and ignored effort "none"), so each model's
// listing decides: off where it may stop, the least effort plus headroom where it must think.
func TestOpenRouterPlansReasoningFromTheModelList(t *testing.T) {
	for _, tc := range []struct {
		model, list, reasoning string
		maxTokens              float64
	}{
		{"z-ai/glm-5.3-flash", openRouterList, "map[effort:low]", 700 + ThinkHeadroom},
		{"z-ai/glm-5.2", openRouterList, "map[effort:none]", 700},
		{"z-ai/glm-5", openRouterList, "map[enabled:false]", 700},
		{"plain/model", openRouterList, "<nil>", 700},
		{"not/listed", openRouterList, "<nil>", 700},
		// A failed listing asks for none, with headroom in case the model must think anyway.
		{"z-ai/glm-5.3-flash", "", "map[effort:none]", 700 + ThinkHeadroom},
	} {
		reasoning, maxTokens := sent(t, tc.model, tc.list, nil)
		for i := range reasoning {
			if reasoning[i] != tc.reasoning || maxTokens[i] != tc.maxTokens {
				t.Errorf("%s (list %v): call %d sent reasoning %s, max_tokens %v; want %s, %v",
					tc.model, tc.list != "", i, reasoning[i], maxTokens[i], tc.reasoning, tc.maxTokens)
			}
		}
	}
}

// A preset that sets reasoning itself wins, and gets no headroom.
func TestPresetReasoningWins(t *testing.T) {
	reasoning, maxTokens := sent(t, "z-ai/glm-5.3-flash", openRouterList,
		map[string]any{"reasoning": map[string]any{"effort": "high"}})
	if reasoning[0] != "map[effort:high]" || maxTokens[0] != float64(700) {
		t.Fatalf("sent %v, %v", reasoning, maxTokens)
	}
}

// Elsewhere nothing is added: OpenAI-style servers may reject an unknown field.
func TestOtherServersGetNoReasoningField(t *testing.T) {
	var sentField bool
	f := &fake{chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		_, sentField = body["reasoning"]
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}}
	srv := f.start(t)
	if _, err := client(t, srv, Config{}).Chat(context.Background(), ChatRequest{}); err != nil || sentField {
		t.Fatalf("err %v, reasoning sent %v", err, sentField)
	}
}

// A model that refuses the reasoning setting (400) is sent the call again without it, and is
// not sent one again.
func TestRefusedReasoningRetriesWithoutAndRemembers(t *testing.T) {
	var seen []bool
	f := &fake{
		models: func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, openRouterList) },
		chat: func(w http.ResponseWriter, r *http.Request, body map[string]any) {
			_, asked := body["reasoning"]
			seen = append(seen, asked)
			if asked {
				http.Error(w, `{"error":{"message":"Reasoning is mandatory for this endpoint and cannot be disabled."}}`, http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
		},
	}
	srv := f.start(t)
	c := client(t, srv, Config{ChatModel: "z-ai/glm-5.2"})
	c.openRouter = true
	for range 2 {
		res, err := c.Chat(context.Background(), ChatRequest{})
		if err != nil || res.Text != "ok" {
			t.Fatalf("res %+v err %v", res, err)
		}
	}
	if fmt.Sprint(seen) != "[true false false]" {
		t.Fatalf("sent a reasoning setting = %v", seen)
	}
}
