package memory

import (
	"fmt"
	"strings"
	"unicode"
)

// stopwords are left out of keyword queries: they match everything and mean nothing. English
// and Spanish, the app's two languages; a story in another language just gets noisier queries.
var stopwords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`
		the and for are but not you all any can had her was one our out has him his how its may new now
		old see two way who did get got let put say she too use that with have this will your from they
		know want been good much some time very when come here just like long make many more only over
		such take than them well were what into then there their about would could should which while
		where after before again also back down even ever really still these those through upon yes yeah
		okay said says asked tell told look looks looked going gonna want wants
		los las del una uno unos unas que por con para como mas pero sus les fue era muy sin sobre este
		esta esto eso esa ese entre cuando donde todo toda todos todas tiene tienes hay ser estar dijo`) {
		m[w] = true
	}
	return m
}()

// FTSQuery turns free text into an FTS5 query: the distinct meaningful words, each quoted (so
// nothing in them is read as query syntax), joined with OR so any match counts and bm25 ranks
// by how much matched. At most max words.
func FTSQuery(text string, max int) string {
	seen := map[string]bool{}
	var terms []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	}) {
		w = strings.Trim(w, "'")
		if len([]rune(w)) < 3 || stopwords[w] || seen[w] {
			continue
		}
		seen[w] = true
		terms = append(terms, `"`+w+`"`)
		if len(terms) == max {
			break
		}
	}
	return strings.Join(terms, " OR ")
}

// FTSQueryAt also looks for the place as a phrase in the keywords column.
// Characters often describe a place without actually saying its name.
func FTSQueryAt(text string, max int, place string) string {
	q := FTSQuery(text, max)
	if strings.TrimSpace(place) == "" {
		return q
	}
	if q != "" {
		q += " OR "
	}
	return q + `keywords:"` + strings.ReplaceAll(place, `"`, `""`) + `"`
}

// Item is an event as the prompt shows it.
type Item struct {
	ID   string
	Text string
	// When is the story time it happened, in words, or "".
	When string
	// Ago is how many messages back it ended.
	Ago int
}

// RenderRecall lists recalled events under a heading, within a token budget. It returns the
// block and how many items fitted.
func RenderRecall(heading string, items []Item, budget int, count func(string) int) (string, int) {
	return render(heading, items, budget, count, func(it Item) string {
		if it.When != "" {
			return "- [" + it.When + "] " + it.Text
		}
		return "- " + it.Text
	})
}

// RenderRecent lists recent events oldest first, each with how long ago it was. When the
// budget is short the oldest are dropped, not the newest.
func RenderRecent(heading string, items []Item, budget int, count func(string) int) (string, int) {
	line := func(it Item) string {
		return fmt.Sprintf("- (%s) %s", agoLabel(it.Ago), it.Text)
	}
	used := count(heading) + 1
	start := len(items)
	for i := len(items) - 1; i >= 0; i-- {
		n := count(line(items[i])) + 1
		if used+n > budget {
			break
		}
		used += n
		start = i
	}
	kept := items[start:]
	if len(kept) == 0 {
		return "", 0
	}
	lines := make([]string, len(kept))
	for i, it := range kept {
		lines[i] = line(it)
	}
	return heading + "\n" + strings.Join(lines, "\n"), len(kept)
}

// RenderChapters lists scene summaries oldest first, each with its time and place. When the
// budget is short the oldest are dropped, not the newest. It returns the block and how many
// (of the latest) fitted.
func RenderChapters(heading string, items []Item, budget int, count func(string) int) (string, int) {
	line := func(it Item) string {
		if it.When != "" {
			return "- [" + it.When + "] " + it.Text
		}
		return "- " + it.Text
	}
	used := count(heading) + 1
	start := len(items)
	for i := len(items) - 1; i >= 0; i-- {
		n := count(line(items[i])) + 1
		if used+n > budget {
			break
		}
		used += n
		start = i
	}
	kept := items[start:]
	if len(kept) == 0 {
		return "", 0
	}
	lines := make([]string, len(kept))
	for i, it := range kept {
		lines[i] = line(it)
	}
	return heading + "\n" + strings.Join(lines, "\n"), len(kept)
}

func render(heading string, items []Item, budget int, count func(string) int, line func(Item) string) (string, int) {
	used := count(heading) + 1
	var lines []string
	for _, it := range items {
		l := line(it)
		n := count(l) + 1
		if used+n > budget {
			break
		}
		used += n
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		return "", 0
	}
	return heading + "\n" + strings.Join(lines, "\n"), len(lines)
}

func agoLabel(n int) string {
	switch {
	case n <= 1:
		return "just now"
	default:
		return fmt.Sprintf("%d messages ago", n)
	}
}
