package prompt

import (
	"strings"
	"testing"

	"ipg/internal/preset"
)

func TestCoreOfUsesTheCardOrDerivesIt(t *testing.T) {
	ex := func(s string) string { return strings.TrimSpace(Expand(s, Vars{"char": "Odo"})) }
	if got := CoreOf(Character{Name: "Odo", Core: " the barkeep;\n chatty ", Description: "Ignored."}, ex); got != "the barkeep; chatty" {
		t.Errorf("written core = %q", got)
	}
	got := CoreOf(Character{Name: "Odo", Description: "{{char}} keeps the Gilded Eel. He gossips.", Personality: "nosy, pious"}, ex)
	if got != "Odo keeps the Gilded Eel; nosy, pious" {
		t.Errorf("derived core = %q", got)
	}
	if got := CoreOf(Character{Name: "X", Core: strings.Repeat("a", 400)}, ex); len([]rune(got)) != maxCore+1 {
		t.Errorf("core not capped: %d runes", len([]rune(got)))
	}
}

func TestAnchorComesAfterTheHistory(t *testing.T) {
	in := baseInput()
	in.Speaker.Core = "the smith of Saltmarsh; brusque, proud; speaks in grunts"
	in.Present[0] = in.Speaker
	msgs := Build(in).Messages
	at := -1
	for i, m := range msgs {
		if strings.Contains(m.Content, "Who Torvin is: the smith of Saltmarsh") {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("no anchor in:\n%s", joined(msgs))
	}
	a := msgs[at].Content
	for _, want := range []string{"Write Torvin as exactly this person", "drifted", "- Sera: A guild clerk."} {
		if !strings.Contains(a, want) {
			t.Errorf("anchor misses %q: %s", want, a)
		}
	}
	if strings.Contains(a, "- Torvin:") {
		t.Errorf("the speaker is listed among the others: %s", a)
	}
	// After the last history line, before the closing rules.
	hist := -1
	for i, m := range msgs {
		if strings.Contains(m.Content, "Please?") {
			hist = i
		}
	}
	if hist > at || !strings.Contains(msgs[len(msgs)-1].Content, "Reply as Torvin only") {
		t.Errorf("anchor at %d, history ends at %d:\n%s", at, hist, joined(msgs))
	}
	if !strings.Contains(joined(msgs), "About Torvin:\nTorvin is a greying smith") {
		t.Errorf("card not labelled:\n%s", joined(msgs))
	}
}

func TestAnchorForTheNarratorAndImpersonation(t *testing.T) {
	in := baseInput()
	in.Speaker, in.Narrating = Narrator(), true
	all := joined(Build(in).Messages)
	if !strings.Contains(all, "Who is who here") || !strings.Contains(all, "- Torvin: Torvin is a greying smith who distrusts Aria; brusque") {
		t.Errorf("narrator anchor:\n%s", all)
	}
	in = baseInput()
	in.Impersonate = true
	if all := joined(Build(in).Messages); strings.Contains(all, "Write Torvin as exactly") {
		t.Errorf("impersonation carries the anchor")
	}
}

func TestConsequencesFollowTheSpeakerAndPreset(t *testing.T) {
	in := baseInput()
	const reminder = "Answer from Torvin's own knowledge"
	all := joined(Build(in).Messages)
	if strings.Count(all, reminder) != 1 || strings.Index(all, reminder) < strings.Index(all, "Please?") {
		t.Fatalf("missing or misplaced decision guidance:\n%s", all)
	}
	in.Preset.Find(preset.MarkerCharAnchor).Enabled = false
	if got := joined(Build(in).Messages); strings.Count(got, reminder) != 1 {
		t.Fatalf("missing tracker fallback:\n%s", got)
	}
	in.Preset.Find(preset.MarkerTrackers).Enabled = false
	if strings.Contains(joined(Build(in).Messages), reminder) {
		t.Error("disabled preset blocks still contributed guidance")
	}
	in = baseInput()
	in.Impersonate = true
	if strings.Contains(joined(Build(in).Messages), "own knowledge") {
		t.Error("impersonation got the NPC's decision guidance")
	}
	in = baseInput()
	in.Speaker, in.Narrating = Narrator(), true
	if strings.Contains(joined(Build(in).Messages), "own knowledge") {
		t.Error("narrator got the NPC's decision guidance")
	}
}

func TestNormaliseAddsTheAnchorOnce(t *testing.T) {
	p := preset.Default()
	var kept []preset.Prompt
	for _, b := range p.Prompts {
		if b.Identifier != preset.MarkerCharAnchor {
			kept = append(kept, b)
		}
	}
	p.Prompts = kept
	n := p.Normalise()
	count, after := 0, false
	for i, b := range n.Prompts {
		if b.Identifier == preset.MarkerCharAnchor {
			count++
			after = i > 0 && n.Prompts[i-1].Identifier == preset.MarkerChatHistory
		}
	}
	if count != 1 || !after {
		t.Errorf("anchor count %d, right after history %v", count, after)
	}
	n.Find(preset.MarkerCharAnchor).Enabled = false
	if again := n.Normalise(); again.Find(preset.MarkerCharAnchor).Enabled {
		t.Errorf("a switched-off anchor came back on")
	}
}
