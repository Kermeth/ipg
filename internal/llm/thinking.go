package llm

import (
	"context"
	"slices"
	"strings"
)

// ThinkHeadroom is added to max_tokens for a model that cannot stop thinking, since its
// reasoning is counted in the same budget as the answer: without it GLM 5.3 flash (mandatory
// reasoning, lowest effort "low") can still spend a 16-token pick or a 700-token reply on
// thinking alone.
const ThinkHeadroom = 2048

// effortOrder is OpenRouter's effort scale, least thinking first.
var effortOrder = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// thinkPlan is what a call to one model sends about reasoning.
type thinkPlan struct {
	// field is the "reasoning" object to send; nil sends none.
	field map[string]any
	// headroom is added to max_tokens.
	headroom int
}

// planThinking reads one model's listing. A model that may stop thinking is told to (effort
// "none" when listed, else enabled false); one that must think gets its least effort and
// headroom; one that does not reason, or is not listed, gets nothing.
func planThinking(m *listedModel) thinkPlan {
	if m == nil || m.Reasoning == nil {
		return thinkPlan{}
	}
	efforts := make([]string, 0, len(m.Reasoning.SupportedEfforts))
	for _, e := range m.Reasoning.SupportedEfforts {
		efforts = append(efforts, strings.ToLower(strings.TrimSpace(e)))
	}
	if !m.Reasoning.Mandatory {
		if len(efforts) == 0 || slices.Contains(efforts, "none") {
			if len(efforts) == 0 {
				return thinkPlan{field: map[string]any{"enabled": false}}
			}
			return thinkPlan{field: map[string]any{"effort": "none"}}
		}
	}
	plan := thinkPlan{headroom: ThinkHeadroom}
	for _, e := range effortOrder {
		if e != "none" && slices.Contains(efforts, e) {
			plan.field = map[string]any{"effort": e}
			break
		}
	}
	return plan
}

// learnThinking records the plan for the configured model from a model list.
func (c *Client) learnThinking(listed []listedModel) {
	if !c.openRouter {
		return
	}
	var found *listedModel
	for i := range listed {
		if listed[i].ID == c.cfg.ChatModel {
			found = &listed[i]
			break
		}
	}
	c.setThinking(planThinking(found))
}

func (c *Client) setThinking(p thinkPlan) {
	c.thinkMu.Lock()
	defer c.thinkMu.Unlock()
	if c.thinks == nil {
		c.thinks = map[string]thinkPlan{}
	}
	c.thinks[c.cfg.ChatModel] = p
}

// thinkingFor plans a call's reasoning: only on OpenRouter, only when the request does not set
// reasoning itself (a preset's Extra wins). The model list is read once per client and model
// (the probe usually has read it already); a failed listing falls back to asking for none,
// with headroom in case the model must think anyway, and is asked again next time.
func (c *Client) thinkingFor(ctx context.Context, req ChatRequest) thinkPlan {
	if !c.openRouter {
		return thinkPlan{}
	}
	if _, set := req.Extra["reasoning"]; set {
		return thinkPlan{}
	}
	c.thinkMu.Lock()
	p, known := c.thinks[c.cfg.ChatModel]
	c.thinkMu.Unlock()
	if known {
		return p
	}
	listed, err := c.listModels(ctx)
	if err != nil {
		return thinkPlan{field: map[string]any{"effort": "none"}, headroom: ThinkHeadroom}
	}
	c.learnThinking(listed)
	c.thinkMu.Lock()
	defer c.thinkMu.Unlock()
	return c.thinks[c.cfg.ChatModel]
}
