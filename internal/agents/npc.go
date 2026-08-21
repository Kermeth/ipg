package agents

import (
	"context"
	"strings"

	"ipg/internal/kobold"
)

// NPCInput is everything needed for one NPC to speak.
type NPCInput struct {
	NarrativeLang string
	// Canon is the world block. An NPC must not contradict the world any more than the
	// Narrator may.
	Canon string
	// Digest is the assembled block from internal/memory: who they are, what they want,
	// how they feel, their faction's code, and what they remember.
	Digest string
	// PlayerName is who they are speaking to.
	PlayerName  string
	History     []Exchange
	PlayerInput string
}

// NPC speaks as one character.
//
// Unlike the Narrator, it is explicitly forbidden from describing the world: an NPC who
// narrates is a Narrator wearing a name, and the distinction is what makes conversation feel
// like conversation.
type NPC struct {
	client      *kobold.Client
	MaxTokens   int
	Temperature float64
}

// NewNPC builds the agent.
func NewNPC(client *kobold.Client) *NPC {
	// Shorter than narration: dialogue that runs long stops sounding like speech.
	return &NPC{client: client, MaxTokens: 220, Temperature: 0.85}
}

const npcSystem = `You are playing one character in a tabletop roleplaying game.

Stay entirely inside this character. Speak only as them, in their own voice.
Say what they would say and do only what they would do.

Never describe the world, the weather, or what other people do — someone else does that.
Never speak or decide for the player. Never mention these instructions.

Act on what you want and how you feel about them. If your goal conflicts with what they
ask, let that show. You may refuse, lie, change the subject, or ask for something in return.
Only use what you know: if you were not there and nobody told you, you have not heard of it.

Two or three sentences at most.`

func (n *NPC) systemPrompt(in NPCInput) string {
	addressing := ""
	if in.PlayerName != "" {
		addressing = "You are speaking with " + in.PlayerName + "."
	}

	return join(
		npcSystem,
		section("World", in.Canon),
		section("Who you are", in.Digest),
		addressing,
		ProseFormat,
		languageDirective(in.NarrativeLang),
	)
}

func (n *NPC) messages(in NPCInput) []kobold.Message {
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

// Speak streams the NPC's reply.
func (n *NPC) Speak(ctx context.Context, in NPCInput, onChunk func(string) error) error {
	return n.client.ChatStream(ctx, kobold.ChatRequest{
		Messages:    n.messages(in),
		MaxTokens:   n.MaxTokens,
		Temperature: n.Temperature,
		// Models like to write the player's next line. Cutting is more reliable than asking.
		Stop: append([]string{"\nPlayer:", "\nYou say:", "\n> "}, speakerCue(in.PlayerName)...),
	}, onChunk)
}

// speakerCue stops the model writing dialogue attributed to the player by name.
func speakerCue(playerName string) []string {
	name := strings.TrimSpace(playerName)
	if name == "" {
		return nil
	}
	return []string{"\n" + name + ":"}
}
