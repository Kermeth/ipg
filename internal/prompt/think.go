package prompt

import (
	"strings"
)

// Reasoning models write their thinking inside tags before the reply. It is not part of the
// story: it is kept out of the transcript text and out of later prompts, and shown collapsed.
var thinkTags = []string{"think", "thinking", "reasoning"}

// SplitThink separates a finished generation into its reasoning and its reply. It handles a
// reply whose opening tag was supplied by the chat template (only "</think>" appears), and an
// unterminated block (all of it is reasoning).
func SplitThink(text string) (reasoning, reply string) {
	lower := strings.ToLower(text)
	for _, tag := range thinkTags {
		open, close := "<"+tag+">", "</"+tag+">"
		start := strings.Index(lower, open)
		end := strings.Index(lower, close)
		switch {
		case start >= 0 && end > start:
			reasoning = strings.TrimSpace(text[start+len(open) : end])
			reply = text[:start] + text[end+len(close):]
			return reasoning, strings.TrimSpace(reply)
		case start >= 0:
			return strings.TrimSpace(text[start+len(open):]), strings.TrimSpace(text[:start])
		case end >= 0:
			return strings.TrimSpace(text[:end]), strings.TrimSpace(text[end+len(close):])
		}
	}
	return "", text
}

// ThinkFilter splits a stream into reply and reasoning as chunks arrive, so the transcript never
// shows the thinking. A tag split across two chunks is held back until it is complete.
type ThinkFilter struct {
	in      bool
	pending string
	closer  string
}

// Feed takes one chunk and returns the parts that are reply text and reasoning text.
func (f *ThinkFilter) Feed(chunk string) (reply, reasoning string) {
	s := f.pending + chunk
	f.pending = ""
	var r, t strings.Builder
	for s != "" {
		if f.in {
			i := strings.Index(strings.ToLower(s), f.closer)
			if i < 0 {
				keep := partialSuffix(s, f.closer)
				t.WriteString(s[:len(s)-keep])
				f.pending = s[len(s)-keep:]
				break
			}
			t.WriteString(s[:i])
			s = s[i+len(f.closer):]
			f.in = false
			continue
		}
		at, tag := -1, ""
		lower := strings.ToLower(s)
		for _, name := range thinkTags {
			if i := strings.Index(lower, "<"+name+">"); i >= 0 && (at < 0 || i < at) {
				at, tag = i, name
			}
		}
		if at < 0 {
			keep := 0
			for _, name := range thinkTags {
				keep = max(keep, partialSuffix(s, "<"+name+">"))
			}
			r.WriteString(s[:len(s)-keep])
			f.pending = s[len(s)-keep:]
			break
		}
		r.WriteString(s[:at])
		s = s[at+len(tag)+2:]
		f.in = true
		f.closer = "</" + tag + ">"
	}
	return r.String(), t.String()
}

// Flush returns whatever was held back at the end of the stream.
func (f *ThinkFilter) Flush() (reply, reasoning string) {
	p := f.pending
	f.pending = ""
	if f.in {
		return "", p
	}
	return p, ""
}

// partialSuffix is the length of the longest suffix of s that is a proper prefix of tag,
// compared case-insensitively.
func partialSuffix(s, tag string) int {
	ls := strings.ToLower(s)
	for n := min(len(tag)-1, len(ls)); n > 0; n-- {
		if strings.HasPrefix(tag, ls[len(ls)-n:]) {
			return n
		}
	}
	return 0
}
