package prompt

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"ipg/internal/llm"
	"ipg/internal/mapread"
)

// Reading the place names off one section of a map picture, for a vision model only
// (internal/mapread cuts the picture and merges the answers). The call asks for names and
// where their markers are, never for links: measured, a model guesses those, and asking
// spent the answer's tokens on them.

// MapTileInput is which section the call reads. The picture itself goes as an image part and
// is kept out of captures.
type MapTileInput struct {
	Tile int `json:"tile"`
	X0   int `json:"x0"`
	Y0   int `json:"y0"`
	X1   int `json:"x1"`
	Y1   int `json:"y1"`
}

// MapTileMaxTokens holds a dense section's answer: about forty names at ~20 tokens each.
const MapTileMaxTokens = 1200

// ErrNoMapTile is an answer that is not a list of places at all. An empty list is an answer.
var ErrNoMapTile = errors.New("no places list in the answer")

// MapTileTask opens the section call's instructions.
const MapTileTask = "You read the place names written on one section of a map of a story world"

const mapTileGrammar = `root ::= "{" ws "\"places\":" ws "[" ws (place ("," ws place)*)? ws "]" ws "}"
place ::= "{" ws "\"name\":" ws str "," ws "\"x\":" ws num "," ws "\"y\":" ws num ws "}"
num ::= "1000" | [1-9] [0-9]? [0-9]? | "0"
str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""
ws ::= [ \t\n]*`

// BuildMapTile asks for every place name on a section, with where its marker is on the
// section's 0-1000 axes. An empty image builds the same text, for replays.
func BuildMapTile(in MapTileInput, image string) ([]llm.Message, string) {
	system := MapTileTask + ". Answer JSON: {\"places\": [{\"name\": \"...\", \"x\": 0-1000, \"y\": 0-1000}, ...]}.\n" +
		"- Every name of a place written on this section: towns, villages, castles, fortresses, ruins, caves, " +
		"forests, lakes, valleys, islands. Spell each exactly as written, one entry per label.\n" +
		"- x and y: where the place's marker (its icon or dot, else the label itself) is in this section, " +
		"0 at the left and top edge, 1000 at the right and bottom edge.\n" +
		"- Only text you can read. Never guess, complete or invent a name. Skip a label cut off by the edge of " +
		"the section, the compass, legends, the title and decoration. A section with no readable name is an " +
		"empty list."
	m := llm.Message{Role: llm.RoleUser, Content: "Read this section of the map."}
	if image != "" {
		m.Images = []string{image}
	}
	return []llm.Message{{Role: llm.RoleSystem, Content: system}, m}, mapTileGrammar
}

// ParseMapTile reads a section's answer: names trimmed, nameless and one-letter entries and
// exact repeats dropped, positions off the axes dropped. A truncated answer keeps the places
// it got to.
func ParseMapTile(answer string, _ MapTileInput) ([]mapread.Reading, error) {
	s := strings.TrimSpace(answer)
	i := strings.Index(s, "{")
	if i < 0 {
		return nil, ErrNoMapTile
	}
	var raw struct {
		Places []struct {
			Name string  `json:"name"`
			X    float64 `json:"x"`
			Y    float64 `json:"y"`
		} `json:"places"`
	}
	body := s[i:]
	whole := body
	if j := strings.LastIndex(body, "}"); j >= 0 {
		whole = body[:j+1] // a closing code fence or a remark after the JSON
	}
	if json.Unmarshal([]byte(whole), &raw) != nil && json.Unmarshal([]byte(llm.CloseJSON(body)), &raw) != nil {
		return nil, ErrNoMapTile
	}
	out := []mapread.Reading{}
	seen := map[string]bool{}
	for _, p := range raw.Places {
		name := strings.Join(strings.Fields(p.Name), " ")
		key := mapread.Key(name)
		if len([]rune(key)) < 2 || p.X < 0 || p.X > mapread.Scale || p.Y < 0 || p.Y > mapread.Scale ||
			math.IsNaN(p.X) || math.IsNaN(p.Y) {
			continue
		}
		dup := fmt.Sprintf("%s@%d,%d", key, int(p.X)/10, int(p.Y)/10)
		if seen[dup] {
			continue
		}
		seen[dup] = true
		out = append(out, mapread.Reading{Name: name, X: p.X, Y: p.Y})
	}
	return out, nil
}
