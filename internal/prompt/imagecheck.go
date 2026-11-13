package prompt

import (
	"encoding/json"
	"errors"
	"strings"

	"ipg/internal/llm"
)

// Checking a character's generated image against what it was meant to show, for a vision
// model only: their lasting look (the appearance tags) and the expression it is filed under.
// It only warns; the user decides whether to make the image again.

// ImageCheckInput is what the image was meant to show. The image goes as an image part and
// is kept out of captures.
type ImageCheckInput struct {
	Name       string `json:"name"`
	Appearance string `json:"appearance"`
	Expression string `json:"expression"`
}

// ImageCheck is the verdict on one image.
type ImageCheck struct {
	LookOK       bool     `json:"lookOk"`
	ExpressionOK bool     `json:"expressionOk"`
	Notes        []string `json:"notes"`
}

// Caps on a check.
const (
	ImageCheckMaxTokens = 300
	maxCheckNotes       = 3
	maxCheckNoteRunes   = 120
)

// ErrNoImageCheck is an answer that is no verdict.
var ErrNoImageCheck = errors.New("no verdict in the answer")

// ImageCheckTask opens the call's instructions.
const ImageCheckTask = "You check a generated picture of a roleplay character against what it should show"

const imageCheckGrammar = `root ::= "{" ws "\"look_ok\":" ws bool "," ws "\"expression_ok\":" ws bool "," ws "\"notes\":" ws "[" ws (str ("," ws str)*)? ws "]" ws "}"
bool ::= "true" | "false"
str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""
ws ::= [ \t\n]*`

// BuildImageCheck asks whether the picture keeps their look and shows the expression. An
// empty image builds the same text, for replays.
func BuildImageCheck(in ImageCheckInput, image string) ([]llm.Message, string) {
	system := ImageCheckTask + ". Answer JSON: {\"look_ok\": true or false, \"expression_ok\": true or false, \"notes\": [\"...\"]}.\n" +
		"- look_ok: false only when something the look lists is clearly different in the picture (another hair " +
		"colour or length, other eyes, a missing horn or ear shape). Clothes, pose, framing and art style never count.\n" +
		"- expression_ok: false when the face clearly shows another expression than the one asked.\n" +
		"- notes: up to three short notes on what differs (\"hair: brown here, white in the look\"), empty when both are fine."
	user := "Character: " + strings.TrimSpace(in.Name)
	if a := strings.TrimSpace(in.Appearance); a != "" {
		user += "\nTheir look: " + a
	}
	if e := strings.TrimSpace(in.Expression); e != "" {
		user += "\nExpression asked: " + e
	}
	m := llm.Message{Role: llm.RoleUser, Content: user}
	if image != "" {
		m.Images = []string{image}
	}
	return []llm.Message{{Role: llm.RoleSystem, Content: system}, m}, imageCheckGrammar
}

// ParseImageCheck reads the verdict: notes trimmed, short, at most maxCheckNotes; a verdict
// that is fine on both counts keeps no notes. With no look to compare, the look is fine.
func ParseImageCheck(answer string, in ImageCheckInput) (ImageCheck, error) {
	s := strings.TrimSpace(answer)
	i := strings.Index(s, "{")
	if i < 0 {
		return ImageCheck{}, ErrNoImageCheck
	}
	body := s[i:]
	whole := body
	if j := strings.LastIndex(body, "}"); j >= 0 {
		whole = body[:j+1]
	}
	var raw struct {
		LookOK       *bool    `json:"look_ok"`
		ExpressionOK *bool    `json:"expression_ok"`
		Notes        []string `json:"notes"`
	}
	if json.Unmarshal([]byte(whole), &raw) != nil && json.Unmarshal([]byte(llm.CloseJSON(body)), &raw) != nil {
		return ImageCheck{}, ErrNoImageCheck
	}
	if raw.LookOK == nil && raw.ExpressionOK == nil {
		return ImageCheck{}, ErrNoImageCheck
	}
	out := ImageCheck{LookOK: raw.LookOK == nil || *raw.LookOK, ExpressionOK: raw.ExpressionOK == nil || *raw.ExpressionOK, Notes: []string{}}
	if strings.TrimSpace(in.Appearance) == "" {
		out.LookOK = true
	}
	if out.LookOK && out.ExpressionOK {
		return out, nil
	}
	for _, n := range raw.Notes {
		n = strings.Join(strings.Fields(n), " ")
		if n == "" {
			continue
		}
		if r := []rune(n); len(r) > maxCheckNoteRunes {
			n = string(r[:maxCheckNoteRunes]) + "…"
		}
		out.Notes = append(out.Notes, n)
		if len(out.Notes) == maxCheckNotes {
			break
		}
	}
	return out, nil
}
