package agents

import (
	"strings"
	"testing"
)

// The hoisted form and the original must answer identically, or the optimisation is a
// behaviour change wearing a performance change's clothes.
//
// This is the seam pacing_test.go and attribution_test.go exist for, one layer down: presence.go
// asks the question and walkon.go answers it, and each package's own tests are right about its
// own half. The pairs below are the boundary cases Mentions documents — a name inside a longer
// word, a name against punctuation, a possessive, an article, case, and a name that is a prefix
// of another.
func TestHaystackAgreesWithMentions(t *testing.T) {
	texts := []string{
		"",
		"The taproom has emptied out.",
		"Kes stands by the door.",
		"Kessler stands by the door.",
		`"Kes," he says, not looking up.`,
		"Kes's hand closes on the hilt.",
		"the warden will not hear of it",
		"KES SHOUTS ACROSS THE YARD",
		"Sera Vane crosses the room; Vane does not look back.",
		"nobody here is called that at all",
		"a kescher is a kind of blade, not a person",
	}
	names := []string{"Kes", "Kessler", "The Warden", "Warden", "Sera Vane", "Vane", "Sera", "", "  "}

	for _, text := range texts {
		h := NewHaystack(text)
		for _, name := range names {
			if got, want := h.Mentions(name), Mentions(text, name); got != want {
				t.Errorf("Haystack.Mentions(%q) = %v, Mentions(%q, %q) = %v", name, got, text, name, want)
			}
			if got, want := h.MentionsPerson(name), MentionsPerson(text, name); got != want {
				t.Errorf("Haystack.MentionsPerson(%q) = %v, MentionsPerson = %v", name, got, want)
			}
		}
	}
}

// The shape presentAmong actually runs: one passage asked about a whole cast. The old code
// lowercased and re-runified the passage once per name and allocated a string at every
// character position; this is what that cost, and what it costs now.
//
//	go test ./internal/agents/ -run XXX -bench Mentions -benchmem
func BenchmarkMentionsAcrossACast(b *testing.B) {
	turn := strings.Repeat("The gate drags on wet grit and the tallow smoke hangs low over the yard, "+
		"thick enough to taste, while the vats along the north wall go on steaming. ", 3)
	cast := []string{"Bran", "Sera Vane", "Orwin", "The Warden", "Kessler", "Torvin", "Bram"}

	b.Run("per-call", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for _, name := range cast {
				Mentions(turn, name)
			}
		}
	})
	b.Run("hoisted", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			h := NewHaystack(turn)
			for _, name := range cast {
				h.Mentions(name)
			}
		}
	})
}
