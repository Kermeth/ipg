package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/kobold"
	"ipg/internal/rules"
)

// SkillCheckInput is everything the agent needs to classify an action.
type SkillCheckInput struct {
	NarrativeLang string
	Canon         string
	// ActorName and ActorTags describe who is acting.
	ActorName string
	ActorTags []rules.Tag
	// Scene lists other entities present and the tags on them, so the agent can pick a
	// target that already exists rather than inventing a new one every turn.
	Scene []SceneEntity
	// Vocabulary is the slugs already in use plus the built-in catalog. Reusing an existing
	// slug is the first defence against a model coining "hurt" beside "wounded".
	Vocabulary  []string
	PlayerInput string
}

// SceneEntity is a participant other than the player character.
type SceneEntity struct {
	ID   string
	Tags []rules.Tag
}

// CheckPlan is the agent's pre-committed decision.
//
// Consequences for all three bands are chosen BEFORE the dice are rolled, so the model
// states the stakes without knowing the outcome and cannot soften a failure after the fact.
// It also collapses a skill check to two model calls instead of three.
type CheckPlan struct {
	Target     string   `json:"target"`
	ActorTags  []string `json:"actor_tags"`
	TargetTags []string `json:"target_tags"`

	OnMiss    []rules.TagOp `json:"on_miss"`
	OnPartial []rules.TagOp `json:"on_partial"`
	OnFull    []rules.TagOp `json:"on_full"`
}

// Consequences converts the plan into the engine's shape.
func (p CheckPlan) Consequences() rules.Consequences {
	return rules.Consequences{OnMiss: p.OnMiss, OnPartial: p.OnPartial, OnFull: p.OnFull}
}

// SkillCheck decides which tags apply and what each outcome costs.
type SkillCheck struct {
	client *kobold.Client
}

// NewSkillCheck builds the agent.
func NewSkillCheck(client *kobold.Client) *SkillCheck { return &SkillCheck{client: client} }

const skillCheckSystem = `You are the referee of a tabletop roleplaying game.

The player attempts an action. Decide two things.

1. Which existing tags apply to this attempt. Only list tags that are already present, using
   their exact slug. A tag applies if it plausibly helps or hinders THIS action.

2. What each possible outcome leaves behind. You must fill in all three bands, and you do NOT
   know which one will happen — the dice have not been rolled. Be honest: a miss should cost
   something, a full success usually costs nothing.

Consequence rules:
- "owner" is "actor" for the acting character, "target" for what they act upon.
- Prefer a slug from the known vocabulary over inventing one.
- Use "polarity" -1 for something bad for that owner, 1 for something good for them.
- A band that costs nothing gets an empty list. Never invent a tag meaning "nothing".

Reply with JSON only.`

// Plan asks the agent to classify the action, validating and repairing the reply.
//
// One retry is allowed on malformed output: a small local model gets structure wrong
// occasionally, and a single retry is cheap next to failing the player's turn. Beyond that
// the turn fails visibly rather than silently guessing.
func (s *SkillCheck) Plan(ctx context.Context, in SkillCheckInput) (CheckPlan, error) {
	msgs := []kobold.Message{
		{Role: kobold.RoleSystem, Content: s.systemPrompt(in)},
		{Role: kobold.RoleUser, Content: in.PlayerInput},
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		out, err := s.client.Chat(ctx, kobold.ChatRequest{
			Messages:  msgs,
			MaxTokens: 400,
			// Low but not zero: the referee should be consistent, not robotic.
			Temperature: 0.3,
			Grammar:     SkillCheckGrammar,
		})
		if err != nil {
			return CheckPlan{}, err
		}

		plan, err := parsePlan(out, in.NarrativeLang)
		if err == nil {
			return plan, nil
		}
		lastErr = err

		// Show the model its own bad output; a bare "try again" tends to reproduce it.
		msgs = append(msgs,
			kobold.Message{Role: kobold.RoleAssistant, Content: out},
			kobold.Message{Role: kobold.RoleUser, Content: "That was not valid. Reply with JSON only, in the required shape."},
		)
	}
	return CheckPlan{}, apperr.New(apperr.CodeKoboldBadResponse,
		"skill check output unusable after a retry: %v", lastErr)
}

// parsePlan decodes and normalises the reply.
//
// The grammar can fail silently — a malformed grammar makes KoboldCpp generate completely
// unconstrained with no error — so the output is treated as untrusted text every time.
func parsePlan(out, lang string) (CheckPlan, error) {
	text := strings.TrimSpace(out)
	// Strip a markdown fence, which is what an unconstrained model reaches for.
	if strings.HasPrefix(text, "```") {
		if i := strings.Index(text, "\n"); i >= 0 {
			text = text[i+1:]
		}
		text = strings.TrimSuffix(strings.TrimSpace(text), "```")
	}
	if i, j := strings.Index(text, "{"), strings.LastIndex(text, "}"); i >= 0 && j > i {
		text = text[i : j+1]
	}

	var plan CheckPlan
	if err := json.Unmarshal([]byte(text), &plan); err != nil {
		return CheckPlan{}, fmt.Errorf("decoding: %w", err)
	}

	plan.Target = rules.NormalizeSlug(plan.Target)
	plan.ActorTags = normalizeSlugs(plan.ActorTags)
	plan.TargetTags = normalizeSlugs(plan.TargetTags)

	// The catalog overrules the model on what a known condition means, and supplies the
	// label in the campaign's language so the model never picks display text.
	plan.OnMiss = normalizeOps(plan.OnMiss, lang)
	plan.OnPartial = normalizeOps(plan.OnPartial, lang)
	plan.OnFull = normalizeOps(plan.OnFull, lang)
	return plan, nil
}

func normalizeSlugs(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		slug := rules.NormalizeSlug(s)
		if slug == "" || seen[slug] {
			continue
		}
		seen[slug] = true
		out = append(out, slug)
	}
	return out
}

// normalizeOps corrects each operation and drops any that remain unusable. Dropping beats
// failing the whole turn over one bad entry the player would never have noticed.
func normalizeOps(ops []rules.TagOp, lang string) []rules.TagOp {
	out := make([]rules.TagOp, 0, len(ops))
	for _, op := range ops {
		if op.Op == "" {
			op.Op = rules.OpAdd // the grammar only produces additions
		}
		op = rules.NormalizeOp(op, lang)
		if !op.Valid() || isPlaceholderSlug(op.Slug) {
			continue
		}
		out = append(out, op)
	}
	return out
}

// placeholderSlugs are what a model reaches for when it means "nothing happens here".
//
// Measured: a real skill check returned slug "none" for a full success, which would have
// attached a meaningless tag named "none" to the character. An empty list is the correct way
// to say a band costs nothing.
var placeholderSlugs = map[string]bool{
	"none": true, "null": true, "nil": true, "na": true, "n-a": true,
	"nothing": true, "no-change": true, "empty": true, "ninguno": true, "nada": true,
}

func isPlaceholderSlug(slug string) bool { return placeholderSlugs[slug] }

func (s *SkillCheck) systemPrompt(in SkillCheckInput) string {
	var scene []string
	for _, e := range in.Scene {
		scene = append(scene, fmt.Sprintf("- %s: %s", e.ID, renderTags(e.Tags)))
	}

	return join(
		skillCheckSystem,
		section("World", in.Canon),
		section("Acting character", fmt.Sprintf("%s (id: actor) — %s", in.ActorName, renderTags(in.ActorTags))),
		section("Others present", strings.Join(scene, "\n")),
		section("Known tag slugs", strings.Join(in.Vocabulary, ", ")),
	)
}

// renderTags formats tags as the model should refer to them: slug for matching, sign for
// meaning. The localized label is deliberately absent — the model works in slugs.
func renderTags(tags []rules.Tag) string {
	if len(tags) == 0 {
		return "no tags"
	}
	parts := make([]string, 0, len(tags))
	for _, t := range tags {
		sign := "+1"
		if t.Polarity < 0 {
			sign = "-1"
		}
		parts = append(parts, fmt.Sprintf("%s(%s)", t.Slug, sign))
	}
	return strings.Join(parts, ", ")
}
