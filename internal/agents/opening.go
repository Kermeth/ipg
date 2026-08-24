package agents

import (
	"context"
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
	// Present is who is still around, and what is still true of them. Empty means the player
	// is alone.
	Present []Presence
	// CardBlock and LongTermGoal are as on NarratorInput. The goal earns its place here more
	// than anywhere: an opening prompt otherwise has nothing to aim a new scene at.
	CardBlock    string
	LongTermGoal string
	// Objectives is what the player is working on, already rendered by ObjectiveBlock.
	//
	// It earns its place here as much as the long-term goal does: an opening has no transcript
	// behind it, so without this the only thing a new scene can be aimed at is a goal that has
	// not moved since the campaign began.
	Objectives string
	// Place is where the new scene is, already rendered by PlaceBlock. Inherited from the
	// scene that just closed, because ending a scene is a transition and not a journey: the
	// player is still in the tavern unless they walk out of it.
	Place string
	// Gear is what the player has on them, already rendered by GearBlock.
	//
	// It earns its place here for the reason Present carries everyone's tags: a scene opening
	// is exactly where continuity is lost. The transcript has just been cleared, so nothing
	// else in this prompt remembers that the mail was split in the fight that ended the last
	// scene — and a suppressed grant is INVISIBLE here, because Tags is what the player still
	// carries and a broken thing has quietly stopped contributing to it.
	//
	// MEASURED (opening_gear_live_test.go), ten runs per arm on a 26B Q4, and the shape of the
	// win is different from the Narrator's. On an ORDINARY opening the block is inert: the mail
	// went unmentioned 10/10 in both arms, because a scene opening is about place and mood and
	// does not take stock of anybody's kit. Where the PLACE puts the gear in frame — "her kit
	// is spread on the boards" — the bare arm still mentioned the mail 0/10 while this one
	// mentioned it 10/10 and called it sound 0 times out of those 10. So the block is not
	// merely keeping an existing mention honest here; it is what lets the beat use the thing at
	// all, and the damage arrives as scenery ("a single broken link in her mail shirt glints
	// dully") rather than as a list. The inventory control was 0/10 in every arm.
	Gear string
}

// Presence is one character a new scene may open with, and the state they are in.
//
// Their tags travel with them because a scene opening is exactly where continuity is lost: the
// transcript has been cleared, so nothing else in the prompt remembers that the smith was
// bleeding when the last scene ended.
type Presence struct {
	Name string
	Tags []rules.Tag
}

// openingSystem is the Narrator's brief for a scene change.
//
// The hard part is restraint. Asked to "open a scene" a model will happily invent a fight, an
// ambush and a prophecy, which robs the player of the decision the scene exists to offer. The
// instructions therefore say what NOT to do at least as loudly as what to do.
const openingSystem = `You are the Narrator of a tabletop roleplaying game. The previous scene has ended.

Open the next one. Move time forward — later that evening, the small hours, the next morning —
and establish what is now in front of the player character. Ground it in one or two concrete
details a person could see, hear or smell. If a place is named below, the scene is still there;
otherwise you may move them somewhere adjacent and say where.

Say plainly how everyone stands. A wound, an exhaustion or anything else carried out of the
last scene is still carried: show it in how someone looks, moves or holds themselves. Do not
list conditions and do not name them as game terms — a bleeding man favours the arm, a tired
one is slow to rise. Anyone with nothing listed against them is simply well.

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
	present := "No one else is with " + in.CharacterName + "."
	if len(in.Present) > 0 {
		lines := make([]string, 0, len(in.Present)+1)
		// Still optional. The cast is not obliged to follow the player into the next scene, and
		// forcing everyone into it would make every opening a reunion.
		lines = append(lines, "These people may still be nearby, if it makes sense that they are."+
			" Whoever is in the scene, show the state they are in:")
		for _, p := range in.Present {
			state := renderLabels(p.Tags)
			if state == "" {
				state = "nothing marking them"
			}
			lines = append(lines, "- "+p.Name+" — "+state)
		}
		present = strings.Join(lines, "\n")
	}

	return join(
		openingSystem,
		// The opening is the one prose agent that may still put words in a character's mouth;
		// see othersMaySpeak for why it keeps what the Narrator lost.
		othersMaySpeak,
		silenceRule(in.CharacterName),
		section("World", in.Canon),
		section("Campaign", in.Brief),
		section("The story so far", in.StorySoFar),
		section("The scene that just ended", in.LastScene),
		section("Where you are", in.Place),
		section("Player character", playerBlock(in.CharacterName, in.Persona, in.LongTermGoal, in.CardBlock)),
		section("What "+in.CharacterName+" is working on", in.Objectives),
		section("Still affecting "+in.CharacterName, renderLabels(in.Tags)),
		section("What "+in.CharacterName+" has to hand", in.Gear),
		section("Others", present),
		ProseFormat,
		languageDirective(in.NarrativeLang),
	)
}
