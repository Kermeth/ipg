package prompt

import (
	"errors"
	"strings"
	"testing"
)

func TestBuildDraftNamesWhoAndKeepsTheTranscriptShort(t *testing.T) {
	var lines []Line
	for i := 0; i < 30; i++ {
		lines = append(lines, Line{Role: LineNarrator, Content: "line " + string(rune('A'+i%26))})
	}
	lines = append(lines, Line{Role: LineNarrator, Content: "A weathered farmer leans on a pitchfork."})
	msgs, grammar := BuildDraft(DraftInput{WorldName: "Aden", PlayerName: "You", Who: " the farmer ", Recent: lines})
	user := msgs[1].Content
	if !strings.Contains(user, "Write the card for: the farmer") || !strings.Contains(user, "weathered farmer") {
		t.Errorf("user = %s", user)
	}
	if strings.Count(user, "Narrator:") != draftRecent {
		t.Errorf("transcript lines = %d, want %d", strings.Count(user, "Narrator:"), draftRecent)
	}
	if !strings.HasPrefix(grammar, "root ::=") {
		t.Errorf("grammar = %q", grammar)
	}
}

func TestParseDraftToleratesWhatModelsDo(t *testing.T) {
	full := `{"name":"Edric Moss","description":"A weathered farmer.","personality":"gruff, wary","example":"\"Dragons are restless.\""}`
	for name, in := range map[string]string{
		"plain":   full,
		"fenced":  "```json\n" + full + "\n```",
		"chatty":  "Here is the card:\n" + full + "\nHope that helps!",
		"cut off": `{"name":"Edric Moss","description":"A weathered farmer.","personality":"gruff, wa`,
	} {
		d, err := ParseDraft(in)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if d.Name != "Edric Moss" || d.Description != "A weathered farmer." {
			t.Errorf("%s: %+v", name, d)
		}
	}
	d, _ := ParseDraft(full)
	// Quotes are kept: an example is speech in quotes with actions between.
	if len(d.Examples) != 1 || d.Examples[0] != `"Dragons are restless."` {
		t.Errorf("old single example not kept: %q", d.Examples)
	}
	d, _ = ParseDraft(`{"name":"Edric Moss","description":"A weathered farmer.","personality":"gruff",
		"core":"  a weathered farmer;\n gruff, wary ","examples":["\"One.\"", "", "Two.", "Three.", "Four."]}`)
	if d.Core != "a weathered farmer; gruff, wary" || strings.Join(d.Examples, "|") != `"One."|Two.|Three.` {
		t.Errorf("core %q, examples %q", d.Core, d.Examples)
	}
	for _, bad := range []string{"", "I can't do that.", `{"name":"","description":"x"}`, `{"name":"X"}`} {
		if _, err := ParseDraft(bad); !errors.Is(err, ErrNoDraft) {
			t.Errorf("ParseDraft(%q) = %v", bad, err)
		}
	}
}
