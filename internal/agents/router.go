package agents

import (
	"context"
	"encoding/json"
	"strings"

	"ipg/internal/kobold"
)

// Turn kinds the router can choose.
const (
	KindNarrate    = "narrate"
	KindSkillCheck = "skill_check"
)

// Router classifies a player's input so only the agents that are needed run.
//
// It exists to keep the turn budget down: a sequential server means every avoidable call is
// seconds of dead time. The classification is a single grammar-constrained word, so it costs
// roughly one second against a local model.
type Router struct {
	client *kobold.Client
}

// NewRouter builds the router.
func NewRouter(client *kobold.Client) *Router { return &Router{client: client} }

const routerSystem = `You route a player's input in a tabletop roleplaying game.

Answer "skill_check" when the player attempts something that could plausibly fail and where
failure would matter: fighting, sneaking, climbing, picking a lock, persuading someone
reluctant, casting a difficult spell.

Answer "narrate" for everything else: looking around, moving somewhere safe, talking without
stakes, waiting, or asking a question.

Reply with JSON only.`

// Route classifies the input. On any failure it returns KindNarrate: narrating is always a
// safe fallback, whereas a spurious skill check would roll dice the player did not ask for.
func (r *Router) Route(ctx context.Context, input string) (string, error) {
	out, err := r.client.Chat(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: routerSystem},
			{Role: kobold.RoleUser, Content: input},
		},
		MaxTokens: 24,
		// Near-deterministic: routing is a judgement that should not vary run to run.
		Temperature: 0.1,
		Grammar:     RouterGrammar,
	})
	if err != nil {
		return KindNarrate, err
	}

	var parsed struct {
		Type string `json:"type"`
	}
	// The grammar can fail silently, so treat the reply as untrusted text.
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &parsed); err != nil {
		return KindNarrate, nil
	}
	if parsed.Type == KindSkillCheck {
		return KindSkillCheck, nil
	}
	return KindNarrate, nil
}
