package prompt

import (
	"strings"
	"unicode"
)

// FormatProse enforces the *narration* / "dialogue" convention on a finished reply: narration
// the model left outside both markers is wrapped in asterisks, one span per paragraph, and
// joined to an adjacent action on the same line rather than starting a second span. Small
// models drift into plain novel prose however the rule is worded, and every unformatted reply
// in the history pulls the next one further away, so Go applies the format the way it applies
// tracker deltas.
//
// It reads text exactly as the frontend's parseProse does (an asterisk run is one marker, a
// close needs something between, quotes may be curly and mixed, spans may cross lines), so
// what it leaves as action or speech renders as action or speech. A line opening with "["
// (a roll line, an out-of-character note) is left alone, and so is anything with no letter or
// digit in it (the comma between two quotes). Formatting formatted text changes nothing.
func FormatProse(text string) string {
	items := lexProse([]rune(text))
	// Two actions separated only by spaces on one line become one span.
	joins := func(i int) bool {
		return i+2 < len(items) && items[i].kind == runAction && items[i+1].kind == runPlain &&
			items[i+1].text != "" && strings.Trim(items[i+1].text, " \t") == "" && items[i+2].kind == runAction
	}
	var b strings.Builder
	for i := 0; i < len(items); i++ {
		if items[i].kind != runAction {
			b.WriteString(items[i].text)
			continue
		}
		b.WriteByte('*')
		b.WriteString(items[i].text)
		for joins(i) {
			b.WriteString(items[i+1].text)
			b.WriteString(items[i+2].text)
			i += 2
		}
		b.WriteByte('*')
	}
	return b.String()
}

type runKind int

const (
	runPlain runKind = iota
	runAction
	runSpeech
)

// proseItem is one run. Action text is without its asterisks; speech keeps its quotes.
type proseItem struct {
	kind runKind
	text string
}

var speechClose = map[rune][]rune{
	'"': {'"', '”'},
	'“': {'”', '"'},
	'‟': {'”', '"'},
	'«': {'»', '"'},
}

// lexProse splits text into runs the way parseProse does, then turns each plain line segment
// that holds words into an action, keeping the whitespace around it plain. Speech written
// inside an action span is lifted out of it: the span is scanned again for quotes, and the
// narration on either side becomes its own action.
func lexProse(s []rune) []proseItem {
	var l lexer
	l.scan(s, true)
	l.flush()
	return l.items
}

type lexer struct {
	items []proseItem
	plain []rune
}

func (l *lexer) flush() {
	if len(l.plain) > 0 {
		l.items = append(l.items, narrate(string(l.plain), len(l.items) == 0 || endsLine(l.items))...)
	}
	l.plain = nil
}

// scan reads s into runs. markers is false inside an action span, where an asterisk cannot
// occur and only quotes are looked for.
func (l *lexer) scan(s []rune, markers bool) {
	i := 0
	for i < len(s) {
		ch := s[i]
		if markers && ch == '*' {
			openEnd := runEnd(s, i, '*')
			if c := asteriskClose(s, openEnd); c >= 0 {
				l.flush()
				l.scan(s[openEnd:c], false)
				l.flush()
				i = runEnd(s, c, '*')
				continue
			}
			l.plain = append(l.plain, s[i:openEnd]...)
			i = openEnd
			continue
		}
		if closers, ok := speechClose[ch]; ok {
			if c := quoteClose(s, i+1, closers); c >= 0 {
				l.flush()
				l.items = append(l.items, proseItem{runSpeech, string(s[i : c+1])})
				i = c + 1
				continue
			}
		}
		l.plain = append(l.plain, ch)
		i++
	}
}

// endsLine reports whether the runs so far end at the start of a line.
func endsLine(items []proseItem) bool {
	last := items[len(items)-1].text
	return strings.HasSuffix(last, "\n")
}

// narrate turns a plain run into plain whitespace around action segments, one per line.
// atLineStart says whether the run's first line begins a line of the reply.
func narrate(text string, atLineStart bool) []proseItem {
	var out []proseItem
	lines := strings.SplitAfter(text, "\n")
	for n, line := range lines {
		body := strings.TrimSuffix(line, "\n")
		lead := body[:len(body)-len(strings.TrimLeft(body, " \t\r"))]
		core := strings.TrimSpace(body)
		trail := body[len(lead)+len(core):]
		startsLine := n > 0 || atLineStart
		// Unmatched asterisks are a marker the model opened and never closed.
		words := strings.TrimSpace(strings.ReplaceAll(core, "*", ""))
		if !hasWord(words) || (startsLine && strings.HasPrefix(core, "[")) {
			out = append(out, proseItem{runPlain, line})
			continue
		}
		if lead != "" {
			out = append(out, proseItem{runPlain, lead})
		}
		out = append(out, proseItem{runAction, words})
		if rest := trail + line[len(body):]; rest != "" {
			out = append(out, proseItem{runPlain, rest})
		}
	}
	return out
}

func hasWord(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func runEnd(s []rune, from int, ch rune) int {
	i := from
	for i < len(s) && s[i] == ch {
		i++
	}
	return i
}

// asteriskClose finds the asterisk closing one opened before from, or -1. An empty pair is
// not a close.
func asteriskClose(s []rune, from int) int {
	for i := from; i < len(s); i++ {
		if s[i] == '*' {
			if strings.TrimSpace(string(s[from:i])) == "" {
				return -1
			}
			return i
		}
	}
	return -1
}

// quoteClose finds the quote closing one opened before from, or -1. An empty quotation is
// not speech.
func quoteClose(s []rune, from int, closers []rune) int {
	for i := from; i < len(s); i++ {
		for _, c := range closers {
			if s[i] == c {
				if strings.TrimSpace(string(s[from:i])) == "" {
					return -1
				}
				return i
			}
		}
	}
	return -1
}
