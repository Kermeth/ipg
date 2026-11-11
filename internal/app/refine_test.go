package app

import (
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

func TestReworkReturnsTheFieldOnly(t *testing.T) {
	f := newChatFixture(t)
	f.model.picks = []string{`{"text":"the keeper of the light; sardonic, patient"}`}
	got, err := f.chat.Rework(f.ctx, f.world.ID, ReworkRequest{Fields: store.CharacterFields{Name: "Wren", Core: "the keeper"}, Field: "core", Instruction: "more sarcastic"})
	if err != nil || got != "the keeper of the light; sardonic, patient" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := f.chat.Rework(f.ctx, f.world.ID, ReworkRequest{Field: "name", Instruction: "x"}); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("an unknown field: %v", err)
	}
}

func TestInterviewSendsNothingOfTheStory(t *testing.T) {
	f := newChatFixture(t)
	odo := f.npc(t, "Odo", "")
	f.model.replies = []string{"Odo: Should not see.", "Morning."}
	if _, err := f.chat.Send(f.ctx, f.world.ID, "SECRET-STORY-LINE", odo.ID); err != nil {
		t.Fatal(err)
	}
	before, _ := f.st.WorldMessages(f.ctx, f.world.ID)
	f.model.replies = []string{"Wren: *She squints.* \"Who's asking?\"\nYou: I am."}
	got, err := f.chat.Interview(f.ctx, f.world.ID, InterviewRequest{
		Fields: store.CharacterFields{Name: "Wren", Description: "Who: the lighthouse keeper."},
		Lines:  []InterviewLine{{Player: true, Text: "What's your name?"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != `*She squints.* "Who's asking?"` {
		t.Errorf("reply = %q", got)
	}
	var all strings.Builder
	for _, m := range f.model.lastRequest()["messages"].([]any) {
		all.WriteString(m.(map[string]any)["content"].(string))
	}
	if strings.Contains(all.String(), "SECRET-STORY-LINE") || !strings.Contains(all.String(), "the lighthouse keeper") {
		t.Errorf("interview prompt:\n%s", all.String())
	}
	after, _ := f.st.WorldMessages(f.ctx, f.world.ID)
	if len(after) != len(before) {
		t.Error("the interview wrote to the transcript")
	}
	streamed := false
	for _, e := range f.events {
		if s, ok := e.(InterviewStream); ok && s.Chunk != "" {
			streamed = true
		}
	}
	if !streamed {
		t.Error("nothing streamed as interview.stream")
	}
	if _, err := f.chat.Interview(f.ctx, f.world.ID, InterviewRequest{Fields: store.CharacterFields{Name: "Wren"}}); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("no lines: %v", err)
	}
}
