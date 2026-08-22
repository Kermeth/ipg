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
