package agents

import "strings"

// closeJSON terminates an object that was cut off mid-generation.
//
// The chronicler is the longest generation in the app, and the three proposal arrays sit at
// the END of its root rule. So a truncated answer has already emitted the title, the summary,
// every fact and every episode — and then loses all of them, because unterminated JSON does
// not parse. That is the worst failure this agent has: a scene that was extracted perfectly
// well and is discarded over a missing bracket.
//
// Deliberately dumb. It drops back to the last position where a complete value had just been
// written, then closes whatever was open AT THAT POSITION — not at the end of the input, which
// is the subtle part: `{"a":1,"b":[` opens a bracket after the last usable value, and closing
// the end-of-input stack would append a `]` the truncated text has no room for.
//
// It does not guess at missing values and it does not repair malformed JSON — a model that
// produced nonsense produces nonsense with brackets on the end, and the unmarshal after this
// rejects it exactly as it would have.
//
// Returns the input unchanged when there is nothing to close, so the caller can tell no repair
// was attempted and report the original error rather than a misleading second one.
func closeJSON(text string) string {
	var stack []byte
	inString, escaped := false, false

	// The last index at which a complete value had just ended, with everything needed to
	// reconstruct the document as it stood there.
	cut := -1
	var cutStack []byte
	cutSep, cutColon, cutString := -1, false, false

	// Where the innermost container or list separator last opened, and whether a colon has
	// been seen since. Together they say whether a trailing string is a key or a value.
	sep, colon := -1, false

	mark := func(i int, afterString bool) {
		cut = i + 1
		cutStack = append(cutStack[:0], stack...)
		cutSep, cutColon, cutString = sep, colon, afterString
	}

	for i := 0; i < len(text); i++ {
		ch := text[i]
		switch {
		case escaped:
			escaped = false
		case inString && ch == '\\':
			escaped = true
		case ch == '"':
			inString = !inString
			if !inString {
				mark(i, true)
			}
		case inString:
			// Nothing inside a string is structural.
		case ch == '{', ch == '[':
			stack = append(stack, ch)
			sep, colon = i, false
		case ch == '}', ch == ']':
			if len(stack) == 0 {
				return text // more closers than openers: not truncation, just broken
			}
			stack = stack[:len(stack)-1]
			mark(i, false)
		case ch == ',':
			sep, colon = i, false
		case ch == ':':
			colon = true
		case endsValue(text, i):
			mark(i, false)
		}
	}

	// Complete, or nothing usable to keep.
	if len(cutStack) == 0 || cut <= 0 {
		return text
	}

	out := text[:cut]
	// A key whose value never arrived — `…,"places"` or `…{"holder"` — has to go, or the
	// closers would produce `{"places":}`. It is a key rather than a value exactly when the
	// innermost container is an object and no colon has followed the last separator.
	if cutString && !cutColon && cutStack[len(cutStack)-1] == '{' && cutSep >= 0 {
		if text[cutSep] == ',' {
			out = text[:cutSep] // the comma goes with it
		} else {
			out = text[:cutSep+1] // the `{` stays: it is still open
		}
	}
	if out == "" {
		return text
	}

	var b strings.Builder
	b.WriteString(out)
	for i := len(cutStack) - 1; i >= 0; i-- {
		if cutStack[i] == '{' {
			b.WriteByte('}')
		} else {
			b.WriteByte(']')
		}
	}
	return b.String()
}

// endsValue reports whether text[:i+1] ends on a complete literal or number.
//
// Only a digit ends a number — `1.`, `1e` and `-` are all mid-number — and only the last byte
// of the whole word ends a literal. Accepting any tail byte would treat the `l` of a truncated
// `fal` as the end of a value and keep three characters that parse as nothing.
func endsValue(text string, i int) bool {
	if ch := text[i]; ch >= '0' && ch <= '9' {
		return true
	}
	done := text[:i+1]
	return strings.HasSuffix(done, "true") ||
		strings.HasSuffix(done, "false") ||
		strings.HasSuffix(done, "null")
}
