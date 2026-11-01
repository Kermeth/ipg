package prompt

import (
	"regexp"
	"strings"
)

// Cutoff reports where a reply starts speaking for somebody else: the index of the first line
// that begins with "Name:" for one of others, or -1. Used while streaming, so a reply that
// slips into writing the player's lines is stopped at the line break before them.
func Cutoff(text string, others []string) int {
	if len(others) == 0 {
		return -1
	}
	re := linePrefix(others)
	if loc := re.FindStringIndex(text); loc != nil {
		return loc[0]
	}
	return -1
}

// CleanReply tidies a finished reply: drops a leading "Speaker:" the model added to its own
// line, cuts anything written for someone else, and trims.
func CleanReply(text, speaker string, others []string) string {
	t := strings.TrimLeft(text, " \t\r\n")
	if speaker != "" {
		lower := strings.ToLower(t)
		for _, p := range []string{strings.ToLower(speaker) + ":", "**" + strings.ToLower(speaker) + ":**"} {
			if strings.HasPrefix(lower, p) {
				t = t[len(p):]
				break
			}
		}
	}
	if i := Cutoff(t, others); i >= 0 {
		t = t[:i]
	}
	return strings.TrimSpace(t)
}

// linePrefix matches a line that starts with one of the names and a colon, allowing markdown
// bold around the name.
func linePrefix(names []string) *regexp.Regexp {
	quoted := make([]string, 0, len(names))
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			quoted = append(quoted, regexp.QuoteMeta(n))
		}
	}
	return regexp.MustCompile(`(?mi)(?:^|\n)[ \t]*\**(?:` + strings.Join(quoted, "|") + `)\**:`)
}
