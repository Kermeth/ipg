package prompt

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// TrimIncomplete cuts a reply that hit the length limit back to its last whole sentence, so
// it never ends mid-phrase: Spanish takes more tokens per word than English, and a reply a
// little over the asked length ran out of tokens in the middle of a sentence. A line break
// ends a sentence too ("*She nods*" has no full stop). Marks the kept text left open
// (*narration*, "speech", “speech”, «speech») are closed. A reply with no whole sentence
// is kept as it is: something cut is better than nothing.
func TrimIncomplete(text string) string {
	t := strings.TrimRight(text, " \t\r\n")
	end := lastSentenceEnd(t)
	if end <= 0 || end >= len(t) {
		return t
	}
	kept := strings.TrimRight(t[:end], " \t\r\n")
	if kept == "" {
		return t
	}
	return kept + closeOpenMarks(kept)
}

// sentenceEnders end a sentence; closers may follow them and still belong to it.
const (
	sentenceEnders  = ".!?…"
	sentenceClosers = "\"”’»*)]_'"
)

// lastSentenceEnd is the byte offset just past the last sentence end in t, or past the text
// before its last line break; 0 when there is neither.
func lastSentenceEnd(t string) int {
	best := 0
	for i, r := range t {
		if r == '\n' {
			if strings.TrimSpace(t[:i]) != "" {
				best = i
			}
			continue
		}
		if !strings.ContainsRune(sentenceEnders, r) {
			continue
		}
		j := i + utf8.RuneLen(r)
		for j < len(t) {
			c, n := utf8.DecodeRuneInString(t[j:])
			if !strings.ContainsRune(sentenceEnders+sentenceClosers, c) {
				break
			}
			j += n
		}
		// "3.5" or "a.m." is no end: one is followed by a space or the end of the text.
		if j == len(t) {
			best = j
			continue
		}
		if c, _ := utf8.DecodeRuneInString(t[j:]); unicode.IsSpace(c) {
			best = j
		}
	}
	return best
}

// closeOpenMarks is what closes the marks left open at the end of s, innermost first.
func closeOpenMarks(s string) string {
	var open []rune
	top := func() rune {
		if len(open) == 0 {
			return 0
		}
		return open[len(open)-1]
	}
	for _, r := range s {
		switch r {
		case '*', '"':
			if top() == r {
				open = open[:len(open)-1]
			} else {
				open = append(open, r)
			}
		case '“', '«':
			open = append(open, r)
		case '”':
			if top() == '“' {
				open = open[:len(open)-1]
			}
		case '»':
			if top() == '«' {
				open = open[:len(open)-1]
			}
		}
	}
	var b strings.Builder
	for i := len(open) - 1; i >= 0; i-- {
		switch open[i] {
		case '“':
			b.WriteRune('”')
		case '«':
			b.WriteRune('»')
		default:
			b.WriteRune(open[i])
		}
	}
	return b.String()
}
