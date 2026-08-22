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
	PlayerName string
	// Happening is the beat the Narrator just wrote, when this character is answering into a
	// narrated moment rather than being spoken to directly.
	//
	// It reaches them through the SYSTEM prompt rather than as another message, and that is
	// not tidiness. The transcript is a strict user/assistant alternation ending in the
	// player's line, and the narration belongs after that line; appending it as a second
	// assistant message would leave the request ending on an assistant turn, which is a shape
	// the chat template is not built for. As a section it is simply what the character can see
	// as they open their mouth — which is what it is.
	//
	// Empty on an ordinary npc_talk turn, where the player spoke to them and there is no beat
	// in between.
	Happening string
	// Beat is the Director's move, as its gloss, on the beats where the move is one only a
	// person can make — see Move.Voiced. Empty otherwise, which is nearly always: a character
	// acting on their own digest is the normal case and the better one.
	Beat        string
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
		section("What just happened in front of you", happeningBlock(in.Happening, in.PlayerName)),
		section("What you do this beat", beatBlock(in.Beat)),
		ProseFormat,
		languageDirective(in.NarrativeLang),
	)
}

// happeningBlock hands the character the beat the Narrator just wrote.
//
// The closing line is the load-bearing part. Given a paragraph of prose and no instruction, a
// small model summarises it — "So the lantern has gone out" — which is the pressure block's
// finding in a different agent: text with no stated purpose gets reported back. It is here to
// be reacted to, and saying so is what turns it into a reaction.
//
// It also carries the one prohibition that a narrated beat makes tempting. npcSystem already
// forbids describing the world, but a character handed a description of the world will
// continue it unless told that the description is finished.
func happeningBlock(happening, playerName string) string {
	if strings.TrimSpace(happening) == "" {
		return ""
	}
	who := playerName
	if who == "" {
		who = "them"
	}
	return happening + "\n\nThis has already been described and does not need describing again. " +
		"You saw it. Answer into it — speak, or do the one thing you would do — the way someone " +
		"with your own business here would, not as a comment on " + who + "'s."
}

// beatBlock is the Director's move, handed to the person who can actually make it.
//
// Same wording as the Narrator's moveBlock and for the same reason: the gloss, never the slug,
// and never named aloud. What changes is who receives it. A move like "offer what is wanted and
// name what it costs" is a sentence somebody says, so on those beats the instruction goes to
// the mouth rather than to the room.
func beatBlock(gloss string) string {
	if gloss = strings.TrimSpace(gloss); gloss == "" {
		return ""
	}
	return gloss + "\nDo this in what you say and do, without naming it or explaining it."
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
