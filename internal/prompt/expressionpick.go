package prompt

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"ipg/internal/llm"
)

// Suggesting which expression a face image shows, for a vision model only, when neither the
// file name nor the prompt kept in the file tells it. The answer is one of the character's
// labels (a grammar enum) and only a suggestion: the Expressions panel asks the user to keep
// it.

// ExpressionPickInput is the character and the labels to choose from. The image goes as an
// image part and is kept out of captures.
type ExpressionPickInput struct {
	Name   string   `json:"name"`
	Labels []string `json:"labels"`
}

// ExpressionPickMaxTokens holds the one-label answer.
const ExpressionPickMaxTokens = 40

// ErrNoExpression is an answer with no known label in it.
var ErrNoExpression = errors.New("no known expression in the answer")

// ExpressionPickTask opens the call's instructions.
const ExpressionPickTask = "You look at a picture of a roleplay character and say which facial expression it shows"

// BuildExpressionPick asks for the one label that fits the face best. An empty image builds
// the same text, for replays.
func BuildExpressionPick(in ExpressionPickInput, image string) ([]llm.Message, string) {
	system := ExpressionPickTask + ". Judge the face (eyes, brows, mouth) and the body language, never the " +
		"art style or the clothes. Answer JSON: {\"label\": \"...\"}, one of: " + strings.Join(in.Labels, ", ") + "."
	var opts []string
	for _, l := range in.Labels {
		opts = append(opts, strconv.Quote(strconv.Quote(l)))
	}
	if len(opts) == 0 {
		opts = []string{`"\"neutral\""`}
	}
	grammar := `root ::= "{" ws "\"label\":" ws label ws "}"
label ::= ` + strings.Join(opts, " | ") + `
ws ::= [ \t\n]*`
	user := "Which expression is this?"
	if n := strings.TrimSpace(in.Name); n != "" {
		user = "This is " + n + ". " + user
	}
	m := llm.Message{Role: llm.RoleUser, Content: user}
	if image != "" {
		m.Images = []string{image}
	}
	return []llm.Message{{Role: llm.RoleSystem, Content: system}, m}, grammar
}

// ParseExpressionPick reads the label, which must be one of the input's (case aside).
func ParseExpressionPick(answer string, in ExpressionPickInput) (string, error) {
	s := strings.TrimSpace(answer)
	i := strings.Index(s, "{")
	if i < 0 {
		return "", ErrNoExpression
	}
	body := s[i:]
	if j := strings.LastIndex(body, "}"); j >= 0 {
		body = body[:j+1]
	}
	var raw struct {
		Label string `json:"label"`
	}
	if json.Unmarshal([]byte(body), &raw) != nil {
		return "", ErrNoExpression
	}
	got := strings.ToLower(strings.TrimSpace(raw.Label))
	if k := slices.IndexFunc(in.Labels, func(l string) bool { return strings.ToLower(l) == got }); k >= 0 {
		return in.Labels[k], nil
	}
	return "", ErrNoExpression
}
