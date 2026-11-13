package prompt

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"ipg/internal/llm"
)

// Reading what a character wears from their portrait, for a vision model only: a short phrase
// for the tracker (only used when nothing tracks their outfit yet) and detailed tags for image
// prompts. The portrait look (BuildPortraitLook) leaves clothing out on purpose; this is its
// other half.

// PortraitOutfitInput is the character. The picture goes as an image part and is kept out of
// captures.
type PortraitOutfitInput struct {
	Name string `json:"name"`
}

// PortraitOutfit is what a portrait shows them wearing. Either part may be empty, not both.
type PortraitOutfit struct {
	Outfit string `json:"outfit"`
	Tags   string `json:"tags"`
}

// Caps on a portrait outfit.
const (
	PortraitOutfitMaxTokens = 400
	maxOutfitPhraseWords    = 14
)

// ErrNoPortraitOutfit is an answer with neither a phrase nor tags.
var ErrNoPortraitOutfit = errors.New("no outfit in the answer")

// PortraitOutfitTask opens the call's instructions.
const PortraitOutfitTask = "You look at the portrait of a roleplay character and say what they are wearing"

const portraitOutfitGrammar = `root ::= "{" ws "\"outfit\":" ws str "," ws "\"tags\":" ws "[" ws (str ("," ws str)*)? ws "]" ws "}"
str ::= "\"" ( [^"\\n] | "\\" ["\/bfnrt] )* "\""
ws ::= [ \t\n]*`

// BuildPortraitOutfit asks for the clothes in the picture. An empty image builds the same
// text, for replays.
func BuildPortraitOutfit(in PortraitOutfitInput, image string) ([]llm.Message, string) {
	system := PortraitOutfitTask + ". Answer JSON: {\"outfit\": \"...\", \"tags\": [\"...\"]}.\n" +
		"- outfit: what they wear as a short phrase for a story, at most twelve words, no verb (\"a dark leather " +
		"harness over sheer silk, a short teal skirt, silver armbands\").\n" +
		"- tags: the same clothes in detail as tags for an anime image model (Danbooru style): garments, colours, " +
		"materials, jewellery, at most 16 short lowercase tags. Only clothes and what they wear or carry: never the " +
		"body, hair, face, expression, pose, background or their name."
	user := "What is " + strings.TrimSpace(in.Name) + " wearing?"
	m := llm.Message{Role: llm.RoleUser, Content: user}
	if image != "" {
		m.Images = []string{image}
	}
	return []llm.Message{{Role: llm.RoleSystem, Content: system}, m}, portraitOutfitGrammar
}

// wearingVerb is a verb a phrase starts with anyway ("She wears…").
var wearingVerb = regexp.MustCompile(`(?i)^(she|he|they|it)?\s*(is\s+)?(wears|wearing|dressed in|clad in)\s+`)

// ParsePortraitOutfit reads the phrase (no leading verb, one line, at most
// maxOutfitPhraseWords words) and the tags as a detailed outfit keeps them.
func ParsePortraitOutfit(answer string, in PortraitOutfitInput) (PortraitOutfit, error) {
	s := strings.TrimSpace(answer)
	i := strings.Index(s, "{")
	if i < 0 {
		return PortraitOutfit{}, ErrNoPortraitOutfit
	}
	body := s[i:]
	whole := body
	if j := strings.LastIndex(body, "}"); j >= 0 {
		whole = body[:j+1]
	}
	var raw struct {
		Outfit string   `json:"outfit"`
		Tags   []string `json:"tags"`
	}
	if json.Unmarshal([]byte(whole), &raw) != nil && json.Unmarshal([]byte(llm.CloseJSON(body)), &raw) != nil {
		return PortraitOutfit{}, ErrNoPortraitOutfit
	}
	phrase := wearingVerb.ReplaceAllString(strings.Join(strings.Fields(raw.Outfit), " "), "")
	if w := strings.Fields(phrase); len(w) > maxOutfitPhraseWords {
		phrase = strings.Join(w[:maxOutfitPhraseWords], " ")
	}
	phrase = strings.TrimRight(phrase, " .,;")
	tags, _ := outfitTags(raw.Tags, in.Name)
	if phrase == "" && tags == "" {
		return PortraitOutfit{}, ErrNoPortraitOutfit
	}
	return PortraitOutfit{Outfit: phrase, Tags: tags}, nil
}
