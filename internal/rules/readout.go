package rules

import (
	"strconv"
	"strings"
)

// Readout renders the arithmetic behind a roll:
//
//	2d6=8  +sword-training  +flanking  -exhausted  = 9 -> PARTIAL
//
// A tag system that silently resolves is not interesting: the player has to see which tags
// mattered. This uses slugs, so it is for prompts, logs and tests. The UI builds its own
// version from Result.Modifiers using Label, in the campaign's language.
func Readout(r Result) string {
	var b strings.Builder

	b.WriteString("2d6=")
	b.WriteString(strconv.Itoa(r.Outcome.Dice[0] + r.Outcome.Dice[1]))

	for _, m := range r.Modifiers {
		b.WriteString("  ")
		if m.Value >= 0 {
			b.WriteByte('+')
		} else {
			b.WriteByte('-')
		}
		b.WriteString(m.Slug)
		// A modifier worth more than one point is not obvious from its sign alone.
		if n := abs(m.Value); n != 1 {
			b.WriteByte('(')
			b.WriteString(strconv.Itoa(n))
			b.WriteByte(')')
		}
	}

	b.WriteString("  = ")
	b.WriteString(strconv.Itoa(r.Outcome.Total))
	b.WriteString(" -> ")
	b.WriteString(r.Outcome.Band.String())
	return b.String()
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
