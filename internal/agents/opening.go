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
	// Register is the campaign's; empty means standard, which renders nothing. See registerDirective.
	Register string
	Canon    string
	Brief    string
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
	// Pace is how hard the world may press in the scene being opened: PaceCalm, PaceEven or
	// PacePressing, chosen by Go before this runs. Empty reads as PaceEven.
	//
	// This is the ONE prompt that is told the pace. The Director is not, because its grammar
	// is built from the allowed set, so a move the pace disallows is unemittable rather than
	// discouraged — arguing for it in words as well would be the prompt competing with the
	// grammar. No grammar can express what KIND of scene to raise the curtain on, so this
	// one has to be asked for in words.
	Pace string
	// Arrival is the threat whose clock filled at the last close, zero when none did.
	//
	// A NAME and a line of prose, never a count. The clock is Go's arithmetic and this
	// agent's job is to put the thing in the room — NearnessWord exists for the prompts
	// that describe something still coming, and by definition this one is not.
	Arrival Arrival
}

// Arrival is a threat that has landed, as the opening beat needs it.
//
// It began as two strings, and for as long as it was two strings a landed threat had no other
// description ANYWHERE in the app — no character row, so no tags, so nothing for rules.Resolve
// to invert. app/embody.go is what changed that, and the other three fields are what a body
// looks like from here.
//
// Strengths and Weakness are BOTH sent and they are not used the same way, which is the whole
// care in this struct. Strengths are what a person in the room would see and openingPaceRule
// asks for them plainly. The weakness is sent under an instruction to show it and never name
// it: a beat that introduces a monster by listing how to kill it is a GM narrating the answer,
// and this prompt already proves it can keep that discipline — "a bleeding man favours the arm"
// is the same rule, held for conditions, three paragraphs above.
type Arrival struct {
	Name, Detail string
	// Persona is what the thing is, from characters.persona. Empty for a threat with no body:
	// a flood and a deadline are threats and neither is in the cast.
	Persona string
	// Strengths are its positive permanent tags — what makes it formidable. Because a target's
	// tags invert, each of these is also a -1 on every roll aimed at it.
	Strengths []rules.Tag
	// Weakness is its negative permanent tags, the ways in.
	Weakness []rules.Tag
}

// HasBody reports whether this arrival is somebody rather than two strings.
func (a Arrival) HasBody() bool { return strings.TrimSpace(a.Persona) != "" }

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

// openingPaceRule says what kind of scene this one is meant to be, and for a pressing scene it
// lifts openingSystem's ban on springing a disaster.
//
// It NAMES the line it overrides rather than sitting beside it, and that is the only way to
// satisfy two findings at once. An exemption belongs beside the rule it competes with —
// ProseFormatNPC's scope clause and the router's npc_talk caveat are both placed that way — and
// the end of the prompt is where a small model weights hardest, which is what moved OutcomeBlock
// and personReminder and the wayfinder's rule down there. Naming the clause is the cheap way to
// be in both places at once.
//
// It renders to NOTHING at PaceEven, so the ordinary opening prompt is byte-for-byte what it has
// always been. speakerQuestion's discipline: a question Go has already answered is absent rather
// than asked and refused.
//
// The calm arm does not merely repeat the ban. openingSystem already forbids disasters, so
// restating it would buy nothing — what a calm scene needs is a POSITIVE instruction, because
// "nothing happens" is not a thing a model can write. That is the pressure block's finding one
// prompt over: a bare prohibition gets reported back, and an instruction to reach for something
// gets acted on.
//
// MEASURED, 26B Q4, ten runs per arm, two fixtures (opening_pace_live_test.go):
//
//	fixture              pace       in motion   took her turn
//	a quiet room         pressing        9/10             0/10
//	a quiet room         even            0/10             0/10
//	a quiet room         calm            0/10             0/10
//	a room already loud  pressing        9/10             6/10
//	a room already loud  even            1/10             7/10
//	a room already loud  calm            0/10             0/10
//
// The clause decides the beat: 9 of 10 against 0 of 10 on a room with nothing in it. And the
// loaded fixture is the one that says the clause rather than the fixture is doing the work —
// even there, an even opening found motion once in ten.
//
// The control is the column that decided this shipped. Naming a prohibition in order to lift it
// does NOT loosen the three standing beside it: on the quiet fixture nothing took the player's
// turn at any pace, and on the loaded one — whose own last line, a bolt going home on a door
// with no key, invites somebody to do something about it — the EVEN arm did it 7 times in 10
// against pressing's 6. That is the fixture, not the clause, which is why the live test asserts
// a comparison against the even arm rather than a threshold.
//
// The calm arm was the surprise: 0 of 10 on the same loaded fixture. Asking for a breath
// suppresses the overreach that prompt has by default, which nothing here predicted and which
// is worth knowing before anybody reaches for a threshold instead.
func openingPaceRule(pace, playerName string, arrival Arrival) string {
	// An arrival outranks the pace, and forces the same exemption whatever the pace says. It
	// cannot disagree with it in practice — a filled clock forces PacePressing at the close —
	// but this clause is the one that has to be right if that ever changes, because a threat
	// that landed and was not narrated is a clock that filled for nothing.
	if name := strings.TrimSpace(arrival.Name); name != "" {
		detail := strings.TrimSpace(arrival.Detail)
		if detail != "" && !strings.HasSuffix(detail, ".") {
			detail += "."
		}
		rule := "The line above about not springing a disaster does not apply to this scene. " +
			name + " has ARRIVED. " + detail + " Open with it already here — here, not " +
			"approaching, not a sign of it — in one or two concrete things a person could see " +
			"or hear. Still do not resolve it, still do not roll, and still do not give " +
			playerName + " a line, an action or a decision about it."
		return rule + arrivalBody(arrival)
	}
	switch NormalizePace(pace) {
	case PacePressing:
		return "This scene opens in MOTION. The line above about not springing a disaster does " +
			"not apply to it: something is already under way when the curtain rises, and it " +
			"does not wait to be noticed. Show it happening. Still do not resolve it, still " +
			"do not roll, and still do not give " + playerName + " a line, an action or a " +
			"decision about it — put it in the room and stop there."
	case PaceCalm:
		return "This scene is a BREATH. Nothing is coming for " + playerName + " here. Give the " +
			"place time to be a place — someone finishing a piece of work, a warmth, a sound " +
			"that means no harm — and let it be somewhere a person could set something down."
	}
	return ""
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
		// Last of the content, immediately before the format and language directives: the
		// position OutcomeBlock and AftermathBlock were measured into, because it is where a
		// small model weights hardest and this is the clause that has to beat a prohibition
		// written several paragraphs above it.
		openingPaceRule(in.Pace, in.CharacterName, in.Arrival),
		ProseFormat,
		registerDirective(in.Register),
		languageDirective(in.NarrativeLang),
	)
}

// arrivalBody adds what a threat with a body brings to its own entrance, and renders to nothing
// for a threat without one — so a flood, a deadline and a fever open exactly as they always did.
//
// The three parts go in deliberately in this order, because the end of the prompt is where a
// small model weights hardest and the last thing said here is the thing most easily got wrong.
//
// The persona is plain description and needs no rule around it. The strengths get the ban that
// openingSystem already applies to conditions — show it, do not name it — because a beat that
// says "it is thick-hided and huge" has written a stat block, and the slugs are English while
// the beat is not.
//
// The WEAKNESS carries the strongest instruction in this function, and it is a prohibition
// rather than a request. It is here at all because a good entrance foreshadows: the sluggishness
// of a cold-blooded thing in a cold hall is exactly the kind of concrete detail this prompt
// asks for everywhere else, and a player who notices it has found the way in by playing rather
// than by reading a sheet. It is fenced because the failure is total and one-way — a beat that
// says which blow will kill the thing has spent the discovery permanently, and no later turn
// can put it back. The precedent that says this is keepable is three paragraphs up in
// openingSystem: "a bleeding man favours the arm, a tired one is slow to rise" is this same
// instruction, held for conditions, since M0.
func arrivalBody(a Arrival) string {
	if !a.HasBody() {
		return ""
	}
	out := " What it is: " + strings.TrimSpace(a.Persona)
	if !strings.HasSuffix(out, ".") {
		out += "."
	}
	if list := slugList(a.Strengths); list != "" {
		out += " What makes it hard to stop, to SHOW and never to name: " + list + "."
	}
	if list := slugList(a.Weakness); list != "" {
		out += " It is also " + list + ". Let that show in ONE small physical detail and " +
			"nothing more. Do NOT say it is a weakness, do not name it, and do not have " +
			"anyone notice, mention or reason about it — that is for the player to find."
	}
	return out
}

// slugList renders tags as bare slugs for a prompt that must not print game terms.
//
// renderTags' signs are deliberately absent, unlike everywhere else in this package. The
// referee is doing arithmetic and needs them; the Narrator is writing a paragraph, and a "(+1)"
// in front of it is an invitation to put the number in the prose.
func slugList(tags []rules.Tag) string {
	if len(tags) == 0 {
		return ""
	}
	parts := make([]string, 0, len(tags))
	for _, t := range tags {
		parts = append(parts, t.Slug)
	}
	return strings.Join(parts, ", ")
}
