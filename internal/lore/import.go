package lore

import (
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
)

// Imported is a lorebook read from SillyTavern JSON, with what could not come across.
type Imported struct {
	Name      string
	ScanDepth int
	Budget    int
	Entries   []ImportedEntry
	Warnings  []Warning
}

// ImportedEntry is an entry with the fields the app stores.
type ImportedEntry struct {
	Entry
	Enabled  bool
	Semantic bool
}

// Warning codes, translated by the frontend.
const (
	WarnPositions   = "lorePositions"   // positions other than before/after the card, placed after
	WarnProbability = "loreProbability" // entries that fired by chance; they now always fire
	WarnRecursion   = "loreRecursion"   // recursive scanning is not done
	WarnSkipped     = "loreSkipped"     // entries with no content
)

// Warning is one thing an import could not carry over, with how many entries it touched.
type Warning struct {
	Code  string `json:"code"`
	Count int    `json:"count"`
}

// ErrNotALorebook means the JSON holds no entries in either format.
var ErrNotALorebook = errors.New("not a lorebook")

// A SillyTavern World Info file: entries is an object keyed by uid.
type wiEntry struct {
	Key             []string `json:"key"`
	KeySecondary    []string `json:"keysecondary"`
	Comment         string   `json:"comment"`
	Content         string   `json:"content"`
	Constant        bool     `json:"constant"`
	Selective       *bool    `json:"selective"`
	SelectiveLogic  int      `json:"selectiveLogic"`
	Order           *int     `json:"order"`
	Position        int      `json:"position"`
	Disable         bool     `json:"disable"`
	CaseSensitive   *bool    `json:"caseSensitive"`
	MatchWholeWords *bool    `json:"matchWholeWords"`
	Vectorized      bool     `json:"vectorized"`
	UseProbability  bool     `json:"useProbability"`
	Probability     *int     `json:"probability"`
	ExcludeRecurse  bool     `json:"excludeRecursion"`
	PreventRecurse  bool     `json:"preventRecursion"`
	UID             *int     `json:"uid"`
}

// A character card's embedded book (V2 character_book): entries is an array.
type cardEntry struct {
	Keys           []string `json:"keys"`
	SecondaryKeys  []string `json:"secondary_keys"`
	Content        string   `json:"content"`
	Enabled        *bool    `json:"enabled"`
	InsertionOrder int      `json:"insertion_order"`
	CaseSensitive  *bool    `json:"case_sensitive"`
	Constant       bool     `json:"constant"`
	Selective      bool     `json:"selective"`
	Position       string   `json:"position"`
	Name           string   `json:"name"`
	Comment        string   `json:"comment"`
	Extensions     struct {
		SelectiveLogic  *int  `json:"selectiveLogic"`
		Position        *int  `json:"position"`
		MatchWholeWords *bool `json:"match_whole_words"`
		Vectorized      bool  `json:"vectorized"`
		UseProbability  bool  `json:"useProbability"`
		Probability     *int  `json:"probability"`
	} `json:"extensions"`
}

// Parse reads SillyTavern World Info JSON or a card's character_book. fallbackName names the
// book when the file does not.
func Parse(data []byte, fallbackName string) (Imported, error) {
	var head struct {
		Name       string          `json:"name"`
		ScanDepth  int             `json:"scan_depth"`
		TokenBudge int             `json:"token_budget"`
		Entries    json.RawMessage `json:"entries"`
	}
	if err := json.Unmarshal(data, &head); err != nil || len(head.Entries) == 0 {
		return Imported{}, ErrNotALorebook
	}
	out := Imported{Name: strings.TrimSpace(head.Name), ScanDepth: head.ScanDepth, Budget: head.TokenBudge}
	if out.Name == "" {
		out.Name = fallbackName
	}
	warn := map[string]int{}

	if strings.HasPrefix(strings.TrimSpace(string(head.Entries)), "[") {
		var list []cardEntry
		if err := json.Unmarshal(head.Entries, &list); err != nil {
			return Imported{}, ErrNotALorebook
		}
		for i, c := range list {
			e := ImportedEntry{Enabled: c.Enabled == nil || *c.Enabled, Semantic: c.Extensions.Vectorized}
			e.Title = firstNonEmpty(c.Comment, c.Name)
			e.Keys, e.SecondaryKeys = clean(c.Keys), nil
			if c.Selective {
				e.SecondaryKeys = clean(c.SecondaryKeys)
			}
			e.Logic = logicOf(c.Extensions.SelectiveLogic)
			e.Content = strings.TrimSpace(c.Content)
			e.Constant = c.Constant
			e.Order = c.InsertionOrder
			if e.Order == 0 {
				e.Order = 100 + i
			}
			e.CaseSensitive = c.CaseSensitive != nil && *c.CaseSensitive
			e.WholeWords = c.Extensions.MatchWholeWords == nil || *c.Extensions.MatchWholeWords
			e.Position = Before
			switch {
			case c.Extensions.Position != nil:
				e.Position = positionOf(*c.Extensions.Position, warn)
			case c.Position == "after_char":
				e.Position = After
			}
			if c.Extensions.UseProbability && c.Extensions.Probability != nil && *c.Extensions.Probability < 100 {
				warn[WarnProbability]++
			}
			if e.Content == "" {
				warn[WarnSkipped]++
				continue
			}
			out.Entries = append(out.Entries, e)
		}
	} else {
		var byUID map[string]wiEntry
		if err := json.Unmarshal(head.Entries, &byUID); err != nil {
			return Imported{}, ErrNotALorebook
		}
		keys := make([]string, 0, len(byUID))
		for k := range byUID {
			keys = append(keys, k)
		}
		// Stable order: by uid number when they are numbers.
		sort.Slice(keys, func(i, j int) bool {
			a, ea := strconv.Atoi(keys[i])
			b, eb := strconv.Atoi(keys[j])
			if ea == nil && eb == nil {
				return a < b
			}
			return keys[i] < keys[j]
		})
		recursion := false
		for i, k := range keys {
			w := byUID[k]
			e := ImportedEntry{Enabled: !w.Disable, Semantic: w.Vectorized}
			e.Title = w.Comment
			e.Keys = clean(w.Key)
			if w.Selective == nil || *w.Selective {
				e.SecondaryKeys = clean(w.KeySecondary)
			}
			sl := w.SelectiveLogic
			e.Logic = logicOf(&sl)
			e.Content = strings.TrimSpace(w.Content)
			e.Constant = w.Constant
			e.Order = 100 + i
			if w.Order != nil {
				e.Order = *w.Order
			}
			e.CaseSensitive = w.CaseSensitive != nil && *w.CaseSensitive
			e.WholeWords = w.MatchWholeWords == nil || *w.MatchWholeWords
			e.Position = positionOf(w.Position, warn)
			if w.UseProbability && w.Probability != nil && *w.Probability < 100 {
				warn[WarnProbability]++
			}
			recursion = recursion || w.ExcludeRecurse || w.PreventRecurse
			if e.Content == "" {
				warn[WarnSkipped]++
				continue
			}
			out.Entries = append(out.Entries, e)
		}
		if recursion {
			warn[WarnRecursion]++
		}
	}
	if len(out.Entries) == 0 && warn[WarnSkipped] == 0 {
		return Imported{}, ErrNotALorebook
	}
	for _, code := range []string{WarnPositions, WarnProbability, WarnRecursion, WarnSkipped} {
		if n := warn[code]; n > 0 {
			out.Warnings = append(out.Warnings, Warning{Code: code, Count: n})
		}
	}
	return out, nil
}

// positionOf maps SillyTavern's numeric positions: 0 before the card, 1 after it, anything else
// (author's note, example messages, at depth) after, with a warning.
func positionOf(p int, warn map[string]int) string {
	switch p {
	case 0:
		return Before
	case 1:
		return After
	}
	warn[WarnPositions]++
	return After
}

func logicOf(p *int) string {
	if p == nil {
		return AndAny
	}
	switch *p {
	case 1:
		return NotAll
	case 2:
		return NotAny
	case 3:
		return AndAll
	}
	return AndAny
}

func clean(keys []string) []string {
	out := []string{}
	for _, k := range keys {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}
