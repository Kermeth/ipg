package prompt

import "strings"

// How the arc reaches the story prompt: the speaker's lasting changes and want ride in the
// character anchor, after their core, so the anchor pulls them toward who they have become
// instead of back to their card; others get their latest few. Opinions sit with the bonds.
// Before the builder, the app keeps views of the player private and filters
// other characters' changes by the causes the speaker witnessed.

// MaxOthersLately is how many lasting changes the anchor shows for someone not speaking.
const MaxOthersLately = 2

// joinLately joins at most n lines, macro-expanded, with "; ".
func joinLately(lines []string, ex func(string) string, n int) string {
	var out []string
	for _, l := range lines {
		if l = strings.TrimRight(ex(l), " ."); l != "" && len(out) < n {
			out = append(out, l)
		}
	}
	return strings.Join(out, "; ")
}

// withLately adds "Lately: ..." to a core line, when there is something to add.
func withLately(core string, c Character, ex func(string) string, n int) string {
	if t := joinLately(c.Lately, ex, n); t != "" {
		return strings.TrimRight(core, ". ") + ". Lately: " + t
	}
	return core
}

// opinionLines are the speaker's opinions of the people present.
func (in Input) opinionLines(c Character, ex func(string) string) string {
	var lines []string
	for _, o := range c.Opinions {
		if in.isHere(o.Of) && !SameName(o.Of, c.Name) {
			lines = append(lines, "- "+o.Of+": "+ex(o.Text))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "What " + c.Name + " thinks of them now:\n" + strings.Join(lines, "\n")
}

// opinionsHere is a present person's opinions of the others here, for the cast list.
func (in Input) opinionsHere(c Character) string {
	ex := in.exFor(c)
	var parts []string
	for _, o := range c.Opinions {
		if in.isHere(o.Of) && !SameName(o.Of, c.Name) {
			parts = append(parts, "of "+o.Of+" now: "+ex(o.Text))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "(" + strings.Join(parts, "; ") + ")"
}

// isHere reports whether a name is someone present (the player is never an opinion's object).
func (in Input) isHere(name string) bool {
	for _, c := range in.Present {
		if SameName(name, c.Name) {
			return true
		}
	}
	return false
}
