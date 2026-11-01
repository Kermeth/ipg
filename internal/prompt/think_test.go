package prompt

import (
	"strings"
	"testing"

	"ipg/internal/llm"
)

func TestSplitThink(t *testing.T) {
	for _, c := range []struct{ in, reasoning, reply string }{
		{"<think>plan it</think>\n\nShe nods.", "plan it", "She nods."},
		{"<THINKING>x</THINKING>Reply", "x", "Reply"},
		{"plan only</think>She nods.", "plan only", "She nods."},
		{"<think>cut off mid thought", "cut off mid thought", ""},
		{"No thinking here.", "", "No thinking here."},
	} {
		r, rep := SplitThink(c.in)
		if r != c.reasoning || rep != c.reply {
			t.Errorf("SplitThink(%q) = %q, %q", c.in, r, rep)
		}
	}
}

// Whatever the chunking, the filter must give the same split as the finished text, and never
// leak a tag.
func TestThinkFilterAcrossChunks(t *testing.T) {
	full := "<think>weigh the guard's mood</think>*She steps closer.* \"Well?\""
	for size := 1; size <= len(full); size++ {
		var f ThinkFilter
		var reply, reasoning strings.Builder
		for i := 0; i < len(full); i += size {
			r, th := f.Feed(full[i:min(i+size, len(full))])
			reply.WriteString(r)
			reasoning.WriteString(th)
		}
		r, th := f.Flush()
		reply.WriteString(r)
		reasoning.WriteString(th)
		if reply.String() != `*She steps closer.* "Well?"` || reasoning.String() != "weigh the guard's mood" {
			t.Fatalf("chunk %d: reply=%q reasoning=%q", size, reply.String(), reasoning.String())
		}
	}
	// A '<' that is not a tag comes through once the stream ends.
	var f ThinkFilter
	r, _ := f.Feed("a <")
	r2, _ := f.Flush()
	if r+r2 != "a <" {
		t.Errorf("lost a stray '<': %q", r+r2)
	}
}

func TestBuilderNewMacrosTrackersNudgeAndImpersonate(t *testing.T) {
	in := baseInput()
	in.Preset.Prompts[0].Content = "{{// hidden note}}Card: {{description}} | {{trim}}\n\n  Others: {{notChar}} | All: {{group}}"
	in.Trackers = "Time: Day 2, dusk."
	in.Nudge = "[Continue {{char}}'s reply.]"
	out := Build(in)
	all := joined(out.Messages)
	for _, want := range []string{
		"Card: Torvin is a greying smith who distrusts Aria. |Others: Aria, Sera | All: Aria, Torvin, Sera",
		"Time: Day 2, dusk.",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if strings.Contains(all, "hidden note") {
		t.Error("comment macro leaked")
	}
	last := out.Messages[len(out.Messages)-1]
	if !strings.HasSuffix(last.Content, "[Continue Torvin's reply.]") {
		t.Errorf("nudge not last: %q", last.Content)
	}

	in = baseInput()
	in.Impersonate = true
	in.Nudge = "[Write {{user}}'s next turn only.]"
	out = Build(in)
	all = joined(out.Messages)
	if strings.Contains(all, "Reply as Torvin only") {
		t.Error("the speaker's reminder survives impersonation")
	}
	if !strings.HasSuffix(out.Messages[len(out.Messages)-1].Content, "[Write Aria's next turn only.]") {
		t.Errorf("impersonation prompt not last:\n%s", all)
	}
	want := []string{"Torvin", "Sera", NarratorName}
	if strings.Join(out.Others, ",") != strings.Join(want, ",") {
		t.Errorf("impersonation others = %v", out.Others)
	}
	for _, b := range out.Blocks {
		if b.Tokens <= 0 || b.Identifier == "" {
			t.Errorf("bad block cost %+v", b)
		}
	}
	_ = llm.RoleSystem
}
