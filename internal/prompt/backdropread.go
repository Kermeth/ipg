package prompt

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"ipg/internal/llm"
)

// Reading a place from its backdrop, for a vision model only: a description, whether it is
// indoors, and its named parts (spots, which give memory earshot). A suggestion for the Map
// panel, which keeps what the user picks.

// BackdropReadInput is the place being read. The backdrop goes as an image part and is kept
// out of captures.
type BackdropReadInput struct {
	Place       string   `json:"place"`
	Description string   `json:"description"`
	Spots       []string `json:"spots"`
}

// BackdropReading is what a backdrop suggests.
type BackdropReading struct {
	Description string   `json:"description"`
	Indoors     bool     `json:"indoors"`
	Spots       []string `json:"spots"`
}

// Caps on a backdrop reading.
const (
	BackdropReadMaxTokens = 500
	maxBackdropDescRunes  = 900
	maxSpotWords          = 4
)

// viewerWords mark a sentence that speaks to someone looking at the picture rather than
// about the place ("we see a tavern").
var viewerWords = regexp.MustCompile(`(?i)\b(we|you|one) (can )?(see|notice|spot)\b|\bviewer\b|\b(is|are) shown\b`)

// ErrNoBackdropReading is an answer with nothing usable in it.
var ErrNoBackdropReading = errors.New("nothing read from the backdrop")

// BackdropReadTask opens the call's instructions.
const BackdropReadTask = "You look at the picture of a place in a story world and describe it for the story"

const backdropReadGrammar = `root ::= "{" ws "\"description\":" ws str "," ws "\"indoors\":" ws ("true" | "false") "," ws "\"spots\":" ws "[" ws (str ("," ws str)*)? ws "]" ws "}"
str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""
ws ::= [ \t\n]*`

// BuildBackdropRead asks what the picture shows of the place. An empty image builds the same
// text, for replays.
func BuildBackdropRead(in BackdropReadInput, image string) ([]llm.Message, string) {
	system := BackdropReadTask + ". Answer JSON: {\"description\": \"...\", \"indoors\": true or false, \"spots\": [\"...\"]}.\n" +
		"- description: two to four sentences of what a visitor finds there: the space, its light, what fills it, " +
		"its smell or sound if the picture suggests it. Never mention the picture, its style or a viewer; no people " +
		"by name.\n" +
		"- indoors: true when the place is under a roof (a tavern, a hall, a cave), false when it is open to the sky.\n" +
		"- spots: up to ten named parts of the place where someone could stand apart from the rest, each one to four " +
		"words (\"the bar\", \"the hearth\", \"the balcony\", \"the far tables\"). Only what the picture shows."
	user := "The place is " + strings.TrimSpace(in.Place) + "."
	if d := strings.TrimSpace(in.Description); d != "" {
		user += "\nIt is described as: " + d
	}
	if len(in.Spots) > 0 {
		user += "\nIts parts so far: " + strings.Join(in.Spots, ", ")
	}
	m := llm.Message{Role: llm.RoleUser, Content: user}
	if image != "" {
		m.Images = []string{image}
	}
	return []llm.Message{{Role: llm.RoleSystem, Content: system}, m}, backdropReadGrammar
}

// ParseBackdropRead reads the suggestion: the description without sentences about the
// picture, capped at a sentence end; spots trimmed, lower-cased like the tracker's, short
// enough to be a name, not already the place's, at most MaxSpots.
func ParseBackdropRead(answer string, in BackdropReadInput) (BackdropReading, error) {
	return readPlaceAnswer(answer, in.Spots, func(sen string) string {
		sen = aboutThePicture.ReplaceAllString(sen, "")
		if pictureWords.MatchString(sen) || viewerWords.MatchString(sen) {
			return ""
		}
		return sen
	})
}

// readPlaceAnswer reads a description of a place, whether it is indoors, and the spots it does
// not have yet. keep gives back each sentence as it should stand, or "" to drop it.
func readPlaceAnswer(answer string, spots []string, keep func(string) string) (BackdropReading, error) {
	s := strings.TrimSpace(answer)
	i := strings.Index(s, "{")
	if i < 0 {
		return BackdropReading{}, ErrNoBackdropReading
	}
	body := s[i:]
	whole := body
	if j := strings.LastIndex(body, "}"); j >= 0 {
		whole = body[:j+1]
	}
	var raw struct {
		Description string   `json:"description"`
		Indoors     bool     `json:"indoors"`
		Spots       []string `json:"spots"`
	}
	if json.Unmarshal([]byte(whole), &raw) != nil && json.Unmarshal([]byte(llm.CloseJSON(body)), &raw) != nil {
		return BackdropReading{}, ErrNoBackdropReading
	}
	out := BackdropReading{Indoors: raw.Indoors, Spots: []string{}}
	var kept []string
	n := 0
	for _, sen := range sentences(strings.Join(strings.Fields(raw.Description), " ")) {
		if sen = keep(strings.TrimSpace(sen)); sen == "" {
			continue
		}
		if n+len([]rune(sen)) > maxBackdropDescRunes {
			break
		}
		r := []rune(sen)
		r[0] = []rune(strings.ToUpper(string(r[0])))[0]
		kept = append(kept, string(r))
		n += len(r) + 1
	}
	out.Description = strings.Join(kept, " ")
	have := map[string]bool{}
	for _, sp := range spots {
		have[SpotKey(sp)] = true
	}
	for _, sp := range raw.Spots {
		sp = strings.ToLower(strings.Trim(strings.Join(strings.Fields(sp), " "), `."'`))
		k := SpotKey(sp)
		if k == "" || have[k] || len(strings.Fields(sp)) > maxSpotWords {
			continue
		}
		have[k] = true
		out.Spots = append(out.Spots, sp)
		if len(out.Spots)+len(spots) >= MaxSpots {
			break
		}
	}
	if out.Description == "" && len(out.Spots) == 0 {
		return BackdropReading{}, ErrNoBackdropReading
	}
	return out, nil
}
