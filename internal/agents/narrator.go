package agents

import (
	"context"
	"fmt"
	"strings"

	"ipg/internal/kobold"
	"ipg/internal/rules"
)

// NarratorInput is everything the Narrator needs for one turn.
type NarratorInput struct {
	// NarrativeLang is the campaign's language code; the directive is built from it.
	NarrativeLang string
	// Canon is the assembled world block: premises, laws, tone, faction codes.
	Canon string
	// Brief is the campaign's one-paragraph premise.
	Brief string
	// StorySoFar is the rolled-up account of earlier scenes. It is what keeps a fifty-session
	// campaign coherent once the verbatim window has scrolled past everything that happened.
	StorySoFar string
	// Character is the player character's name and description.
	CharacterName string
	Persona       string
	// Tags currently on the player character, rendered for the model to notice.
	Tags []rules.Tag
	// History is the recent transcript, oldest first.
	History []Exchange
	// PlayerInput is what the player just typed.
	PlayerInput string
	// Outcome, when non-empty, is the already-resolved roll the Narrator must describe.
	// Empty during M4, where the Narrator simply responds to input.
	Outcome string
}

// Exchange is one prior turn.
type Exchange struct {
	Role    string // "player" or "narrator"
	Content string
}

// Narrator streams prose describing what happens.
type Narrator struct {
	client *kobold.Client
	// MaxTokens caps a single narration. Local generation is slow and a runaway reply is
	// the difference between a responsive turn and an abandoned one.
	MaxTokens   int
	Temperature float64
}

// NewNarrator builds the agent with defaults tuned for prose rather than structure.
func NewNarrator(client *kobold.Client) *Narrator {
	return &Narrator{client: client, MaxTokens: 320, Temperature: 0.8}
}

// systemPrompt builds the Narrator's instructions.
//
// The order is deliberate: role, then canon, then the specific situation, then the language
// directive last. Canon leads because it is the part that must never be contradicted, and
// the directive trails because a small model weights the end of a system prompt most.
func (n *Narrator) systemPrompt(in NarratorInput) string {
	role := strings.Join([]string{
		"You are the Narrator of a tabletop roleplaying game.",
		"Describe what happens in response to the player's action: concrete, sensory, present tense.",
		"Two to four sentences. Never speak for the player or decide what they do next.",
		"Never invent dice results, and never contradict the world rules below.",
	}, " ")

	var tags string
	if len(in.Tags) > 0 {
		parts := make([]string, 0, len(in.Tags))
		for _, t := range in.Tags {
			sign := "+"
			if t.Polarity < 0 {
				sign = "-"
			}
			parts = append(parts, fmt.Sprintf("%s%s", sign, t.Label))
		}
		tags = strings.Join(parts, ", ")
	}

	character := in.CharacterName
	if in.Persona != "" {
		character += " — " + in.Persona
	}

	return join(
		role,
		section("World", in.Canon),
		section("Campaign", in.Brief),
		section("The story so far", in.StorySoFar),
		section("Player character", character),
		section("Currently affecting them", tags),
		section("Resolved outcome to describe", in.Outcome),
		ProseFormat,
		languageDirective(in.NarrativeLang),
	)
}

// messages builds the chat request: one system message, then the transcript, then the
// player's input. Using real roles rather than one flattened blob lets KoboldCpp apply the
// model's own chat template, which is what makes a small instruct model follow instructions
// at all.
func (n *Narrator) messages(in NarratorInput) []kobold.Message {
	msgs := make([]kobold.Message, 0, len(in.History)+2)
	msgs = append(msgs, kobold.Message{Role: kobold.RoleSystem, Content: n.systemPrompt(in)})

	for _, e := range in.History {
		role := kobold.RoleAssistant
		if e.Role == "player" {
			role = kobold.RoleUser
		}
		msgs = append(msgs, kobold.Message{Role: role, Content: e.Content})
	}

	msgs = append(msgs, kobold.Message{Role: kobold.RoleUser, Content: in.PlayerInput})
	return msgs
}

// Narrate streams the Narrator's reply, calling onChunk for each fragment.
func (n *Narrator) Narrate(ctx context.Context, in NarratorInput, onChunk func(string) error) error {
	return n.client.ChatStream(ctx, kobold.ChatRequest{
		Messages:    n.messages(in),
		MaxTokens:   n.MaxTokens,
		Temperature: n.Temperature,
		// The model sometimes starts speaking as the player. Cutting at these markers is
		// cheaper and more reliable than asking it not to.
		Stop: []string{"\nPlayer:", "\nYou say:", "\n> "},
	}, onChunk)
}
