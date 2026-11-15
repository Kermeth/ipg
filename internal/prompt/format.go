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
//
// Spanish dialogue written with dashes is speech too (see dialogueLine): "—Hola —dijo
// Juan—. ¿Vienes?" keeps both spoken parts as speech and becomes "—Hola —*dijo Juan*—.
// ¿Vienes?", the dashes staying where Spanish puts them.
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
	l.scan(s, true, true)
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
// occur and only quotes are looked for. top is true for the whole reply only: a line opening
// with a dash is dialogue there, never inside a span or an aside.
func (l *lexer) scan(s []rune, markers, top bool) {
	i := 0
	for i < len(s) {
		ch := s[i]
		if top && isDash(ch) && lineStart(s, i) {
			end := i
			for end < len(s) && s[end] != '\n' {
				end++
			}
			l.dialogueLine(s[i:end])
			i = end
			continue
		}
		if markers && ch == '*' {
			openEnd := runEnd(s, i, '*')
			if c := asteriskClose(s, openEnd); c >= 0 {
				l.flush()
				l.scan(s[openEnd:c], false, false)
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

// isDash reports whether r opens dialogue in Spanish prose: the raya, the horizontal bar, or
// the en dash some models write for it.
func isDash(r rune) bool { return r == '—' || r == '―' || r == '–' }

// lineStart reports whether only spaces or tabs stand between the start of s's line and i.
func lineStart(s []rune, i int) bool {
	for j := i - 1; j >= 0; j-- {
		switch s[j] {
		case '\n':
			return true
		case ' ', '\t':
		default:
			return false
		}
	}
	return true
}

// asideOpen reports whether the dash at i opens a narrator's aside inside dialogue: a space
// before it and a word (or a marker) right after, as in "—Hola —dijo Juan". In a line written
// with spaced dashes ("– Vete – gruñe Odo –, ahora."), one space may stand between.
func asideOpen(s []rune, i int, spaced bool) bool {
	if !isDash(s[i]) || i == 0 || !unicode.IsSpace(s[i-1]) {
		return false
	}
	j := i + 1
	if spaced && j < len(s) && s[j] == ' ' {
		j++
	}
	return j < len(s) && (unicode.IsLetter(s[j]) || s[j] == '*')
}

// dialogueLine reads one line that opens with a dash, the way Spanish writes dialogue: speech
// runs from the dash to an aside ("—dijo Juan", a dash after a space), the aside is narration
// up to the next dash or the line's end, and whatever follows the closing dash and its
// punctuation is the same speaker talking again. An asterisk span inside the speech is an
// aside too. The dashes stay plain, outside the asterisks the aside gets.
func (l *lexer) dialogueLine(s []rune) {
	spaced := len(s) > 1 && s[1] == ' '
	i := 0
	for i < len(s) {
		j := i
		for j < len(s) {
			if j > i && asideOpen(s, j, spaced) {
				break
			}
			if s[j] == '*' && asteriskClose(s, runEnd(s, j, '*')) >= 0 {
				break
			}
			j++
		}
		k := j
		for k > i && unicode.IsSpace(s[k-1]) {
			k--
		}
		if hasWord(string(s[i:k])) {
			l.flush()
			l.items = append(l.items, proseItem{runSpeech, string(s[i:k])})
		} else {
			l.plain = append(l.plain, s[i:k]...)
		}
		l.plain = append(l.plain, s[k:j]...)
		if j >= len(s) {
			return
		}
		if s[j] == '*' {
			openEnd := runEnd(s, j, '*')
			c := asteriskClose(s, openEnd)
			l.flush()
			l.scan(s[openEnd:c], false, false)
			l.flush()
			i = runEnd(s, c, '*')
		} else {
			l.plain = append(l.plain, s[j])
			l.flush()
			end := j + 1
			for end < len(s) && !isDash(s[end]) {
				end++
			}
			l.scan(s[j+1:end], true, false)
			l.flush()
			i = end
			if i < len(s) {
				i++ // the closing dash
			}
			l.plain = append(l.plain, s[end:i]...)
		}
		// The aside's closing punctuation and the space before the speech goes on.
		for i < len(s) && (unicode.IsSpace(s[i]) || strings.ContainsRune(".,;:", s[i])) {
			l.plain = append(l.plain, s[i])
			i++
		}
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
