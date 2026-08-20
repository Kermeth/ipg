package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/kobold"
)

// PlotCheckGrammar constrains the checker to citing a rule by its id.
//
// Requiring a citation is what turns "continuity checking" from a hopeful prompt into a
// checkable operation: an answer naming no rule is discarded, so the checker cannot raise a
// vague unease about the story.
// Whitespace is permitted here, unlike every other grammar, and that is deliberate.
//
// Measured: with a compact grammar this agent reported ZERO problems on a blatant
// contradiction, three runs out of three, where the spaced form caught it. Straight after
// `[` the cheapest continuation is `]`, so compactness quietly biases the model toward the
// empty list — which for a checker means silently finding nothing. This is also the shortest
// generation in the app, so compactness saved the least here and cost the most.
const PlotCheckGrammar = `root  ::= "{" ws "\"problems\":" ws items ws "}"
items ::= "[" ws (item (ws "," ws item)*)? ws "]"
item  ::= "{" ws "\"rule\":" ws ref "," ws "\"detail\":" ws prose ws "}"
ref   ::= "\"" [a-zA-Z0-9_-]* "\""
prose ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""
ws    ::= [ \t\n]*`

// CanonRule is one rule the checker may cite.
type CanonRule struct {
	ID   string
	Text string
}

// PlotCheckInput is a scene's new facts weighed against active canon.
type PlotCheckInput struct {
	NarrativeLang string
	Rules         []CanonRule
	// NewFacts are what the chronicler just recorded.
	NewFacts []string
	Summary  string
}

// Problem is one flagged contradiction, always citing a rule.
type Problem struct {
	Rule   string `json:"rule"`
	Detail string `json:"detail"`
}

// PlotCheck validates new developments against authored canon.
type PlotCheck struct {
	client *kobold.Client
}

// NewPlotCheck builds the agent.
func NewPlotCheck(client *kobold.Client) *PlotCheck { return &PlotCheck{client: client} }

const plotCheckSystem = `You check a tabletop campaign for continuity problems.

You are given the world's rules, each with an id, and what just happened. Report ONLY direct
contradictions: something that happened which the stated rules say cannot happen.

Cite the id of the rule contradicted. If nothing contradicts anything, return an empty list.

Be conservative. A development that merely surprises you is not a contradiction, and a false
alarm costs the player more than a missed one.

Reply with JSON only.`

// Check reports contradictions, discarding anything that fails to cite a real rule.
//
// Failure returns no problems rather than an error: continuity checking is a nicety, and a
// checker that cannot run must never block a scene from closing.
func (p *PlotCheck) Check(ctx context.Context, in PlotCheckInput) []Problem {
	if len(in.Rules) == 0 || len(in.NewFacts) == 0 {
		return nil // nothing authored to contradict, or nothing new to check
	}

	out, err := p.client.Chat(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: p.systemPrompt(in)},
			{Role: kobold.RoleUser, Content: renderFacts(in)},
		},
		MaxTokens:   400,
		Temperature: 0.1,
		Grammar:     PlotCheckGrammar,
	})
	if err != nil {
		return nil
	}
	return parseProblems(out, in.Rules)
}

// parseProblems decodes the reply and keeps only citations of rules that exist.
func parseProblems(out string, rules []CanonRule) []Problem {
	known := make(map[string]bool, len(rules))
	for _, r := range rules {
		known[r.ID] = true
	}

	var parsed struct {
		Problems []Problem `json:"problems"`
	}
	if err := json.Unmarshal([]byte(extractJSON(out)), &parsed); err != nil {
		return nil
	}

	kept := make([]Problem, 0, len(parsed.Problems))
	for _, pr := range parsed.Problems {
		pr.Detail = strings.TrimSpace(pr.Detail)
		// A problem citing no real rule is exactly the vague unease this design refuses to
		// surface, so it is dropped rather than shown.
		if pr.Detail == "" || !known[strings.TrimSpace(pr.Rule)] {
			continue
		}
		kept = append(kept, pr)
	}
	return kept
}

func (p *PlotCheck) systemPrompt(in PlotCheckInput) string {
	var rules []string
	for _, r := range in.Rules {
		rules = append(rules, fmt.Sprintf("- id %s: %s", r.ID, r.Text))
	}
	return join(
		plotCheckSystem,
		section("World rules", strings.Join(rules, "\n")),
		languageDirective(in.NarrativeLang),
	)
}

func renderFacts(in PlotCheckInput) string {
	var b strings.Builder
	if in.Summary != "" {
		fmt.Fprintf(&b, "Scene: %s\n\n", in.Summary)
	}
	b.WriteString("What is now true:\n")
	for _, f := range in.NewFacts {
		fmt.Fprintf(&b, "- %s\n", f)
	}
	return b.String()
}
