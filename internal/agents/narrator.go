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
	// Move is the beat the Director chose, rendered as its gloss in the campaign's language,
	// and MoveTarget is who it lands on when it lands on someone.
	//
	// The Narrator is not told the slug: a slug is a key for Go to reason about, and a model
	// handed "take-away-their-footing" writes about footing. The gloss is the instruction.
	Move       string
	MoveTarget string
	// Pressures is what the other people in the scene want, one line each, already rendered
	// by memory.Pressures.
	//
	// The Narrator had none of this. Goals, next steps and dispositions went only to the NPC
	// agent's own digest, so the agent writing the scene knew what the player was after and
	// what nobody else was — and a world with no wants in it can only answer the player.
	Pressures string
	// Objectives is what the player is working on, already rendered by ObjectiveBlock.
	//
	// The Narrator has always known the player's LONG-TERM goal, which never changes, and
	// nothing about the three things they are actually chasing this week.
	Objectives string
	// Place is where the scene is, already rendered by PlaceBlock. Empty when the campaign
	// has never named anywhere, which is every campaign before M12 and any that never uses
	// places at all.
	Place string
	// Round is the mechanical digest of the enemies' actions this round, already rendered by
	// RoundBlock. Empty when no fight is running, which is most turns.
	Round string
	// PlayerInput is what the player just typed.
	PlayerInput string
	// Outcome, when non-empty, is the already-resolved roll the Narrator must describe.
	// Empty during M4, where the Narrator simply responds to input.
	Outcome string
	// Aftermath is what the roll CHANGED, already rendered by AftermathBlock.
	//
	// Outcome and this are not recoverable from each other, which is the whole reason both
	// exist. `2d6=6 -exposed +suspicious-of-you = 6 -> MISS` says what the dice were and what
	// band they fell in; it does not say that missing cost the player a wound. For every
	// milestone up to this one it was the only thing the Narrator got, so an agent describing
	// a failed ambush wrote a blade glancing off a gambeson and a guard stumbling clear —
	// accurate about the miss, silent about the price — and the player found out they were
	// hurt by opening their character sheet.
	Aftermath string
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
		"You describe the WORLD as it answers " + in.CharacterName + "'s action: the place, the light, " +
			"the weather, objects, sounds, distance, and what the action changed. Concrete, sensory, present tense.",
		"Two to four sentences.",
		castRule(),
		silenceRule(in.CharacterName),
		"Never invent dice results, and never contradict the world rules below.",
	}, " ")

	return join(
		role,
		section("World", in.Canon),
		section("Campaign", in.Brief),
		section("The story so far", in.StorySoFar),
		section("Where you are", in.Place),
		section("Player character", playerBlock(in.CharacterName, in.Persona, in.LongTermGoal, in.CardBlock)),
		section("What "+in.CharacterName+" is working on", in.Objectives),
		section("Currently affecting them", renderLabels(in.Tags)),
		section("What the people here want", pressureBlock(in.CharacterName, in.Pressures)),
		section("Resolved outcome to describe", in.Outcome),
		section("What everyone else did this round", in.Round),
		section("Your move this beat", moveBlock(in.Move, in.MoveTarget, in.CharacterName)),
		// Last of the situation blocks, immediately before the format and language directives.
		// Measured: sitting beside the readout, one consequence of two was reliably shown and
		// the other dropped — the beat has a move, a round and a roll competing for two to four
		// sentences, and this is the block that must survive that competition, because it is
		// the only one describing something already written to the database. The end of the
		// prompt is where a small model weights hardest, which is why the directives live there.
		section("What the dice changed", in.Aftermath),
		ProseFormatNarration,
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
	return name +
		" may not speak: their words are the player's to write, never yours. " +
		"Never put a line of dialogue in " + name + "'s mouth, and never decide what " +
		name + " does, thinks or feels next."
}

// castRule is silenceRule widened to everyone, and it is what makes the Narrator a Narrator.
//
// The Narrator was told "other people may speak, and should", and it obliged: an ordinary turn
// came back as one narrator-attributed block containing the room, three people's actions and
// two people's dialogue. That is not merely a presentation problem. The "who is told what"
// table denies the Narrator every NPC's card, secrets, voice and memory ON PURPOSE, so every
// line it wrote for a character was written by the one agent in the app that knows nothing
// about them — a well-formed sentence in a voice nobody authored, from someone who could not
// have known what they just said.
//
// So the split is not cosmetic: whoever holds the digest holds the mouth. The Narrator gets
// the world, a named character gets their own turn, and the seam between them is a row in the
// transcript with a face beside it.
//
// State is still allowed, and has to be: a scene in which nobody may be described at all is a
// scene with nobody in it. "The guard is still on the landing, one hand on the rail" is where
// somebody is; "the guard steps down to block the stair" is what somebody DOES, and that is
// theirs to do. The line is drawn at choice, not at mention.
func castRule() string {
	return "The other people here are not yours to play. Never write anyone's dialogue, " +
		"and never decide what a named character does, chooses or feels — they answer for " +
		"themselves, in their own turn, and one of them may be about to. " +
		"You may say where someone is and what state they are already in; you may not move them."
}

// othersMaySpeak is the allowance castRule removes, kept for the scene opening alone.
//
// An opening has no responder behind it: it is one establishing beat with an empty transcript
// under it, raised before any turn loop exists to hand a character their own line. Denying it
// dialogue would buy nothing and cost the one moment where a room full of people is meant to
// sound like one.
const othersMaySpeak = "Other people may speak here, and should."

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

// moveBlock is the one instruction in the prompt about what this beat should DO.
//
// "Two to four sentences" was the whole of the Narrator's pacing guidance, and length is not
// pacing. This says what the world does with the sentences, chosen per turn by the Director
// from a list Go allowed, so the instruction changes as the scene changes rather than being
// the same standing advice every turn.
//
// The closing line is lifted verbatim from the scene opening (openingSystem), where it is the
// one instruction that reliably stops a beat trailing off — an ordinary turn wants it just as
// much, and until now only the opening had it.
func moveBlock(gloss, target, name string) string {
	gloss = strings.TrimSpace(gloss)
	if gloss == "" {
		return ""
	}
	if target = strings.TrimSpace(target); target != "" {
		gloss += " It lands on " + target + "."
	}
	// "End on something they can answer" is a good instruction that pulls the wrong way here:
	// with a person in the room the cheapest thing to end on is that person's line, which is
	// the one thing this agent may not write. Naming what to end on instead costs six words.
	return gloss + "\nMake this move in the prose without naming it. End on something " +
		name + " can answer — a change in the room, never a line of dialogue."
}

// RoundBlock renders what the enemies did, for the Narrator to turn into prose.
//
// Already decided, and the framing says so twice: these are facts to describe, not options to
// weigh. A model handed a list of outcomes will otherwise re-adjudicate them — softening a hit
// into a near miss is the single most common way a narrated fight stops matching its own
// arithmetic, and the player is looking at the board while they read it.
func RoundBlock(lines []string) string {
	kept := make([]string, 0, len(lines)+1)
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			kept = append(kept, "- "+l)
		}
	}
	if len(kept) == 0 {
		return ""
	}
	kept = append(kept,
		"These are the one exception to the rule about other people: they have already happened, "+
			"the dice decided them, and describing them is your job. Describe it as one continuous "+
			"moment — do not list it back, do not change who hit whom, and do not soften or worsen "+
			"any of it. They may still not speak.")
	return strings.Join(kept, "\n")
}

// Consequence is one thing a resolved roll changed, worded for an agent writing prose.
//
// A name and a label, never an id and never a slug: the same split every prose agent gets. The
// polarity travels with it because it decides which way the sentence cuts — the difference
// between somebody who has just been hurt and somebody who has just got their footing — and a
// model reading only "armed" cannot tell whether that is good news.
type Consequence struct {
	// Who it landed on, by name.
	Who string
	// Label is the condition in the campaign's language.
	Label string
	// Gone marks a condition that was LIFTED rather than gained.
	Gone bool
	// Good is the tag's polarity: true for something that helps whoever now has it.
	Good bool
}

// AftermathBlock renders what the dice changed, as facts the beat has to contain.
//
// The framing is lifted from RoundBlock, and for the identical reason: a model handed a
// mechanical result with no instruction re-adjudicates it. There, that showed up as a hit
// softened into a near miss; here it would be a wound written as a scare. Both leave the prose
// disagreeing with state the engine has already committed to the database.
//
// The prohibition on naming conditions is lifted from the scene opening, which has always had
// it — "a bleeding man favours the arm, a tired one is slow to rise". Without it a model reads
// a list of labels and hands them back as a list of labels, and the transcript acquires a line
// of game terms in the middle of the prose.
//
// The closing line is the one that matters. "Describe this" is advice; "this is true by the end
// of the beat, whatever else you write" is a constraint, and the failure being fixed is a beat
// that had room for the wound and simply did not spend it.
func AftermathBlock(cs []Consequence) string {
	lines := make([]string, 0, len(cs)+2)
	for _, c := range cs {
		who, label := strings.TrimSpace(c.Who), strings.TrimSpace(c.Label)
		if who == "" || label == "" {
			continue
		}
		switch {
		case c.Gone && c.Good:
			lines = append(lines, "- "+who+" has lost "+label+".")
		case c.Gone:
			lines = append(lines, "- "+who+" is no longer "+label+".")
		default:
			lines = append(lines, "- "+who+" is now "+label+".")
		}
	}
	if len(lines) == 0 {
		return ""
	}
	lines = append(lines,
		"The dice decided these and they have already been written down. Show each one in the "+
			"prose — in how someone looks, moves, holds themselves or fails to — without naming "+
			"it as a condition and without softening it into a near miss.",
		"Whatever else happens in this beat, all of the above is true by the end of it.")
	return strings.Join(lines, "\n")
}

// Objective is one thing the player is working on, as a prose agent sees it.
//
// No id, no integer and no status field. What a narrating agent needs is what somebody wants
// and how far along it is; a handle is for the agent that MOVES one, and this agent does not.
type Objective struct {
	Title    string
	Progress int
	NextStep string
	Blocked  bool
}

// progressWords is the ladder rendered for a model, and the ladder is coarse on purpose.
//
// Words rather than the integer, for the reason dispositions are words: "nearly there" drives
// prose and "2" does not. A percentage would be worse than either — it invites a model to do
// arithmetic on a story and to report the number back as if it were a fact of the world.
var progressWords = [...]string{"just begun", "underway", "nearly there", "done"}

// ProgressWord renders a 0..3 rung, clamping anything outside it.
func ProgressWord(n int) string {
	if n < 0 {
		n = 0
	}
	if n >= len(progressWords) {
		n = len(progressWords) - 1
	}
	return progressWords[n]
}

// ObjectiveBlock renders what somebody is working on, as wants rather than as instructions.
//
// Phrased that way deliberately, and it is the same finding as the pressure block's. Handed a
// list with no framing a model REPORTS it — "Kess is nearly there with the ledger" is a status
// update, not a scene — so the closing line says what to do with it: put the world in the way,
// which is the only thing a list of wants is good for.
func ObjectiveBlock(name string, objectives []Objective) string {
	if len(objectives) == 0 {
		return ""
	}
	lines := make([]string, 0, len(objectives)+1)
	for _, o := range objectives {
		title := strings.TrimSpace(o.Title)
		if title == "" {
			continue
		}
		line := "- " + title + " — " + ProgressWord(o.Progress)
		if o.Blocked {
			line += ", and stuck"
		}
		if step := strings.TrimSpace(o.NextStep); step != "" {
			line += "; next: " + trimStop(step)
		}
		lines = append(lines, line+".")
	}
	if len(lines) == 0 {
		return ""
	}
	lines = append(lines,
		"Put the world in the way of these, or offer a way through one. Do not list them back, "+
			"and do not decide whether "+name+" makes progress — that is what the dice are for.")
	return strings.Join(lines, "\n")
}

// trimStop drops a trailing full stop so a fragment can be joined into a sentence.
func trimStop(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), ".")
}

// PlaceBlock renders where the scene is, for the two agents that write prose about it.
//
// Name, then description, then the conditions as LABELS in the campaign's language — the same
// split as everywhere else: prose agents get words, the referee gets slugs. Under forty tokens
// for a typical place, which is what lets it sit near the top of the prompt without pushing
// the format and language directives away from the end.
//
// The conditions are stated as facts about the room rather than as instructions to mention
// them. A model told "the cellar is pitch dark" writes in the dark; told "mention that the
// cellar is pitch dark" it writes a sentence about darkness and then forgets.
func PlaceBlock(name, description string, conditions []rules.Tag) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	parts := []string{name}
	if d := strings.TrimSpace(description); d != "" {
		parts[0] = name + " — " + d
	}
	if labels := renderLabels(conditions); labels != "" {
		parts = append(parts, "True of this place right now: "+labels+".")
	}
	return join(parts...)
}

// pressureBlock frames what the people in the scene want as something to SPEND.
//
// The framing is the point. Handed a list of goals with no instruction, the Narrator reports
// them — "Sera still wants the ledger" — which is a status update, not a scene. Handed the
// same list and told to press with it, it has somewhere for the beat to go.
//
// The second sentence used to read "a line of speech is enough — someone else speaks for them
// at length", which was a licence to write one line in a voice this agent has never been shown.
// Now that someone else really does speak, it says where the want goes instead.
//
// The first attempt sent it entirely into the scenery — "a closed road, a summons, a price, a
// noise in the next room" — and measured worse than what it replaced: across five turns with
// two people standing in the scene wanting things, the Narrator mentioned neither, twice out of
// three runs. Every example was a thing rather than a person, and beneath a rule saying the
// cast is not yours to play, that reads as "leave them out". A world of doors and weather is
// not the fix for a world that could only react.
//
// So the examples are people now, and they stay inside castRule's allowance by being about
// STATE rather than choice: where somebody stands, what they are watching, what they have not
// let go of. All of that is visible from outside, none of it decides anything for them, and the
// person who does decide is one turn away with their own name on it.
//
// Measured over the same five turns, three runs each: scenery examples gave 0/5, 0/5, 3/5.
// These give 5/5, 4/5, 5/5, with no dialogue reappearing in any of them.
func pressureBlock(name, pressures string) string {
	if strings.TrimSpace(pressures) == "" {
		return ""
	}
	return "Use these to press " + name + ", not to report them, and not by speaking for anyone. " +
		"Show the people below still wanting what they want — where they are standing, what they " +
		"are watching, what they have not let go of, what the room costs them — and let the world " +
		"close in around it. Do not decide what any of them does or says next.\n" + pressures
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
