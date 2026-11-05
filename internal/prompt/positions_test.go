package prompt

import (
	"strings"
	"testing"

	"ipg/internal/preset"
)

func TestTrackerPassAsksForPositionsAndPositionsArrivals(t *testing.T) {
	in := trackerInput()
	in.Kinds.Positions = true
	in.Present[1].Position = "behind the anvil"
	msgs, grammar := BuildTracker(in)
	user := msgs[1].Content
	for _, want := range []string{"Aria (the user's character) — at: unknown;", "Torvin — at: behind the anvil;"} {
		if !strings.Contains(user, want) {
			t.Errorf("missing %q in:\n%s", want, user)
		}
	}
	if !strings.Contains(msgs[0].Content, "- position: where they are") {
		t.Errorf("no position rule:\n%s", msgs[0].Content)
	}
	// Being across the room is not leaving.
	if !strings.Contains(msgs[0].Content, "went out of this place") || !strings.Contains(msgs[0].Content, "across the room") {
		t.Errorf("left rule not tightened:\n%s", msgs[0].Content)
	}
	// Someone arriving may be given a state in the same pass.
	for _, want := range []string{`"\"position\":" ws strnull`, `pname ::= "\"Aria\"" | "\"Torvin\"" | "\"Sera\""`} {
		if !strings.Contains(grammar, want) {
			t.Errorf("grammar missing %q:\n%s", want, grammar)
		}
	}

	answer := `{"minutes": 1, "characters": [
		{"name": "Torvin", "position": "  by the forge,\n  arms crossed  ", "outfit": null},
		{"name": "Sera", "position": "in the doorway", "mood": "curious"},
		{"name": "Aria", "position": "unchanged"}],
		"arrived": ["Sera"], "left": []}`
	d, err := ParseTracker(answer, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Characters) != 2 {
		t.Fatalf("characters = %+v", d.Characters)
	}
	if p := d.Characters[0].Position; p == nil || *p != "by the forge, arms crossed" {
		t.Errorf("torvin position = %v", p)
	}
	if s := d.Characters[1]; s.Name != "Sera" || s.Position == nil || *s.Position != "in the doorway" || *s.Mood != "curious" {
		t.Errorf("arrival = %+v", s)
	}

	// Someone absent who did not arrive gets nothing; neither does a disabled kind.
	d, _ = ParseTracker(strings.Replace(answer, `"arrived": ["Sera"]`, `"arrived": []`, 1), in)
	for _, c := range d.Characters {
		if c.Name == "Sera" {
			t.Errorf("absent Sera kept: %+v", c)
		}
	}
	in.Kinds.Positions = false
	d, _ = ParseTracker(answer, in)
	for _, c := range d.Characters {
		if c.Position != nil {
			t.Errorf("disabled positions leaked: %+v", c)
		}
	}
	if _, g := BuildTracker(in); !strings.Contains(g, `"\"position\":" ws strnull`) {
		t.Error("the grammar's shape must not depend on the kind")
	}
	long := strings.Repeat("x", 300)
	in.Kinds.Positions = true
	d, _ = ParseTracker(`{"characters": [{"name": "Torvin", "position": "`+long+`"}]}`, in)
	if len([]rune(*d.Characters[0].Position)) != MaxPosition {
		t.Errorf("position not clipped: %d", len(*d.Characters[0].Position))
	}
}

func TestPositionsRideWithTheAnchor(t *testing.T) {
	in := baseInput()
	in.Speaker.Core = "the smith of Saltmarsh"
	in.Present[0] = in.Speaker
	in.Positions = []Position{{Name: "Aria", At: "on the bench"}, {Name: "Torvin", At: "at the anvil"}, {Name: "Sera", At: " "}}
	msgs := Build(in).Messages
	var anchor string
	for _, m := range msgs {
		if strings.Contains(m.Content, "Who Torvin is:") {
			anchor = m.Content
		}
	}
	want := PositionsHeader + "\n- Aria: on the bench\n- Torvin: at the anvil]"
	if !strings.Contains(anchor, want) {
		t.Errorf("anchor = %q", anchor)
	}
	if strings.Count(joined(msgs), PositionsHeader) != 1 {
		t.Errorf("positions sent more than once:\n%s", joined(msgs))
	}

	// Impersonation has no anchor of its own but still needs to know where people are.
	imp := in
	imp.Impersonate = true
	if all := joined(Build(imp).Messages); !strings.Contains(all, want) || strings.Contains(all, "Who Torvin is:") {
		t.Errorf("impersonation:\n%s", all)
	}

	// With the anchor switched off, positions move to the story state block.
	off := in
	off.Preset = off.Preset.Normalise()
	off.Preset.Find(preset.MarkerCharAnchor).Enabled = false
	all := joined(Build(off).Messages)
	if strings.Contains(all, "Who Torvin is:") || !strings.Contains(all, StoryStateHeader) || !strings.Contains(all, want) {
		t.Errorf("anchor off:\n%s", all)
	}

	// Nobody known: nothing at all.
	in.Positions = nil
	if strings.Contains(joined(Build(in).Messages), PositionsHeader) {
		t.Error("empty positions rendered")
	}
}
