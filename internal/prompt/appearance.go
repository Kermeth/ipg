package prompt

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"ipg/internal/imgprompt"
	"ipg/internal/llm"
)

// AppearanceInput is a card to read for how its character looks, as image-model tags.
type AppearanceInput struct {
	Name        string
	Description string
}

// Caps on an appearance.
const (
	AppearanceMaxTokens = 300
	// MaxAppearanceTags is how many tags an appearance keeps, the count tag aside.
	MaxAppearanceTags  = 20
	maxAppearanceWords = 4
	// appearanceDescription is how much of the card the call reads.
	appearanceDescription = 6000
)

// ErrNoAppearance is an answer with nothing usable in it.
var ErrNoAppearance = errors.New("no appearance in the answer")

const appearanceGrammar = `root ::= "{" ws "\"count\":" ws ("\"1girl\"" | "\"1boy\"" | "\"1other\"") "," ws "\"tags\":" ws "[" ws (str ("," ws str)*)? ws "]" ws "}"
str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""
ws ::= [ \t\n]*`

// AppearanceTask opens the appearance call's instructions.
const AppearanceTask = "You turn a roleplay character's description into tags for an anime image model"

// BuildAppearance asks for a character's lasting look as Danbooru-style tags.
func BuildAppearance(in AppearanceInput) ([]llm.Message, string) {
	system := AppearanceTask + " " +
		"(Danbooru style). Answer JSON: {\"count\": \"1girl\" | \"1boy\" | \"1other\", \"tags\": [\"...\", ...]}.\n" +
		"- Only what lasts and shows: apparent age, hair (length, colour, style), eye colour, skin, " +
		"build and height, species features (ears, horns, tail, wings), scars, tattoos, freckles, glasses, piercings.\n" +
		"- Never clothing, armour or what they carry: that changes in the story and is added apart.\n" +
		"- Never expressions, poses, the background, quality tags or their name.\n" +
		"- Short lowercase tags, one to three words each, most defining first; at most 20. " +
		"Read the \"Look:\" paragraph first if there is one."
	d := strings.TrimSpace(in.Description)
	if r := []rune(d); len(r) > appearanceDescription {
		d = string(r[:appearanceDescription]) + "…"
	}
	user := "Name: " + strings.TrimSpace(in.Name) + "\n\nDescription:\n" + d
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: user},
	}, appearanceGrammar
}

// Words that mark a tag the appearance must not keep: clothing (the tracker's outfit carries
// it), expressions and framing (each prompt adds its own), quality tags (the user's style).
var notAppearance = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`dress dresses shirt shirts skirt skirts jacket coat cloak robe robes
		armor armour boots boot shoes shoe sandals gloves glove hat hood hoodie pants trousers jeans shorts
		uniform kimono apron belt scarf cape tunic vest stockings thighhighs pantyhose socks bikini swimsuit
		sweater corset bra panties underwear lingerie jerkin leotard gown blouse bodysuit outfit clothes
		clothing garb attire sleeves sleeveless naked nude topless
		smile smiling frown frowning blush blushing crying tears angry happy sad expression
		looking viewer upper body full portrait background simple standing sitting pose
		masterpiece quality best score solo
		visible exposed see-through`) {
		notAppearance[w] = true
	}
}

// ParseAppearance reads the tags an answer gives, the count tag first. It drops clothing,
// expressions, framing and quality tags, the character's name, anything longer than a short
// tag, and repeats, and keeps at most MaxAppearanceTags.
func ParseAppearance(answer string, in AppearanceInput) (string, error) {
	s := strings.TrimSpace(answer)
	i := strings.Index(s, "{")
	if i < 0 {
		return "", ErrNoAppearance
	}
	var raw struct {
		Count string   `json:"count"`
		Tags  []string `json:"tags"`
	}
	if json.Unmarshal([]byte(s[i:]), &raw) != nil && json.Unmarshal([]byte(llm.CloseJSON(s[i:])), &raw) != nil {
		return "", ErrNoAppearance
	}
	return appearanceTags(raw.Count, raw.Tags, in.Name)
}

// appearanceTags keeps the count tag, then the tags an appearance may hold (see
// ParseAppearance), and fails with nothing past the count.
func appearanceTags(count string, tags []string, cardName string) (string, error) {
	name := map[string]bool{}
	for _, w := range strings.Fields(strings.ToLower(CardName(cardName))) {
		name[w] = true
	}
	var out []string
	if c := imgprompt.Tag(count); slices.Contains([]string{"1girl", "1boy", "1other"}, c) {
		out = append(out, c)
	}
	n := 0
	for _, t := range tags {
		t = strings.Trim(imgprompt.Tag(t), `."'`)
		words := strings.Fields(t)
		if t == "" || len(words) > maxAppearanceWords || slices.Contains(out, t) || strings.ContainsAny(t, "{}|()") {
			continue
		}
		bad := false
		for _, w := range words {
			bad = bad || notAppearance[w] || name[w] || strings.HasPrefix(w, "@")
		}
		if bad || strings.HasSuffix(t, "girl") || strings.HasSuffix(t, "boy") {
			continue
		}
		out = append(out, t)
		if n++; n == MaxAppearanceTags {
			break
		}
	}
	if n == 0 {
		return "", ErrNoAppearance
	}
	return strings.Join(out, ", "), nil
}
