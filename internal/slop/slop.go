// Package slop finds the stock phrases a model keeps reusing, so the next generation can ban
// them. Small models loop phrases ("shivers down her spine", "a mix of"), and every repeat
// left in the history pulls the next one. Pure.
package slop

import (
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Limits on the repeat search.
const (
	// Window is how many of the latest replies are read.
	Window = 12
	// MinReplies is how many different replies must hold a phrase before it counts.
	MinReplies = 2
	// MinWords and MaxWords bound a phrase's length.
	MinWords = 3
	MaxWords = 6
	// MinContent is how many words of a phrase must not be stop words.
	MinContent = 2
	// MaxAuto caps how many phrases one search reports.
	MaxAuto = 24
)

// Defaults are stock phrases small models overuse in prose, seeded into the user's list.
var Defaults = []string{
	"shivers down her spine",
	"shivers down his spine",
	"shiver down her spine",
	"shiver down his spine",
	"sends shivers",
	"sent shivers",
	"ministrations",
	"a mix of",
	"a mixture of",
	"barely above a whisper",
	"eyes sparkling with mischief",
	"a mischievous glint",
	"maybe, just maybe",
	"the air thick with",
	"a testament to",
	"can't help but",
	"couldn't help but",
	"padded footsteps",
	"for what feels like an eternity",
	"little did",
	"her voice a low purr",
	"his voice a low growl",
	"a dance as old as time",
	"ruin you for anyone else",
	"the world narrows",
	"the world falls away",
	"something primal",
	"husky whisper",
}

// Repeat is one phrase found in more than one reply.
type Repeat struct {
	Phrase  string
	Replies int
}

// Repeats returns phrases that recur across the latest Window replies (oldest first), most
// repeated first. keep lists names (people, places, spots) a phrase must not contain: a
// character's name is no stock phrase. A word capitalised inside a sentence is taken for a
// proper noun and excluded too. Lines opening with "[" (roll lines) are skipped.
func Repeats(replies []string, keep []string) []Repeat {
	if len(replies) > Window {
		replies = replies[len(replies)-Window:]
	}
	names := map[string]bool{}
	for _, k := range keep {
		for _, w := range words(k) {
			names[strings.ToLower(w.text)] = true
		}
	}
	type seen struct {
		replies int
		last    int // index of the latest reply holding it
		surface string
		n       int
	}
	found := map[string]*seen{}
	for ri, r := range replies {
		inThis := map[string]bool{}
		for _, seg := range segments(r) {
			for i := range seg {
				for n := MinWords; n <= MaxWords && i+n <= len(seg); n++ {
					g := seg[i : i+n]
					if !usable(g, names) {
						continue
					}
					key := keyOf(g)
					if inThis[key] {
						continue
					}
					inThis[key] = true
					s := found[key]
					if s == nil {
						s = &seen{n: n}
						found[key] = s
					}
					s.replies++
					s.last = ri
					s.surface = surfaceOf(g)
				}
			}
		}
	}
	type cand struct {
		key string
		*seen
	}
	var cands []cand
	for k, s := range found {
		if s.replies >= MinReplies {
			cands = append(cands, cand{k, s})
		}
	}
	// Of two phrases where one holds the other, keep the longer unless the shorter recurs
	// more: then it also turns up on its own, and banning it covers the longer one.
	drop := map[string]bool{}
	for _, a := range cands {
		for _, b := range cands {
			if a.n <= b.n || !containsWords(a.key, b.key) {
				continue
			}
			if a.replies >= b.replies {
				drop[b.key] = true
			} else {
				drop[a.key] = true
			}
		}
	}
	var out []Repeat
	var order []cand
	for _, c := range cands {
		if !drop[c.key] {
			order = append(order, c)
		}
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if a.replies != b.replies {
			return a.replies > b.replies
		}
		if a.n != b.n {
			return a.n > b.n
		}
		if a.last != b.last {
			return a.last > b.last
		}
		return a.key < b.key
	})
	// One long repeated sentence yields a chain of overlapping phrases; the first of the chain
	// stands for the rest, since banning it breaks the sentence.
	var kept []cand
next:
	for _, c := range order {
		for _, k := range kept {
			if c.replies <= k.replies && overlap(k.key, c.key) >= MinWords {
				continue next
			}
		}
		kept = append(kept, c)
		out = append(out, Repeat{Phrase: c.surface, Replies: c.replies})
		if len(out) == MaxAuto {
			break
		}
	}
	return out
}

// word is one word of a reply, and whether a sentence starts with it.
type word struct {
	text  string
	start bool
}

// segments splits text into runs of words with no punctuation between them: a stock phrase
// never crosses a comma, a sentence or a quote.
func segments(text string) [][]word {
	var out [][]word
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "[") {
			continue
		}
		var cur []word
		start := true
		flush := func() {
			if len(cur) > 0 {
				out = append(out, cur)
			}
			cur = nil
		}
		rs := []rune(line)
		for i := 0; i < len(rs); {
			r := rs[i]
			switch {
			case isWordRune(r):
				j := i
				for j < len(rs) && (isWordRune(rs[j]) || (isJoiner(rs[j]) && j+1 < len(rs) && isWordRune(rs[j+1]))) {
					j++
				}
				cur = append(cur, word{text: string(rs[i:j]), start: start})
				start = false
				i = j
			case unicode.IsSpace(r):
				i++
			default:
				flush()
				if strings.ContainsRune(".!?…:;", r) {
					start = true
				}
				// An opening quote or asterisk starts a sentence of its own.
				if strings.ContainsRune("\"“«*(—", r) {
					start = true
				}
				i++
			}
		}
		flush()
	}
	return out
}

func words(text string) []word {
	var out []word
	for _, s := range segments(text) {
		out = append(out, s...)
	}
	return out
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// isJoiner joins two parts of one word: "don't", "half-lidded".
func isJoiner(r rune) bool { return r == '\'' || r == '’' || r == '-' }

// usable reports whether an n-gram may be a stock phrase.
func usable(g []word, names map[string]bool) bool {
	content := 0
	for _, w := range g {
		low := strings.ToLower(w.text)
		if names[low] || names[trimPossessive(low)] {
			return false
		}
		if !w.start && isCapitalised(w.text) && low != "i" {
			return false
		}
		if !stopWords[trimPossessive(low)] {
			content++
		}
	}
	return content >= MinContent
}

func trimPossessive(s string) string {
	for _, suf := range []string{"'s", "’s"} {
		if t, ok := strings.CutSuffix(s, suf); ok {
			return t
		}
	}
	return s
}

func isCapitalised(s string) bool {
	for _, r := range s {
		return unicode.IsUpper(r)
	}
	return false
}

func keyOf(g []word) string {
	parts := make([]string, len(g))
	for i, w := range g {
		parts[i] = strings.ToLower(strings.ReplaceAll(w.text, "’", "'"))
	}
	return strings.Join(parts, " ")
}

// surfaceOf is the phrase as written, but a capital that only starts a sentence is lowered:
// the phrase may turn up anywhere in one.
func surfaceOf(g []word) string {
	parts := make([]string, len(g))
	for i, w := range g {
		t := w.text
		if w.start && t != "I" && !strings.HasPrefix(t, "I'") && !strings.HasPrefix(t, "I’") {
			rs := []rune(t)
			rs[0] = unicode.ToLower(rs[0])
			t = string(rs)
		}
		parts[i] = t
	}
	return strings.Join(parts, " ")
}

// overlap is how many words one phrase's end shares with the other's start, either way round.
func overlap(a, b string) int {
	aw, bw := strings.Fields(a), strings.Fields(b)
	best := 0
	for _, p := range [][2][]string{{aw, bw}, {bw, aw}} {
		x, y := p[0], p[1]
		for n := min(len(x), len(y)); n > best; n-- {
			if slices.Equal(x[len(x)-n:], y[:n]) {
				best = n
				break
			}
		}
	}
	return best
}

// containsWords reports whether the phrase long holds short at word boundaries.
func containsWords(long, short string) bool {
	return strings.Contains(" "+long+" ", " "+short+" ")
}

// stopWords are function words in the languages the app is played in; a phrase made of them
// alone ("and then she") is grammar, not a stock phrase.
var stopWords = func() map[string]bool {
	m := map[string]bool{}
	for w := range strings.FieldsSeq(`
a an the and or but nor so yet if then than that this these those there here
of to in on at by for with from into onto over under up down out off about as
is are was were be been being am do does did done have has had having will would
shall should can could may might must not no never just only still even also too very
i me my mine you your yours he him his she her hers it its we us our they them their
what which who whom whose when where why how all any each every some such own same
one other another more most much many few again back now once while before after
again against between through during without within along across around
like
el la los las un una unos unas y o pero ni que de del a al en con por para sin sobre
es son era eran ser fue sido está están estaba estar ha han había haber
yo me mi mis tú te tu tus él lo le su sus ella nos nuestro vosotros os ellos ellas les se
qué cual cuál quien quién cuando cuándo donde dónde como cómo muy más menos ya aún
este esta estos estas ese esa esos esas aquel aquella esto eso
no sí también tan todo toda todos todas otro otra otros otras
`) {
		m[w] = true
	}
	return m
}()
