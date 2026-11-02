// Package lore is world info: entries that enter the prompt when the story mentions them.
// Activation follows SillyTavern's keyword rules (primary keys, secondary keys with a logic,
// whole words, case, regex keys, constant entries, an insertion order and a token budget),
// plus optional activation by meaning that the caller decides with embeddings. Pure.
package lore

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Secondary-key logics.
const (
	AndAny = "and_any" // a primary key and any secondary key (or no secondary keys)
	AndAll = "and_all" // a primary key and every secondary key
	NotAny = "not_any" // a primary key and no secondary key
	NotAll = "not_all" // a primary key and not every secondary key
)

// Positions: the world-info markers before and after the character card.
const (
	Before = "before"
	After  = "after"
)

// Entry is one world-info entry.
type Entry struct {
	ID            string
	Title         string
	Keys          []string
	SecondaryKeys []string
	Logic         string
	Content       string
	Constant      bool
	Position      string
	Order         int
	CaseSensitive bool
	WholeWords    bool
}

// Reasons an entry activated.
const (
	ReasonConstant = "constant"
	ReasonKey      = "key"
	ReasonMeaning  = "meaning"
)

// Hit is an activated entry.
type Hit struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
	// Key is the primary key that matched, for ReasonKey.
	Key    string `json:"key"`
	Tokens int    `json:"tokens"`
	// Dropped is true when the entry activated but did not fit the budget.
	Dropped bool `json:"dropped"`
}

// Result is what a book adds to the prompt.
type Result struct {
	Before string
	After  string
	Hits   []Hit
}

// Activate decides which entries of one book enter the prompt. scan is the text searched for
// keys (the latest messages); byMeaning holds entries already activated by embedding
// similarity. Constant entries go first, then the highest insertion order, until the budget is
// spent; the survivors are written in ascending order, as SillyTavern does.
func Activate(entries []Entry, scan string, byMeaning map[string]bool, budget int, count func(string) int) Result {
	type picked struct {
		e   Entry
		hit Hit
	}
	var active []picked
	for _, e := range entries {
		content := strings.TrimSpace(e.Content)
		if content == "" {
			continue
		}
		h := Hit{ID: e.ID, Title: e.Title, Tokens: count(content) + 1}
		switch {
		case e.Constant:
			h.Reason = ReasonConstant
		default:
			if k, ok := Matches(e, scan); ok {
				h.Reason, h.Key = ReasonKey, k
			} else if byMeaning[e.ID] {
				h.Reason = ReasonMeaning
			} else {
				continue
			}
		}
		active = append(active, picked{e, h})
	}
	sort.SliceStable(active, func(i, j int) bool {
		a, b := active[i], active[j]
		if a.e.Constant != b.e.Constant {
			return a.e.Constant
		}
		return a.e.Order > b.e.Order
	})
	used := 0
	var kept []picked
	var res Result
	for _, p := range active {
		if used+p.hit.Tokens > budget {
			p.hit.Dropped = true
			res.Hits = append(res.Hits, p.hit)
			continue
		}
		used += p.hit.Tokens
		kept = append(kept, p)
		res.Hits = append(res.Hits, p.hit)
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].e.Order < kept[j].e.Order })
	var before, after []string
	for _, p := range kept {
		if p.e.Position == After {
			after = append(after, strings.TrimSpace(p.e.Content))
		} else {
			before = append(before, strings.TrimSpace(p.e.Content))
		}
	}
	res.Before, res.After = strings.Join(before, "\n\n"), strings.Join(after, "\n\n")
	return res
}

// Matches reports whether an entry's keys activate it in text, and which primary key did.
func Matches(e Entry, text string) (string, bool) {
	var hit string
	for _, k := range e.Keys {
		if found(k, text, e.CaseSensitive, e.WholeWords) {
			hit = k
			break
		}
	}
	if hit == "" {
		return "", false
	}
	if len(e.SecondaryKeys) == 0 {
		return hit, true
	}
	n := 0
	for _, k := range e.SecondaryKeys {
		if found(k, text, e.CaseSensitive, e.WholeWords) {
			n++
		}
	}
	all := n == len(e.SecondaryKeys)
	switch e.Logic {
	case AndAll:
		return hit, all
	case NotAny:
		return hit, n == 0
	case NotAll:
		return hit, !all
	}
	return hit, n > 0
}

// found looks for one key. A key written /pattern/flags is a regular expression (flag i makes
// it case-insensitive); otherwise it is literal text, matched at word boundaries when whole is
// set. Boundaries are Unicode letters and digits, so "año" is a word and "Ana" does not match
// inside "Mariana".
func found(key, text string, caseSensitive, whole bool) bool {
	key = strings.TrimSpace(key)
	if key == "" {
		return false
	}
	if re := regexKey(key); re != nil {
		return re.MatchString(text)
	}
	if !caseSensitive {
		key, text = strings.ToLower(key), strings.ToLower(text)
	}
	for from := 0; ; {
		i := strings.Index(text[from:], key)
		if i < 0 {
			return false
		}
		start := from + i
		end := start + len(key)
		if !whole || boundary(text, start, end) {
			return true
		}
		_, size := utf8.DecodeRuneInString(text[start:])
		from = start + size
	}
}

func boundary(text string, start, end int) bool {
	if start > 0 {
		r, _ := utf8.DecodeLastRuneInString(text[:start])
		if isWord(r) {
			return false
		}
	}
	if end < len(text) {
		r, _ := utf8.DecodeRuneInString(text[end:])
		if isWord(r) {
			return false
		}
	}
	return true
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

var regexForm = regexp.MustCompile(`^/(.+)/([a-z]*)$`)

// regexKey compiles a /pattern/flags key, or returns nil for a plain key or a bad pattern.
func regexKey(key string) *regexp.Regexp {
	m := regexForm.FindStringSubmatch(key)
	if m == nil {
		return nil
	}
	pat := m[1]
	if strings.Contains(m[2], "i") {
		pat = "(?i)" + pat
	}
	if strings.Contains(m[2], "s") {
		pat = "(?s)" + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return nil
	}
	return re
}
