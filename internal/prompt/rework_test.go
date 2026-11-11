package prompt

import (
	"strings"
	"testing"
)

func TestParseReworkPerField(t *testing.T) {
	in := ReworkInput{Name: "Wren", Field: ReworkDescription}
	got, err := ParseRework(`<think>hmm</think>{"text":"Who: a keeper.\n\n\n  Look: tall."}`, in)
	if err != nil || got != "Who: a keeper.\n\nLook: tall." {
		t.Errorf("description = %q, %v", got, err)
	}
	in.Field = ReworkCore
	if got, _ = ParseRework(`{"text":"the keeper;\n quiet"}`, in); got != "the keeper; quiet" {
		t.Errorf("core = %q", got)
	}
	in.Field = ReworkPersonality
	if got, _ = ParseRework(`Grim and patient.`, in); got != "Grim and patient." {
		t.Errorf("plain answer = %q", got)
	}
	in.Field = ReworkExamples
	got, err = ParseRework(`{"examples":["*Nods.* \"Yes.\"","*Shrugs.* \"No.\""]}`, in)
	if err != nil || !strings.HasPrefix(got, "<START>") || !strings.Contains(got, `"No."`) {
		t.Errorf("examples = %q, %v", got, err)
	}
	if _, err := ParseRework(`{"examples":[]}`, in); err == nil {
		t.Error("empty examples accepted")
	}
	in.Field = ReworkCore
	if _, err := ParseRework(`{"text":""}`, in); err == nil {
		t.Error("empty text accepted")
	}
}

func TestBuildReworkNamesTheFieldAndInstruction(t *testing.T) {
	msgs, g := BuildRework(ReworkInput{Name: "Wren", Core: "the keeper", Description: "Who: a keeper.", Field: ReworkExamples, Instruction: "more sarcastic"})
	if !strings.Contains(msgs[0].Content, "the examples") || !strings.Contains(msgs[1].Content, "Instruction: more sarcastic") ||
		!strings.Contains(g, "examples") {
		t.Errorf("messages = %+v\n%s", msgs, g)
	}
}
