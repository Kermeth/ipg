package prompt

import (
	"strings"
	"testing"
)

func TestExpressionPick(t *testing.T) {
	in := ExpressionPickInput{Name: "Mira", Labels: []string{"joy", "anger", "smug face"}}
	msgs, g := BuildExpressionPick(in, "data:image/png;base64,AAAA")
	if len(msgs[1].Images) != 1 || !strings.Contains(g, `"\"smug face\""`) || !strings.Contains(msgs[1].Content, "Mira") {
		t.Fatalf("%q\n%s", msgs[1].Content, g)
	}
	if got, err := ParseExpressionPick(`{"label": "Smug Face"}`, in); err != nil || got != "smug face" {
		t.Errorf("%q %v", got, err)
	}
	if _, err := ParseExpressionPick(`{"label": "sorrow"}`, in); err == nil {
		t.Error("a label not offered was taken")
	}
	if _, err := ParseExpressionPick("happy", in); err == nil {
		t.Error("prose taken for an answer")
	}
}
