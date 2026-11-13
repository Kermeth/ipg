package prompt

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"ipg/internal/llm"
)

// Reading a character's look from their portrait, for a vision model only. One call answers
// both looks the app keeps: the card description's "Look:" paragraph (story prompts read it)
// and the appearance tags (image prompts only). The picture wins where it and the card
// disagree; what it cannot show (height, a scar under the clothes) stays from the card.

// PortraitLookInput is what the call reads besides the picture, which never goes in here: it
// is sent as an image part and kept out of captures, so replays need none.
type PortraitLookInput struct {
	Name string `json:"name"`
	// Look is the card's "Look:" paragraph without its label, empty when it has none.
	Look string `json:"look"`
	// Description is the whole card description, for who they are.
	Description string `json:"description"`
	// Appearance is their image tags now, merged with what the picture shows rather than
	// thrown away: a picture does not show everything the card says.
	Appearance string `json:"appearance"`
}

// PortraitLook is what a portrait call gives. Either part may be empty, never both.
type PortraitLook struct {
	Look       string `json:"look"`
	Appearance string `json:"appearance"`
}

// Caps on a portrait look.
const (
	PortraitLookMaxTokens = 600
	// maxLookRunes caps the paragraph, cut at a sentence end.
	maxLookRunes = 1200
)

// ErrNoPortraitLook is an answer with neither a paragraph nor tags in it.
var ErrNoPortraitLook = errors.New("no look in the answer")

const portraitLookGrammar = `root ::= "{" ws "\"look\":" ws str "," ws "\"count\":" ws ("\"1girl\"" | "\"1boy\"" | "\"1other\"") "," ws "\"tags\":" ws "[" ws (str ("," ws str)*)? ws "]" ws "}"
str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""
ws ::= [ \t\n]*`

// PortraitLookTask opens the portrait call's instructions.
const PortraitLookTask = "You look at the portrait of a roleplay character and describe how they look"

// BuildPortraitLook asks for a character's lasting look from their picture, given as a data
// URL. An empty image builds the same text, for replays.
func BuildPortraitLook(in PortraitLookInput, image string) ([]llm.Message, string) {
	system := PortraitLookTask + ". Answer JSON: {\"look\": \"...\", \"count\": \"1girl\" | \"1boy\" | \"1other\", \"tags\": [\"...\", ...]}.\n" +
		"- look: their \"Look:\" paragraph, rewritten to match the picture: third person, plain prose, two to five " +
		"sentences, no label. Only lasting features: apparent age, face, hair (length, colour, style), eyes, skin, " +
		"build, species features (ears, horns, tail, wings), marks, scars, tattoos, glasses, piercings. " +
		"Never clothes, what they carry, their pose, expression, the background or the art style, and never " +
		"mention the image itself. Where the picture and the card disagree, the picture is right; keep what the " +
		"card says that a picture cannot show (height, a voice, a scar under the clothes).\n" +
		"- count and tags: the same look as tags for an anime image model (Danbooru style): short lowercase tags, " +
		"one to three words each, most defining first, at most 20; the same features only, never clothing, " +
		"expressions, framing, quality tags or their name. If they have tags now, merge: keep every tag now " +
		"that the picture does not contradict (body, build and features it hides or crops stay), replace a tag " +
		"the picture contradicts with what it shows (\"brown hair\" becomes \"white hair\"), and add what the " +
		"picture shows that no tag says yet. Never drop a tag only because the picture is unclear about it."
	d := strings.TrimSpace(in.Description)
	if r := []rune(d); len(r) > appearanceDescription {
		d = string(r[:appearanceDescription]) + "…"
	}
	user := "Name: " + strings.TrimSpace(in.Name) + "\n\nDescription:\n" + d
	if l := strings.TrimSpace(in.Look); l != "" {
		user += "\n\nTheir Look paragraph now:\n" + l
	}
	if a := strings.TrimSpace(in.Appearance); a != "" {
		user += "\n\nTheir tags now (merge, do not start over):\n" + a
	}
	user += "\n\nThe picture is their portrait."
	m := llm.Message{Role: llm.RoleUser, Content: user}
	if image != "" {
		m.Images = []string{image}
	}
	return []llm.Message{{Role: llm.RoleSystem, Content: system}, m}, portraitLookGrammar
}

var (
	// aboutThePicture opens a sentence that talks about the picture before the person.
	aboutThePicture = regexp.MustCompile(`(?i)^(in|from) (the|this) (image|picture|portrait|illustration|artwork),?\s*`)
	// pictureWords mark a sentence about the picture, its framing or its style.
	pictureWords = regexp.MustCompile(`(?i)\b(image|picture|portrait|illustration|artwork|background|art style|drawn|depicted|depicts|pose|posing)\b`)
	// wearing marks a sentence about clothes, which the tracker's outfit carries.
	wearing = regexp.MustCompile(`(?i)\b(wears|wearing|worn|dressed|clad|clothed|garbed)\b`)
	// lookLabel is a "Look:" the model put in front anyway.
	lookLabel = regexp.MustCompile(`(?i)^\W*look\W*:\s*`)
)

// ParsePortraitLook reads a portrait answer: the paragraph without sentences about the
// picture or the clothes, capped at a sentence end, and the tags as ParseAppearance keeps
// them. It fails only when both come out empty.
func ParsePortraitLook(answer string, in PortraitLookInput) (PortraitLook, error) {
	s := strings.TrimSpace(answer)
	i := strings.Index(s, "{")
	if i < 0 {
		return PortraitLook{}, ErrNoPortraitLook
	}
	var raw struct {
		Look  string   `json:"look"`
		Count string   `json:"count"`
		Tags  []string `json:"tags"`
	}
	if json.Unmarshal([]byte(s[i:]), &raw) != nil && json.Unmarshal([]byte(llm.CloseJSON(s[i:])), &raw) != nil {
		return PortraitLook{}, ErrNoPortraitLook
	}
	var out PortraitLook
	out.Appearance, _ = appearanceTags(raw.Count, raw.Tags, in.Name)
	out.Look = cleanLook(raw.Look)
	if out.Look == "" && out.Appearance == "" {
		return PortraitLook{}, ErrNoPortraitLook
	}
	return out, nil
}

// cleanLook makes the answer's paragraph one line of kept sentences, within maxLookRunes.
func cleanLook(text string) string {
	text = lookLabel.ReplaceAllString(strings.Join(strings.Fields(text), " "), "")
	var kept []string
	n := 0
	for _, sen := range sentences(text) {
		sen = aboutThePicture.ReplaceAllString(strings.TrimSpace(sen), "")
		if sen == "" || pictureWords.MatchString(sen) || wearing.MatchString(sen) {
			continue
		}
		r := []rune(sen)
		r[0] = []rune(strings.ToUpper(string(r[0])))[0]
		if n+len(r) > maxLookRunes {
			break
		}
		kept = append(kept, string(r))
		n += len(r) + 1
	}
	return strings.Join(kept, " ")
}

// labelLine is a line opening a labelled paragraph ("Who:", "Tells:").
var labelLine = regexp.MustCompile(`^\W{0,3}[A-Z][A-Za-z ]{0,20}\W{0,3}:`)

// lookLine is a line opening the "Look:" paragraph.
var lookLine = regexp.MustCompile(`(?i)^\W{0,3}look\W{0,3}:`)

// LookOf returns a description's "Look:" paragraph without its label, or "".
func LookOf(description string) string {
	lines := strings.Split(description, "\n")
	for i, l := range lines {
		if !lookLine.MatchString(strings.TrimSpace(l)) {
			continue
		}
		end := paragraphEnd(lines, i)
		return lookLabel.ReplaceAllString(strings.TrimSpace(strings.Join(lines[i:end], " ")), "")
	}
	return ""
}

// paragraphEnd is the line after the labelled paragraph starting at i: the next blank line
// or the next label.
func paragraphEnd(lines []string, i int) int {
	j := i + 1
	for j < len(lines) {
		t := strings.TrimSpace(lines[j])
		if t == "" || labelLine.MatchString(t) {
			break
		}
		j++
	}
	return j
}

// SpliceLook puts look in a description as its "Look:" paragraph: in place of the one it has,
// else after the "Who:" paragraph, else at the end. Paragraphs keep the description's own
// spacing (a blank line between them, or none).
func SpliceLook(description, look string) string {
	look = strings.TrimSpace(look)
	if look == "" {
		return description
	}
	para := "Look: " + look
	d := strings.TrimRight(description, " \n\t")
	if strings.TrimSpace(d) == "" {
		return para
	}
	lines := strings.Split(d, "\n")
	for i, l := range lines {
		if lookLine.MatchString(strings.TrimSpace(l)) {
			end := paragraphEnd(lines, i)
			return strings.Join(append(append(append([]string{}, lines[:i]...), para), lines[end:]...), "\n")
		}
	}
	sep := []string{para}
	if strings.Contains(d, "\n\n") {
		sep = []string{"", para}
	}
	for i, l := range lines {
		if strings.HasPrefix(strings.ToLower(strings.TrimLeft(strings.TrimSpace(l), "*#_ ")), "who") &&
			labelLine.MatchString(strings.TrimSpace(l)) {
			end := paragraphEnd(lines, i)
			out := append(append([]string{}, lines[:end]...), sep...)
			return strings.Join(append(out, lines[end:]...), "\n")
		}
	}
	return d + "\n\n" + para
}
