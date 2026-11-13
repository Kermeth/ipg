package prompt

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ipg/internal/llm"
)

// Asking a vision model which of the ways drawn on a section of a map picture cross water
// (mapread.DrawWays draws them as numbered magenta lines). Measured on the user's map: it
// finds most island crossings and flags about as many land routes, so the answer only marks
// ways "maybe by sea" for the review.

// MapSeaInput is which section was drawn and how many numbered lines it holds. The drawn
// picture goes as an image part and is kept out of captures.
type MapSeaInput struct {
	Tile  int `json:"tile"`
	Lines int `json:"lines"`
}

// MapSeaMaxTokens holds the list of line numbers.
const MapSeaMaxTokens = 200

// ErrNoMapSea is an answer that is not a list of lines.
var ErrNoMapSea = errors.New("no lines list in the answer")

// MapSeaTask opens the call's instructions.
const MapSeaTask = "You look at a section of a fantasy map of a story world with magenta lines drawn on it"

// BuildMapSea asks which numbered lines cross water. An empty image builds the same text,
// for replays.
func BuildMapSea(in MapSeaInput, image string) ([]llm.Message, string) {
	system := MapSeaTask + ", each numbered in a white box and joining two places. Say which lines cross water: " +
		"sea, a strait, a bay or a lake, where a traveller would need a boat. A line that stays on land, crosses " +
		"only a river, or runs along a coast does not cross water. Answer JSON: {\"water\": [line numbers]}, an " +
		"empty list if none."
	var nums []string
	for i := 1; i <= max(in.Lines, 1); i++ {
		nums = append(nums, fmt.Sprintf(`"%d"`, i))
	}
	grammar := `root ::= "{" ws "\"water\":" ws "[" ws (num ("," ws num)*)? ws "]" ws "}"
num ::= ` + strings.Join(nums, " | ") + `
ws ::= [ \t\n]*`
	m := llm.Message{Role: llm.RoleUser, Content: "Which numbered lines cross water?"}
	if image != "" {
		m.Images = []string{image}
	}
	return []llm.Message{{Role: llm.RoleSystem, Content: system}, m}, grammar
}

// ParseMapSea reads the line numbers, 1-based, dropping any outside the drawn ones and
// repeats.
func ParseMapSea(answer string, in MapSeaInput) ([]int, error) {
	s := strings.TrimSpace(answer)
	i := strings.Index(s, "{")
	if i < 0 {
		return nil, ErrNoMapSea
	}
	body := s[i:]
	whole := body
	if j := strings.LastIndex(body, "}"); j >= 0 {
		whole = body[:j+1]
	}
	var raw struct {
		Water []int `json:"water"`
	}
	if json.Unmarshal([]byte(whole), &raw) != nil && json.Unmarshal([]byte(llm.CloseJSON(body)), &raw) != nil {
		return nil, ErrNoMapSea
	}
	out := []int{}
	seen := map[int]bool{}
	for _, n := range raw.Water {
		if n >= 1 && n <= in.Lines && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out, nil
}
