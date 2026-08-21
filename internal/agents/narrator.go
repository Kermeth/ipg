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
	// CardBlock is the player character's card, already rendered and budgeted by
	// internal/memory. Secrets, voice and speech samples are deliberately absent from it;
	// see memory.narratorCardOrder for why.
	CardBlock string
	// LongTermGoal is what the player is ultimately after, so the story can be aimed at it.
	// Never their next step: that would be telling the Narrator what the player does.
	LongTermGoal string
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
		"Describe what happens in response to " + in.CharacterName + "'s action: concrete, sensory, present tense.",
		"Two to four sentences.",
		silenceRule(in.CharacterName),
		"Never invent dice results, and never contradict the world rules below.",
	}, " ")

	return join(
		role,
		section("World", in.Canon),
		section("Campaign", in.Brief),
		section("The story so far", in.StorySoFar),
		section("Player character", playerBlock(in.CharacterName, in.Persona, in.LongTermGoal, in.CardBlock)),
		section("Currently affecting them", renderLabels(in.Tags)),
		section("Resolved outcome to describe", in.Outcome),
		ProseFormat,
		languageDirective(in.NarrativeLang),
	)
}

// silenceRule forbids the one thing a rich character description reliably provokes.
//
// Measured, five turns of ordinary play against a 26B Q4: with only a name and a one-line
// persona the Narrator quoted the player 0 times out of 5; given a card — appearance, manner,
// background, beliefs, fears — it quoted them 5 times out of 5, inventing "Out of the way."
// and "You have been following me." on the player's behalf. More material to write with is
// more temptation to perform, and the old wording ("Never speak for the player") was both
// unnamed and easy to read as being about narration rather than dialogue.
//
// Named, because a pronoun collides with the "you" of the instructions — the same finding that
// governs every other prompt here. Specific to the player, because everyone ELSE speaking is
// wanted: the bartender shouting across the room is good narration.
func silenceRule(name string) string {
	return "Other people may speak, and should. " + name +
		" may not: their words are the player's to write, never yours. " +
		"Never put a line of dialogue in " + name + "'s mouth, and never decide what " +
		name + " does, thinks or feels next."
}

// playerBlock renders everything a narrating agent knows about the player character.
//
// One section rather than several. A "## Appearance" heading of its own is an instruction to
// describe appearance every single turn, and each extra section pushes the format and language
// directives further from the end of the prompt, which is where a small model weights them
// most. Shared with the scene opening, which wants exactly the same thing.
func playerBlock(name, persona, longTermGoal, card string) string {
	head := name
	if persona != "" {
		head += " — " + persona
	}
	parts := []string{head}
	if card != "" {
		// Labelled, so the description reads as something to describe them WITH rather than a
		// character sheet to act from. On its own this was not enough; it earns its place
		// beside the rule in the role text, not instead of it.
		parts = append(parts, "This is for describing "+name+", not for speaking as them:\n"+card)
	}
	if longTermGoal != "" {
		// Phrased as a want, not an instruction: the Narrator aims the world at it, and the
		// player decides whether to walk towards it.
		parts = append(parts, "What "+name+" is ultimately after: "+longTermGoal)
	}
	return join(parts...)
}

// renderLabels renders tags as the player sees them, for an agent writing prose. The skill
// check gets slugs instead; see renderTags.
func renderLabels(tags []rules.Tag) string {
	if len(tags) == 0 {
		return ""
	}
	parts := make([]string, 0, len(tags))
	for _, t := range tags {
		sign := "+"
		if t.Polarity < 0 {
			sign = "-"
		}
		parts = append(parts, fmt.Sprintf("%s%s", sign, t.Label))
	}
	return strings.Join(parts, ", ")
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
