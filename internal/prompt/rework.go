package prompt

import (
	"errors"
	"strings"

	"ipg/internal/llm"
)

// Rework rewrites one field of a card by the user's instruction ("more sarcastic", "a darker
// past"), with the rest of the card for context. It serves a card being reviewed before it is
// added and a saved one in the editor alike; nothing is stored by the call.

// Reworkable fields.
const (
	ReworkDescription = "description"
	ReworkPersonality = "personality"
	ReworkCore        = "core"
	ReworkExamples    = "examples"
)

// ReworkFields lists the fields Rework accepts.
var ReworkFields = []string{ReworkDescription, ReworkPersonality, ReworkCore, ReworkExamples}

// ReworkInput is a card and the field to rewrite.
type ReworkInput struct {
	WorldName   string
	Name        string
	Description string
	Personality string
	Core        string
	// Examples is the card's example dialogue block, as stored.
	Examples    string
	Field       string
	Instruction string
}

// ReworkTask opens the system prompt.
const ReworkTask = "You revise one part of a roleplay character card, as the user asks."

// ReworkMaxTokens bounds the answer: one field.
const ReworkMaxTokens = 1500

// Caps on a reworked field, in runes.
var reworkCaps = map[string]int{
	ReworkDescription: 8000,
	ReworkPersonality: 1500,
	ReworkCore:        300,
}

// ErrNoRework means the answer held nothing usable.
var ErrNoRework = errors.New("no usable field in the answer")

const reworkTextGrammar = `root ::= "{" ws "\"text\":" ws str ws "}"
str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""
ws ::= [ \t\n]*`

const reworkListGrammar = `root ::= "{" ws "\"examples\":" ws "[" ws str ("," ws str)* ws "]" ws "}"
str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""
ws ::= [ \t\n]*`

// fieldGuide says what each field is, so a rewrite keeps its shape.
var fieldGuide = map[string]string{
	ReworkDescription: "the description: who they are, in third person, as short labelled paragraphs " +
		"(\"Who:\", \"Look:\", \"Tells:\", \"Wants:\", and \"Intimacy:\" only if the card has it), each on its own line",
	ReworkPersonality: "the personality: how they think, feel and react, in two to five sentences",
	ReworkCore: "the core: one line saying who they are: their role, two or three defining traits and how they talk " +
		"(\"the barkeep of the Gilded Eel; chatty, nosy, pious; talks in gossip and proverbs\")",
	ReworkExamples: "the examples: two or three short moments of them, each showing a different side of them: what they " +
		"say in \"double quotes\", with a brief action in *asterisks* showing how they move or carry themselves. No name in front",
}

// BuildRework assembles the call. An unknown field is the caller's mistake; it gets the
// description's guide.
func BuildRework(in ReworkInput) ([]llm.Message, string) {
	guide, ok := fieldGuide[in.Field]
	if !ok {
		in.Field, guide = ReworkDescription, fieldGuide[ReworkDescription]
	}
	system := ReworkTask + " Rewrite only " + guide + ". Follow the instruction; keep everything the instruction " +
		"does not touch, and keep it consistent with the rest of the card. Write their name rather than {{char}}; keep " +
		"{{user}} as it is."
	grammar := reworkTextGrammar
	if in.Field == ReworkExamples {
		system += ` Answer with JSON only: {"examples": ["...", "..."]}`
		grammar = reworkListGrammar
	} else {
		system += ` Answer with JSON only: {"text": "..."}, with line breaks written as \n.`
	}
	var u strings.Builder
	if w := strings.TrimSpace(in.WorldName); w != "" {
		u.WriteString("World: " + w + "\n\n")
	}
	u.WriteString("Name: " + strings.TrimSpace(in.Name) + "\n")
	for _, f := range []struct{ label, text string }{
		{"Core", in.Core}, {"Description", in.Description}, {"Personality", in.Personality}, {"Example dialogue", in.Examples},
	} {
		if t := strings.TrimSpace(f.text); t != "" {
			u.WriteString("\n" + f.label + ":\n" + t + "\n")
		}
	}
	u.WriteString("\nRewrite the " + in.Field + ". Instruction: " + strings.TrimSpace(in.Instruction) + "\n")
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: u.String()},
	}, grammar
}

// ParseRework reads the answer as untrusted text: the field's new text, cleaned and capped,
// or for examples the stored example block. Reasoning is dropped first.
func ParseRework(answer string, in ReworkInput) (string, error) {
	_, answer = SplitThink(answer)
	if in.Field == ReworkExamples {
		var v struct {
			Examples []string `json:"examples"`
		}
		decodeObject(answer, &v)
		lines := tidyList(v.Examples, maxTidyExamples, 600, "")
		if len(lines) == 0 {
			return "", ErrNoRework
		}
		return ExampleBlock(lines), nil
	}
	var v struct {
		Text string `json:"text"`
	}
	text := ""
	if decodeObject(answer, &v) {
		text = v.Text
	} else if !strings.Contains(answer, "{") {
		// No JSON at all: a server that dropped the grammar may answer with the text alone.
		text = answer
	}
	switch in.Field {
	case ReworkCore:
		text = strings.Join(strings.Fields(text), " ")
	case ReworkPersonality:
		text = strings.TrimSpace(text)
	default:
		text = tidyParagraphs(text)
	}
	text = strings.Trim(text, "\"")
	if n := reworkCaps[in.Field]; n > 0 {
		text = clipRunes(text, n)
	}
	if strings.TrimSpace(text) == "" {
		return "", ErrNoRework
	}
	return text, nil
}

// clipRunes cuts s to at most n runes.
func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
