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
