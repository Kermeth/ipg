package app

import (
	"context"
	"os"
	"strings"
	"unicode"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/apperr"
)

// searchLimit is how many lines a search returns; aroundMatch how many characters of the line
// show on each side of the match.
const (
	searchLimit = 100
	aroundMatch = 70
)

// SearchHit is a line of the story a search found, cut around its first match.
type SearchHit struct {
	MessageID string `json:"messageId"`
	SceneID   string `json:"sceneId"`
	Idx       int    `json:"idx"`
	Role      string `json:"role"`
	Speaker   string `json:"speaker"`
	Before    string `json:"before"`
	Match     string `json:"match"`
	After     string `json:"after"`
}

// SearchResult is what a search found, newest first.
type SearchResult struct {
	Hits []SearchHit `json:"hits"`
	More bool        `json:"more"`
}

// Search finds the lines of a world's story, in every scene, that hold all the words of
// query, whatever their accents and capitals.
func (s *ChatService) Search(ctx context.Context, worldID, query string) (SearchResult, error) {
	var words [][]rune
	for _, w := range strings.Fields(query) {
		words = append(words, fold(w))
	}
	if len(words) == 0 {
		return SearchResult{}, nil
	}
	found, more, err := s.st.SearchMessages(ctx, worldID, searchLimit, func(text string) bool {
		t := fold(text)
		for _, w := range words {
			if indexRunes(t, w) < 0 {
				return false
			}
		}
		return true
	})
	if err != nil {
		return SearchResult{}, codedStorageErr(err)
	}
	out := SearchResult{Hits: make([]SearchHit, 0, len(found)), More: more}
	for _, m := range found {
		h := SearchHit{MessageID: m.ID, SceneID: m.SceneID, Idx: m.Idx, Role: m.Role, Speaker: m.SpeakerName}
		h.Before, h.Match, h.After = cutAround([]rune(m.Content), words)
		out.Hits = append(out.Hits, h)
	}
	return out, nil
}

// cutAround cuts a line around the first of its words to appear. Folding keeps one rune for
// one rune, so a place in the folded text is the same place in the line.
func cutAround(line []rune, words [][]rune) (before, match, after string) {
	t := fold(string(line))
	at, n := len(line), 0
	for _, w := range words {
		if i := indexRunes(t, w); i >= 0 && i < at {
			at, n = i, len(w)
		}
	}
	from, to := max(0, at-aroundMatch), min(len(line), at+n+aroundMatch)
	before, after = string(line[from:at]), string(line[at+n:to])
	if from > 0 {
		before = "…" + before
	}
	if to < len(line) {
		after += "…"
	}
	return before, string(line[at : at+n]), after
}

func indexRunes(text, word []rune) int {
	for i := 0; i+len(word) <= len(text); i++ {
		if string(text[i:i+len(word)]) == string(word) {
			return i
		}
	}
	return -1
}

var accents = func() map[rune]rune {
	m := map[rune]rune{'’': '\'', '‘': '\'', '“': '"', '”': '"'}
	for base, marked := range map[rune]string{
		'a': "áàâäãåā", 'e': "éèêëēę", 'i': "íìîïī", 'o': "óòôöõōø", 'u': "úùûüū",
		'c': "çćč", 'n': "ñńň", 's': "śšş", 'y': "ýÿ", 'z': "źżž",
	} {
		for _, r := range marked {
			m[r] = base
		}
	}
	return m
}()

// fold lowers text and drops the accents of Latin letters, one rune for one rune.
func fold(text string) []rune {
	out := []rune(text)
	for i, r := range out {
		r = unicode.ToLower(r)
		if b, ok := accents[r]; ok {
			r = b
		}
		out[i] = r
	}
	return out
}

// SaveStory asks where to save a story the screen has written out as text, and writes it. It
// returns the path, or "" when the user cancelled. The screen writes it because the headings
// are in the interface's language.
func (s *ChatService) SaveStory(ctx context.Context, worldID, text string) (string, error) {
	w, err := s.st.World(ctx, worldID)
	if err != nil {
		return "", codedStorageErr(err)
	}
	app := application.Get()
	if app == nil {
		return "", apperr.New(apperr.CodeInternal, "no app")
	}
	path, err := app.Dialog.SaveFile().
		SetFilename(fileSafe(w.Name)+".md").
		AddFilter("Markdown", "*.md").
		AddFilter("Text", "*.txt").
		PromptForSingleSelection()
	if err != nil || path == "" {
		return "", nil
	}
	if l := strings.ToLower(path); !strings.HasSuffix(l, ".md") && !strings.HasSuffix(l, ".txt") {
		path += ".md"
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return "", apperr.Wrap(apperr.CodeStorage, err)
	}
	return path, nil
}
