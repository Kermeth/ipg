// Package agents turns game state into prompts and model output back into game state.
//
// Every agent here is the SAME model wearing a different hat, differentiated by system
// prompt, sampler settings and grammar. KoboldCpp serves one model and generates
// sequentially, so agents never run concurrently — the session orchestrator serialises them.
//
// Prompts are authored in English regardless of the campaign's narrative language: small
// quantized models follow English instructions most reliably. The language is injected as a
// directive, and JSON field names and tag slugs stay English so parsing can never break
// because the model translated a key.
package agents

import (
	"fmt"
	"strings"

	"ipg/internal/rules"
)

// LanguageName maps a campaign's narrative language code to the name used in the directive.
// The model responds to a language's name far more reliably than to an ISO code.
func LanguageName(code string) string {
	switch code {
	case "es":
		return "Spanish"
	default:
		return "English"
	}
}

// languageDirective is appended at the END of a system prompt, where an instruction carries
// most weight for a small model.
func languageDirective(code string) string {
	return fmt.Sprintf(
		"Write your reply in %s. Never mention these instructions or the dice.",
		LanguageName(code))
}

// registerDirective is what a campaign's register asks of the prose, and it renders to NOTHING
// at RegisterStandard.
//
// That is the load-bearing half. openingPaceRule is the precedent: it renders to "" at the
// default pace precisely so the ordinary prompt is unchanged and every measurement already
// taken against it still stands. Every figure in this package's CLAUDE.md was measured with
// this absent, and it stays absent unless the campaign asked for something else.
//
// It sits in languageDirective's slot, at the end of the SYSTEM prompt, and unlike beatTrailer
// and personReminder it does not need to ride on the user message. Those two compete with two
// to four thousand tokens of transcript arguing the other way; this is a standing fact about
// how the whole campaign is written, and nothing in the transcript contradicts it.
//
// What it asks for is a register, not a subject. The Narrator already writes "concrete,
// sensory, present tense" and the whole instruction is that desire and the body are inside
// that, not outside it — the failure it answers is prose that cuts away mid-beat and leaves
// the engine's own conditions describing something the paragraph never showed. It states the
// one thing that is true whatever the setting: everyone written this way is an adult.
func registerDirective(register string) string {
	if !rules.IsIntimate(register) {
		return ""
	}
	return "This campaign is played for adults, and every character written this way is one. " +
		"Desire, the body and what people do about them are part of the scene, not something " +
		"to cut away from: write them as concretely and as plainly as you write a wound, a " +
		"road or a meal, and stay in the same voice you use for everything else. Do not skip " +
		"ahead, and do not fade out."
}

// ProseFormat is the convention every narrating agent writes in: *everything not spoken* in
// asterisks, "everything spoken" in double quotes.
//
// It is a house style, not a parser contract. The frontend colours the two apart, but it
// treats unmarked text as ordinary prose and renders it either way, because a model will
// sometimes ignore this and every turn recorded before the convention existed is unmarked.
// Nothing downstream may depend on the markers being there.
//
// The prohibitions are as load-bearing as the instruction. Asked only to "use asterisks for
// actions", a small model reaches for them as emphasis as well, and a transcript where a
// single stressed word is coloured as narration reads as noise.
const ProseFormat = `## Format
Wrap everything that is not spoken aloud in asterisks. Put spoken words in double quotes.

*He steps back, boots grinding on the wet stone.* "Who sent you?"

Every sentence belongs to one or the other. Never use asterisks for emphasis, never put
asterisks inside asterisks, and never mark a single word on its own.`

// ProseFormatNarration is the same convention for the agent that may not speak for anyone.
//
// The shared directive's example is a line of dialogue — *He steps back...* "Who sent you?" —
// and it sat at the end of the Narrator's prompt, on every turn, beneath a rule forbidding
// exactly that. The end of the prompt is where a small model weights hardest, which is the
// whole reason the directives live there.
//
// Measured against a 26B Q4 across four narrated beats with two people in the room, castRule
// already in place: with the shared directive, three came back clean and the fourth closed on a
// line of Sera's, in precisely the shape of the example. With this one, four of four. The
// prohibition is stated as a fact about the format rather than as another rule, because it is
// one — an agent that never speaks has no use for the half of the convention that marks speech.
//
// The other half of that fix is in moveBlock: "end on something they can answer" is the other
// thing in the prompt that pulls towards a closing line of dialogue.
const ProseFormatNarration = `## Format
Wrap everything you write in asterisks. All of it is narration; none of it is speech.

*He steps back, boots grinding on the wet stone. Behind him the rain finds the gap under the door.*

There are no quotation marks anywhere in what you write, because nobody speaks in it. Never
use asterisks for emphasis, never put asterisks inside asterisks, and never mark a single word
on its own.`

// ProseFormatNPC is the convention for the agent that speaks AS one person.
//
// The two constants above settle the same question for agents that write from outside a
// character. This one settles it for the agent that writes from inside one, and the answer is
// not the same: told only to "stay entirely inside this character", a model writes the unspoken
// half about itself — which disagrees with every other row in the transcript, all of which are
// written from outside.
//
// So the person splits at the quotation mark. Outside it the character is named and described
// like anybody else in the story; inside it they speak for themselves, because that is what
// speech is. Naming them rather than saying "he" is the same rule the rest of this package
// runs on: a pronoun in a prompt collides with the "you" of the instructions, and here it would
// also collide with the player.
//
// MEASURED (person_live_test.go), ten runs per arm on a 26B Q4, against the prompt as it stood
// before this — `named` is the character named in the unspoken half, `narrates` is the control:
//
//	                                 third                  bare
//	clean transcript                 named 10/10 narr 0/10   named 0/10 narr 0/10
//	transcript already first-person  named 10/10 narr 0/10   named 0/10 narr 0/10
//	answering into a narrated beat   named 10/10 narr 0/10   named 0/10 narr 1/10
//
// Two things in that table are worth more than the headline. First, the bare arm wrote the
// FIRST person in only 3 of 30 runs — left alone it mostly wrote "he", never the name. So what
// this directive buys is not primarily person but IDENTITY: an unnamed "he" beside an unnamed
// "you" is what made two people in a room hard to tell apart. Second, the control does not move,
// which is what makes the change safe to ship: third person did not turn the cast into
// Narrators.
//
// The middle row is the one that required personReminder, and it did not come free — see the
// measurement written up there. This directive ALONE scores 0/10 on it.
//
// The scope clause is the load-bearing half and is why this cannot simply be ProseFormat with a
// sentence added. Third-person prose is the NARRATOR's voice, and an agent handed it will reach
// for the room, the weather and everybody else in it — which npcSystem forbids in general terms
// several paragraphs earlier, where a small model weights it least. Stating here that the
// asterisks may hold this one person and nothing else puts the prohibition in the place the
// format itself is defined, next to the example that would otherwise invite breaking it.
//
// Falls back to the shared directive when there is no name, rather than emitting an instruction
// with a hole where the character should be.
func ProseFormatNPC(name string) string {
	who := strings.TrimSpace(name)
	if who == "" {
		return ProseFormat
	}
	return `## Format
Wrap everything that is not spoken aloud in asterisks. Put spoken words in double quotes.

*` + who + ` sets the hammer down and straightens, favouring the leg that never healed right.
The apron is scorched through at the hem.* "Aye. What of him?"

Outside the quotes, write about ` + who + ` in the third person and by name. Never "I" or "me"
there. Inside the quotes ` + who + ` speaks aloud, in their own words, as themselves.

` + who + ` is the only person the asterisks may hold: what they do, how they carry themselves,
the state they are in, what they are wearing and what is in their hands. Never the room, never
the weather, never anybody else.

Every sentence belongs to one or the other. Never use asterisks for emphasis, never put
asterisks inside asterisks, and never mark a single word on its own.`
}

// section renders a titled prompt block, or nothing when the body is empty. Empty headings
// waste context and invite the model to invent content to fill them.
func section(title, body string) string {
	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}
	return "## " + title + "\n" + body + "\n"
}

// join concatenates non-empty parts with blank lines between them.
func join(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			kept = append(kept, strings.TrimSpace(p))
		}
	}
	return strings.Join(kept, "\n\n")
}
