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
	KindNPCTalk    = "npc_talk"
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

Answer "skill_check" only when the player is DOING something right now whose outcome is in
doubt: striking, dodging, sneaking past, climbing, picking a lock, casting a difficult spell,
persuading someone reluctant, making a physical advance on someone. Set "target" to who or
what they act upon.

An ADVANCE splits the same way getting ready does. Reaching for somebody, closing the distance,
taking a hand, kissing, undressing them: something is being attempted and it can be refused, so
answer "skill_check" and set "target" to that person. Flirting in WORDS is not an attempt —
complimenting them, teasing, saying what they would like to do — so answer "npc_talk" for that,
exactly as for any other thing said to somebody present.

A REQUEST counts too. When the player asks somebody present to do something whose outcome is
in doubt — tend a wound, mend a broken blade, force a door, carry them across — answer
"skill_check" even though the player spoke, because a real attempt is about to be made and it
can fail. Set "target" to the person being asked. Asking ABOUT a thing is not asking FOR it:
"can you close this wound?" is a skill check, "how did you learn to heal?" is npc_talk.

Getting ready is NOT a skill check. Drawing a weapon, bracing, holding a stance, squaring up,
staring someone down, refusing to back down, threatening, or saying what they are about to do:
nothing has been attempted yet, so there is nothing to find out. If they speak while doing it,
answer "npc_talk". If they say nothing, answer "narrate".

Something already done is not a skill check either. When the player refers back to a thing
that has happened — a theft they got away with, a guard they slipped past, a fight they walked
out of, somebody they met before — they are recounting it, not attempting it. The outcome is
already settled, so there is nothing left to find out. Naming a person inside a memory is not
acting on that person and not speaking to them: if the player is telling somebody present
about it, "target" is the person they are TELLING, never the person in the story.

Answer "npc_talk" when the player says something to a character who is present, UNLESS what
they are saying is a request for something to be done — that is the skill check above, even
though they spoke. Speech still counts when they describe a gesture or a stance while they
speak. Set "target" to that
character's exact name from the list. If they speak to someone who is plainly there but not
listed — someone the story has just introduced — name them anyway.

When the player both moves and speaks in the same line, ask whether a blow was actually thrown
or a real attempt made. Lunging, striking, leaping, grabbing, slipping past: "skill_check",
even when shouted.

Answer "narrate" for everything else: looking around, moving somewhere safe, waiting, getting
ready, or acting on the world at large. Leave "target" empty.

Reply with JSON only.`

// Decision is the router's classification.
type Decision struct {
	Kind string `json:"type"`
	// Target is who the player acts upon or speaks to; empty for plain narration.
	Target string `json:"target"`
	// NewTarget is someone the player addressed who is not in the cast yet — a character the
	// Narrator introduced in prose. Derived from Target, never parsed.
	NewTarget string `json:"-"`
}

// Route classifies the input against the characters present.
//
// On any failure it returns KindNarrate: narrating is always safe, whereas a spurious skill
// check would roll dice the player never asked for, and a spurious npc_talk would put words
// in the mouth of someone who is not there.
func (r *Router) Route(ctx context.Context, input string, present []string) (Decision, error) {
	system := routerSystem
	if len(present) > 0 {
		system += "\n\nCharacters present: " + strings.Join(present, ", ")
	} else {
		system += "\n\nNo other characters are present, so never answer npc_talk."
	}

	out, err := r.client.Chat(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: system},
			{Role: kobold.RoleUser, Content: input},
		},
		MaxTokens: 48,
		// Near-deterministic: routing is a judgement that should not vary run to run.
		Temperature: 0.1,
		Grammar:     RouterGrammar,
	})
	if err != nil {
		return Decision{Kind: KindNarrate}, err
	}

	// The grammar can fail silently, so treat the reply as untrusted text.
	var parsed Decision
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &parsed); err != nil {
		return Decision{Kind: KindNarrate}, nil
	}
	parsed.Target = strings.TrimSpace(parsed.Target)

	switch parsed.Kind {
	case KindSkillCheck:
		return parsed, nil
	case KindNPCTalk:
		// An npc_talk naming nobody has no one to answer; narrate instead of guessing.
		if parsed.Target == "" {
			return Decision{Kind: KindNarrate}, nil
		}
		if containsFold(present, parsed.Target) {
			return parsed, nil
		}
		// Someone the story introduced but the cast has never held. If the name is usable
		// they can be brought into being and answer for themselves; if it is not, narrating
		// is still the safe fallback.
		if name := ProposedName(parsed.Target); name != "" {
			return Decision{Kind: KindNPCTalk, Target: parsed.Target, NewTarget: name}, nil
		}
		return Decision{Kind: KindNarrate}, nil
	default:
		return Decision{Kind: KindNarrate, Target: parsed.Target}, nil
	}
}

// containsFold reports whether name matches an entry case-insensitively.
func containsFold(names []string, name string) bool {
	for _, n := range names {
		if strings.EqualFold(strings.TrimSpace(n), strings.TrimSpace(name)) {
			return true
		}
	}
	return false
}
