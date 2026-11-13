package prompt

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"ipg/internal/imgprompt"
	"ipg/internal/llm"
)

// OutfitInput is what a character wears now (the tracker's short phrase) and their card, read
// for the outfit in detail as image-model tags. Only image prompts read the answer.
type OutfitInput struct {
	Name        string
	Outfit      string
	Description string
}

// Caps on a detailed outfit.
const (
	OutfitMaxTokens = 300
	// MaxOutfitTags is how many tags a detailed outfit keeps.
	MaxOutfitTags  = 16
	maxOutfitWords = 6
)

// ErrNoOutfit is an answer with nothing usable in it.
var ErrNoOutfit = errors.New("no outfit in the answer")

const outfitGrammar = `root ::= "{" ws "\"tags\":" ws "[" ws (str ("," ws str)*)? ws "]" ws "}"
str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""
ws ::= [ \t\n]*`

// OutfitTask opens the outfit call's instructions.
const OutfitTask = "You describe what a roleplay character is wearing as tags for an anime image model"

// BuildOutfit asks for the outfit worn now, in detail, as Danbooru-style tags.
func BuildOutfit(in OutfitInput) ([]llm.Message, string) {
	system := OutfitTask + " " +
		"(Danbooru style). Answer JSON: {\"tags\": [\"...\", ...]}.\n" +
		"- Describe the outfit under \"Wearing now\". Each garment with its colour and, where known, " +
		"material, cut or pattern (\"black leather corset\", \"white puffy sleeves\", \"long red skirt\"); " +
		"then footwear, legwear, gloves, jewellery, hair ornaments, and anything worn or carried on the body (a sword at the hip).\n" +
		"- Take colours and details from the description only where they fit this outfit. " +
		"Never add a garment that is not part of it.\n" +
		"- If \"Wearing now\" is empty, describe the clothes the description gives them.\n" +
		"- Never the body, hair, eyes, expressions, poses, the background, quality tags or their name.\n" +
		"- Short lowercase tags, one to five words each, the main garments first; at most 16."
	d := strings.TrimSpace(in.Description)
	if r := []rune(d); len(r) > appearanceDescription {
		d = string(r[:appearanceDescription]) + "…"
	}
	user := "Name: " + strings.TrimSpace(in.Name) +
		"\n\nWearing now: " + strings.TrimSpace(in.Outfit) +
		"\n\nDescription:\n" + d
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: user},
	}, outfitGrammar
}

// Words that mark a tag a detailed outfit must not keep: expressions and framing (each
// prompt adds its own), quality tags, and the count tag.
var notOutfit = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`smile smiling frown frowning blush blushing crying tears angry happy sad
		expression looking viewer upper body full portrait background simple standing sitting pose
		masterpiece quality best score solo naked nude`) {
		notOutfit[w] = true
	}
}

// ParseOutfit reads the tags an answer gives. It drops expressions, framing and quality
// tags, the count tag, the character's name, anything longer than a short tag, and repeats,
// and keeps at most MaxOutfitTags.
func ParseOutfit(answer string, in OutfitInput) (string, error) {
	s := strings.TrimSpace(answer)
	i := strings.Index(s, "{")
	if i < 0 {
		return "", ErrNoOutfit
	}
	var raw struct {
		Tags []string `json:"tags"`
	}
	if json.Unmarshal([]byte(s[i:]), &raw) != nil && json.Unmarshal([]byte(llm.CloseJSON(s[i:])), &raw) != nil {
		return "", ErrNoOutfit
	}
	return outfitTags(raw.Tags, in.Name)
}

// outfitTags keeps the tags a detailed outfit may hold (see ParseOutfit) and fails with none.
func outfitTags(tags []string, cardName string) (string, error) {
	name := map[string]bool{}
	for _, w := range strings.Fields(strings.ToLower(CardName(cardName))) {
		name[w] = true
	}
	var out []string
	for _, t := range tags {
		t = strings.Trim(imgprompt.Tag(t), `."'`)
		words := strings.Fields(t)
		if t == "" || len(words) > maxOutfitWords || slices.Contains(out, t) || strings.ContainsAny(t, "{}|()") {
			continue
		}
		bad := false
		for _, w := range words {
			bad = bad || notOutfit[w] || name[w] || strings.HasPrefix(w, "@")
		}
		if bad || strings.HasSuffix(t, "girl") || strings.HasSuffix(t, "boy") {
			continue
		}
		out = append(out, t)
		if len(out) == MaxOutfitTags {
			break
		}
	}
	if len(out) == 0 {
		return "", ErrNoOutfit
	}
	return strings.Join(out, ", "), nil
}
