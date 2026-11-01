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
	// Register is the campaign's; empty means standard, which renders nothing. See registerDirective.
	Register string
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
	// Gear is what the player has on them, already rendered by GearBlock.
	//
	// The NAMES are the small half of this and the STATES are the reason it exists. Tags
	// already reach this prompt and a grant is one of them, so the Narrator has always known
	// the player was `armed` — but the moment a suppressing state lands, that tag simply
	// disappears from the list, and a beat that is never told why writes the sword working.
	// The engine is right the whole way down and the sentence has no idea, which is the same
	// defect turns.effects exists to fix; the aftermath covers the beat a thing broke IN, and
	// this covers every beat after it.
	Gear string
	// PlayerInput is what the player just typed.
	PlayerInput string
	// Outcome, when non-empty, is the already-resolved roll the Narrator must describe.
	// Empty during M4, where the Narrator simply responds to input.
	Outcome string
	// Band is that roll's tier as its NAME — MISS, PARTIAL or FULL — carried separately
	// because the readout is arithmetic and this is the only part of it that decides what
	// happens in the sentence.
	//
	// It was inside Outcome all along, as one token at the end of `2d6=7  -disposition  = 6
	// -> MISS`, and measurably nothing read it: over five runs each, a MISS was narrated as a
	// solid landed hit four times and a PARTIAL as a clean uncosted success four times, while
	// FULL scored five out of five because success is what the Narrator writes regardless.
	// The band was not being weighed and lost; it was not being read. This is the same defect
	// this codebase has already fixed three times over — dispositions are words because "-2"
	// does not drive behaviour, faction standing is words, objective progress is words — and
	// the roll was the last place still handing a prose agent a bare mechanical token.
	// OutcomeBlock turns it into a sentence about what happened.
	Band string
	// Actor is the name of whoever ATTEMPTED the roll, empty when that was the player.
	//
	// The verdict sentence names them, and naming the wrong one is worse than naming nobody:
	// when a healer rolls to close the player's wound and misses, "Trancos does not get what
	// Trancos was going for" describes the wrong person failing at the wrong thing.
	Actor string
	// Target is the name of whoever the roll was aimed at, empty for an action on nobody in
	// particular. It exists so a miss can say who did NOT take anything: at 12 runs a MISS
	// still wounded the target in 3 of them with the verdict stated abstractly, and every one
	// of those failures was a sentence where blood appeared and the paragraph never settled
	// whose it was. A name closes that.
	Target string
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
	Role string // "player", "narrator", "npc" or "system"
	// Speaker is the character's name on an npc turn, empty otherwise.
	//
	// store.Turn has carried this since the first milestone and it stopped at the edge of
	// the prompt: buildInput copied the role and the text and left the name behind, so
	// every agent read a scene in which nobody was anybody. See transcriptMessages.
	Speaker string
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

// systemPrompt builds the Narrator's STANDING instructions.
//
// The order is deliberate: role, then canon, then the situation, then the format and language
// directives last. Canon leads because it is the part that must never be contradicted, and the
// directives trail because a small model weights the end of a system prompt most.
//
// Everything here holds still from one turn to the next. What changes every beat — the move,
// the verdict, the aftermath — is NOT here; it travels in beatTrailer, on the far side of the
// transcript, and that comment is where the reasoning lives.
func (n *Narrator) systemPrompt(in NarratorInput) string {
	role := strings.Join([]string{
		"You are the Narrator of a tabletop roleplaying game.",
		"You describe the WORLD as it answers " + in.CharacterName + "'s action: the place, the light, " +
			"the weather, objects, sounds, distance, and what the action changed. Concrete, sensory, present tense.",
		"Two to four sentences.",
		castRule(),
		silenceRule(in.CharacterName),
		// "Never invent dice results" on its own was too abstract to bind: a model that has
		// not registered the band is not aware it is inventing anything. Naming the job —
		// show the verdict, do not choose it — is the version that has something to check
		// itself against.
		"Whether the attempt worked has already been decided for you. Show what was decided; " +
			"never decide it, and never contradict the world rules below.",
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
		// Beside the tags rather than at the end, because it is situation and not instruction:
		// what is to hand, like where they are and what is true of them.
		section("What "+in.CharacterName+" has to hand", in.Gear),
		section("What the people here want", pressureBlock(in.CharacterName, in.Pressures)),
		transcriptRule("your own narration", false),
		ProseFormatNarration,
		registerDirective(in.Register),
		languageDirective(in.NarrativeLang),
	)
}

// beatTrailer carries the three blocks that change every beat, and it rides on the player's
// line instead of on the system prompt.
//
// These three sat at the bottom of systemPrompt for two milestones, under comments saying three
// times over that the end of the prompt is where a small model weights hardest. They were at the
// end of the SYSTEM PROMPT. They were never at the end of the prompt: messages() appends the
// whole scene transcript after it and then the player's line, so the block carrying the one fact
// that decides what happens in the beat sat some two to four THOUSAND tokens from the point of
// generation, behind every word of the scene.
//
// personReminder measured exactly this, one agent over, and wrote it down: a rule that holds
// 10/10 in front of a clean transcript holds 0/10 in front of one arguing the other way, and
// adding a clause telling the model to ignore the transcript changed nothing at all. What fixed
// it was speaking last. This is that finding applied to the block it was never applied to, and
// the residual defect it is aimed at is the first entry under Known and unfixed — a miss read as
// a hit about one beat in seven, which CLAUDE.md concluded would need a second generation to fix.
// It needs a different position instead.
//
// Only the per-BEAT blocks move. The standing situation — canon, place, card, objectives, tags,
// gear, pressures — stays in the system prompt, and so do the three static directives:
// transcriptRule opens with "In what follows" and has to precede the thing it describes. That
// split has a second effect worth having. What is left in front of the transcript is stable from
// turn to turn, and the transcript itself only ever grows, so everything up to the player's line
// is an append-only prefix that KoboldCpp can fast-forward rather than reprocess cold.
//
// MEASURED, 26B Q4, and it needed a fixture built for the question. Against a 24-row transcript
// whose every line argues the blow lands -- the guard slipped, his shield is gone into the yard,
// he is on one knee and the player is above him -- with the dice saying MISS, the frozen
// system-prompt arrangement narrated the target wounded in 4 of 12 and 3 of 12 on two
// independent passes, and this one in 0 of 12 and 0 of 12. Seven of 24 against nothing of 24.
// See TestLiveBlockPosition, which freezes the old arrangement beside this one and runs both.
//
// The FIRST fixture measured 0/12 against 0/12 and proved nothing, which is recorded on
// deepSceneInput because it is the more useful half: its transcript had the guard setting a
// shield on a narrow stair, so the scene already said the blow would be stopped and neither arm
// ever had to read the verdict. A fixture that cannot fail proves nothing about the arm it
// passes.
//
// WHAT IT COSTS, measured on the same instrument over two further passes of 8: per-beat time is
// a wash (7.97s before, 7.67s after) while the beat itself is about 8% LONGER (316 chars before,
// 342 after) — the paragraph now says what the dice did, which is the thing it was not saying.
// Across every pass, fidelity is 13 wrong of 40 before and 0 of 40 after.
//
// That extra length compounds end to end, and TestLiveNarratedTurnCost sees it: a six-turn scene
// measured 10.6s a narrated turn before and 12.0s after, three runs each, because longer beats
// make a longer transcript and the next turn carries it. So this is not free — it is one beat's
// worth of extra prose per turn, bought with the defect that made the prose disagree with the
// engine. Anything that wants the time back should shorten what the beat is asked for, not move
// these blocks again.
//
// TestLiveBandFidelity is UNCHANGED at 2/10, and that is the prediction rather than a
// disappointment: its fixture carries a one-line transcript, so there is no distance between the
// verdict and the generation for a move to close. The defect was never in the words; it was in
// how far away they were, which is why nothing about the wording moved.
//
// Ordered as they were: what you are doing, what the dice decided, what it changed.
func beatTrailer(in NarratorInput) string {
	return join(
		section("Your move this beat", moveBlock(in.Move, in.MoveTarget, in.CharacterName)),
		// The verdict and the consequences sit together, in that order, because the order is
		// the sentence: what the dice decided, then what it changed.
		section("What the dice already decided",
			OutcomeBlock(in.Band, in.Outcome, outcomeActor(in), in.Target)),
		// Measured beside the readout, one consequence of two was reliably shown and the other
		// dropped — a beat has a move and a roll competing for two to four sentences, and this
		// is the one describing something already written to the database.
		section("What the dice changed", in.Aftermath),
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
// somebody is, and that has always been permitted.
//
// REACTION is allowed too, and that is newer. The rule used to forbid deciding what a named
// character does at all, full stop, and it could afford to: a fight was a board the engine
// resolved, every enemy action came out of rules.Resolve, and the round block handed the
// Narrator the results with a stated exemption from this very rule. With the board gone,
// violence is prose and a skill check again — and under the old wording nobody could make an
// enemy swing back. The Narrator was forbidden, and the character's own turn is dialogue,
// which their prompt keeps them to. A guard could be attacked and had no way to answer.
//
// So the line moved from "what somebody DOES" to what somebody CHOOSES. Answering the player
// in the same moment, in deeds, is the world responding and belongs to the Narrator: struck,
// somebody strikes back, gives ground, or goes down. Wanting something, changing their mind,
// picking a side, starting a subject — those are still theirs, still made out of a card and a
// digest the Narrator has never seen, and still forbidden. Dialogue is forbidden outright and
// unconditionally, exactly as before: it was two people's invented dialogue in one narrated
// block that produced this rule, and nothing here softens that half.
func castRule() string {
	return "The other people here are not yours to play. Never write anyone's dialogue, " +
		"and never decide what a named character wants, feels, or sets out to do — they " +
		"answer for themselves, in their own turn, and one of them may be about to. " +
		"What you may write is how they ANSWER what just happened, in the same moment and " +
		"in deeds only: someone who has been struck strikes back, gives ground or goes down, " +
		"and someone whose bluff was called acts on it. You may say where somebody is and " +
		"what state they are already in. You may not give them a plan, a change of heart, " +
		"or a line."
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

// outcomeActor is whose attempt the verdict is about: the player unless somebody else rolled.
func outcomeActor(in NarratorInput) string {
	if actor := strings.TrimSpace(in.Actor); actor != "" {
		return actor
	}
	return in.CharacterName
}

// OutcomeBlock says in words what the dice decided, with the arithmetic underneath it.
//
// The arithmetic used to be the whole block. `2d6=7  -disposition  = 6 -> MISS` went under the
// header "Resolved outcome to describe", and the band was one token at the end of a sum — the
// only part that decides what happens in the sentence, in the position a model skims. Measured
// over five runs a band, with an attack as the input: MISS narrated as a solid landed hit 4/5,
// PARTIAL as a clean uncosted success 4/5, FULL correct 5/5 because a landed hit is what this
// agent writes either way. The band was not being weighed against the fiction and losing. It
// was not being read at all.
//
// So it is rendered the way every other mechanical value that has to drive prose in this app is
// rendered: as a sentence. Dispositions became words because "-2" does not change behaviour and
// "you distrust them" does; faction standing followed; objective progress is "nearly there"
// rather than 2, and the note beside it says a percentage invites arithmetic on a story. The
// roll was the last thing still crossing as a token.
//
// Three things the wording is doing deliberately:
//
// It leads with the VERDICT and keeps the sum beneath it, because the sum is context for the
// modifiers and nothing more. It NAMES the player twice rather than saying "they" — the same
// rule as everywhere else in this package, and doubly so here, where a "you" would collide with
// the "you" addressing the Narrator. And on a miss it closes the door on a partial: a model told
// only that something failed will write a blow that nearly landed, which reads as a graze to
// everyone including the player looking at an unmarked enemy.
//
// A band this does not recognise renders as the readout alone, which is exactly what every turn
// recorded before this existed already looks like.
func OutcomeBlock(band, readout, name, target string) string {
	readout = strings.TrimSpace(readout)
	target = strings.TrimSpace(target)
	if name == "" {
		name = "the player character"
	}

	// Named if there is one. "It does not land" leaves who is unhurt to inference, and a
	// paragraph about two people swinging swords at each other is exactly where inference
	// goes wrong: blood is described, and nothing in the sentence says whose it is.
	spared := ""
	if target != "" {
		spared = " " + target + " is not hurt, moved or swayed by it."
	}

	var verdict string
	switch strings.ToUpper(strings.TrimSpace(band)) {
	case "MISS":
		verdict = "The dice say this did NOT work. " + name + " does not get what " + name +
			" was going for: the attempt fails outright, or is stopped, or goes wrong. " +
			"It does not land, and it does not nearly land." + spared +
			" What happens instead is the cost written below."
	case "PARTIAL":
		verdict = "The dice say this HALF worked. " + name + " gets some of what " + name +
			" was going for and pays for the rest — it falls short, or costs something, or " +
			"opens up a new problem. Both halves have to be in the beat: a clean success is " +
			"the wrong beat, and so is a flat failure."
	case "FULL":
		verdict = "The dice say this WORKED. " + name + " gets what " + name + " was going for."
	}

	switch {
	case verdict == "":
		return readout
	case readout == "":
		return verdict
	}
	return verdict + "\n" + readout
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
// The framing says twice that this has already happened, because a model handed a mechanical
// result with no instruction re-adjudicates it: a wound gets written as a scare, and the prose
// then disagrees with state the engine has already committed to the database. The same framing
// used to appear on the enemies' round block, for the identical reason, and that block went out
// with the fight the engine used to resolve a round of.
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
		// "without softening it into a near miss" until the band was measured. The phrase was
		// aimed at the consequence and read as a note about the ATTEMPT: on a miss, where the
		// consequence is usually a cost the actor just paid, "not a near miss" sitting under a
		// swing of a sword argues for a blow that landed hard. It is the attempt's own verdict
		// that settles that now, in OutcomeBlock, and this line is back to being about the
		// consequence alone.
		"The dice decided these and they have already been written down. Show each one in the "+
			"prose — in how someone looks, moves, holds themselves or fails to — without naming "+
			"it as a condition and without softening it.",
		"Whatever else happens in this beat, all of the above is true by the end of it.")
	return strings.Join(lines, "\n")
}

// MaxGearShown caps how many things reach a prose agent at once.
//
// Six against the referee's four, because this prompt is the long one and has room — but
// bounded all the same: a beat is two to four sentences with a move and a roll already
// competing for them, and a fifteen-line inventory is a paragraph of things nobody asked about.
const MaxGearShown = 6

// CarriedItem is one thing the player has, as a prose agent sees it.
//
// No id, no grant and no quantity. What a narrating agent needs is what somebody is carrying
// and whether it still works; the grant is already in this prompt as a tag, and a handle is for
// the agent that may RUIN one, which this agent may not.
type CarriedItem struct {
	Name   string
	States []rules.Tag
}

// GearBlock says what is to hand and what is wrong with it.
//
// The framing is the load-bearing part, and it is the pressure block's finding again: handed a
// bare list, a model REPORTS it. Pressures rendered without an instruction produced status
// updates — "Sera still wants the ledger" — and an inventory rendered without one produces a
// character patting their pockets. So the closing line says to reach for these, not to take
// stock of them.
//
// The state line is separate and blunt on purpose. A model reading "a set of thin lockpicks —
// broken" beside a request to use what is to hand will use the lockpicks, because using things
// is what the list is for; it has to be told that a marked thing is one that fails.
//
// MEASURED, on a 26B Q4, ten runs per arm against the same fixture (gear_live_test.go). With a
// break that has scrolled OUT of the verbatim window, the beat narrated the broken picks
// working **7 times out of 10** without this block and **0 out of 10** with it. The control —
// a conversation, with the same broken picks in the block — took stock of the character's
// possessions 0 out of 10 in both arms, which is the number that decides whether the framing
// is safe: this is the pressure block's failure mode, where a bare list gets reported back.
//
// The first fixture measured 1/5 against 1/5 and proved nothing, because its history contained
// the pick shearing off — so the bare arm read the break out of the transcript and the block
// had nothing left to add. WHILE THE BREAK IS STILL IN THE WINDOW THIS BLOCK IS REDUNDANT. It
// earns itself afterwards, and a state is campaign-scoped precisely so it outlives the window.
func GearBlock(name string, items []CarriedItem) string {
	lines := make([]string, 0, len(items)+2)
	broken := false
	for _, it := range items {
		if strings.TrimSpace(it.Name) == "" {
			continue
		}
		line := "- " + it.Name
		if labels := renderLabels(it.States); labels != "" {
			line += " — " + labels
			broken = true
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	lines = append(lines, "These are what "+name+" has on them. Reach for one when the beat "+
		"calls for it; do not take stock of them.")
	if broken {
		lines = append(lines, "Anything marked above is in that state now and stays that way "+
			"until somebody repairs it. It does not work as it should, and "+name+" knows it.")
	}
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
// PromptMessages renders exactly what Narrate would send, without sending it.
//
// Exported for measurement: nothing in this app has ever checked an assembled prompt against
// the context window the server actually reports, and a budget nobody can measure is a guess
// with a constant's name on it. Safe to export — Wails binds exported methods on registered
// SERVICES, and this is an agent.
func (n *Narrator) PromptMessages(in NarratorInput) []kobold.Message {
	return n.messages(in)
}

func (n *Narrator) messages(in NarratorInput) []kobold.Message {
	msgs := make([]kobold.Message, 0, len(in.History)+2)
	msgs = append(msgs, kobold.Message{Role: kobold.RoleSystem, Content: n.systemPrompt(in)})

	// Named, except the Narrator's own beats. Everything in this scene that somebody else
	// said or did now arrives with their name on it, which is the difference between a
	// transcript and a wall of assistant messages.
	msgs = append(msgs, transcriptMessages(in.History, "narrator", "")...)

	// The beat's own blocks ride here, after the transcript, for beatTrailer's reason. They
	// follow the player's line rather than preceding it so the line stays the thing being
	// answered, which is the shape personReminder already established.
	msgs = append(msgs, kobold.Message{
		Role: kobold.RoleUser, Content: join(in.PlayerInput, beatTrailer(in)),
	})
	return msgs
}

// Narrate streams the Narrator's reply, calling onChunk for each fragment.
func (n *Narrator) Narrate(ctx context.Context, in NarratorInput, onChunk func(string) error) error {
	// Everyone else's lines now carry a name, so the shape "Sera: ..." is in front of the
	// model as it writes. Its own beats are bare, which is most of the defence; this is the
	// rest of it. Never a stop sequence: the cue arrives first and would truncate the beat
	// to the empty string.
	strip := newCueStripper(onChunk, NarrationCue)
	err := n.client.ChatStream(ctx, kobold.ChatRequest{
		Messages:    n.messages(in),
		MaxTokens:   n.MaxTokens,
		Temperature: n.Temperature,
		// The model sometimes starts speaking as the player. Cutting at these markers is
		// cheaper and more reliable than asking it not to.
		Stop: []string{"\nPlayer:", "\nYou say:", "\n> "},
	}, strip.write)
	if ferr := strip.flush(); err == nil {
		err = ferr
	}
	return err
}
