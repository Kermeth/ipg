package agents

import (
	"context"
	"fmt"
	"strings"

	"ipg/internal/kobold"
	"ipg/internal/rules"
)

// OpeningInput is everything the Narrator needs to raise the curtain on a new scene.
type OpeningInput struct {
	NarrativeLang string
	Canon         string
	Brief         string
	// StorySoFar is the rolled-up account of earlier scenes, and LastScene the one that just
	// closed. Both are given because they answer different questions: the first is where the
	// campaign stands, the second is what the player was doing thirty seconds ago.
	StorySoFar string
	LastScene  string
	// CharacterName and Persona name the player. Naming them matters more here than anywhere
	// else: with nobody in the transcript yet, a pronoun has nothing at all to attach to.
	CharacterName string
	Persona       string
	// Tags are what the player still carries across the boundary — a wound does not heal
	// because a scene ended, and the opening should not describe someone who is fine.
	Tags []rules.Tag
	// Present is who is still around, by name. Empty means the player is alone.
	Present []string
}

// openingSystem is the Narrator's brief for a scene change.
//
// The hard part is restraint. Asked to "open a scene" a model will happily invent a fight, an
// ambush and a prophecy, which robs the player of the decision the scene exists to offer. The
// instructions therefore say what NOT to do at least as loudly as what to do.
const openingSystem = `You are the Narrator of a tabletop roleplaying game. The previous scene has ended.

Open the next one. Move time or place forward — later that evening, the road out of town, the
hall beyond the door — and establish where the player character is now and what is in front of
them. Ground it in one or two concrete details a person could see, hear or smell.

Three to five sentences, present tense.

Do not resolve anything. Do not decide what the player character says, does, thinks or feels,
and do not put them mid-action. Do not roll dice or state outcomes. Do not start a fight or
spring a disaster: offer a situation, and let the player choose what to do with it.

End on something they can answer.`

// Open streams the Narrator's opening beat for a new scene.
//
// A separate method rather than Narrate with a synthetic player line, because the job is a
// different one: there is no action to respond to, and the prompt's whole burden is stopping
// the model from inventing one on the player's behalf.
func (n *Narrator) Open(ctx context.Context, in OpeningInput, onChunk func(string) error) error {
	return n.client.ChatStream(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: n.openingPrompt(in)},
			// A user turn is needed for the chat template to produce an assistant reply at all;
			// a bare system prompt leaves an instruct model with nothing to answer.
			{Role: kobold.RoleUser, Content: "Begin the new scene."},
		},
		MaxTokens:   n.MaxTokens,
		Temperature: n.Temperature,
		Stop:        []string{"\nPlayer:", "\nYou say:", "\n> "},
	}, onChunk)
}

func (n *Narrator) openingPrompt(in OpeningInput) string {
	character := in.CharacterName
	if in.Persona != "" {
		character += " — " + in.Persona
	}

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

	present := "No one else is with " + in.CharacterName + "."
	if len(in.Present) > 0 {
		present = strings.Join(in.Present, ", ") +
			" may still be nearby, if it makes sense that they are."
	}

	return join(
		openingSystem,
		section("World", in.Canon),
		section("Campaign", in.Brief),
		section("The story so far", in.StorySoFar),
		section("The scene that just ended", in.LastScene),
		section("Player character", character),
		section("Still affecting them", tags),
		section("Others", present),
		ProseFormat,
		languageDirective(in.NarrativeLang),
	)
}
