package prompt

import (
	"strings"
	"testing"
)

func TestImageCheck(t *testing.T) {
	in := ImageCheckInput{Name: "Rhea", Appearance: "1girl, white hair, violet eyes", Expression: "joy"}
	msgs, g := BuildImageCheck(in, "data:image/png;base64,AAAA")
	if g == "" || len(msgs[1].Images) != 1 || !strings.Contains(msgs[1].Content, "white hair") || !strings.Contains(msgs[1].Content, "joy") {
		t.Fatalf("%+v", msgs[1])
	}
	got, err := ParseImageCheck(`{"look_ok": false, "expression_ok": true, "notes": ["hair: brown here, white in the look", " ", "a", "b", "c"]}`, in)
	if err != nil || got.LookOK || !got.ExpressionOK || len(got.Notes) != 3 || got.Notes[0] != "hair: brown here, white in the look" {
		t.Errorf("%+v %v", got, err)
	}
	// Fine on both counts keeps no notes; no look to compare means the look is fine.
	if got, _ := ParseImageCheck(`{"look_ok": true, "expression_ok": true, "notes": ["lovely"]}`, in); len(got.Notes) != 0 {
		t.Errorf("notes on a fine picture: %+v", got)
	}
	if got, _ := ParseImageCheck(`{"look_ok": false, "expression_ok": true, "notes": ["x"]}`, ImageCheckInput{Expression: "joy"}); !got.LookOK {
		t.Errorf("look judged with nothing to compare: %+v", got)
	}
	if _, err := ParseImageCheck("looks fine to me", in); err == nil {
		t.Error("prose taken for a verdict")
	}
}
