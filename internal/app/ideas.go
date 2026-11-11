package app

import (
	"context"
	"regexp"
	"sort"
	"strings"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Idea is somebody the world already implies: a person the story keeps mentioning, a place
// nobody lives at, or an open thread with nobody of the cast in it. Ideas cost no model call;
// the screen turns one into a draft or an idea to invent from.
type Idea struct {
	Kind string `json:"kind"` // person | place | thread
	Name string `json:"name"`
	Note string `json:"note"`
	// Person: the suggestion, how often the story brought them up, and the latest message.
	SuggestionID string `json:"suggestionId"`
	Mentions     int    `json:"mentions"`
	MessageID    string `json:"messageId"`
	// Place and thread: what they point at.
	PlaceID  string `json:"placeId"`
	ThreadID string `json:"threadId"`
}

// maxIdeas caps each kind of idea.
const maxIdeas = 8

// Ideas lists the people a world implies but has no card for, most mentioned first, then the
// places nobody lives at, then the open threads that name nobody of the cast.
func (s *CharacterService) Ideas(ctx context.Context, worldID string) ([]Idea, error) {
	cast, err := s.st.Characters(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	out := []Idea{}
	sugg, err := s.st.Suggestions(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	var people []Idea
	for _, g := range sugg {
		if g.Kind == "person" && !inCast(g.Name, cast) {
			people = append(people, Idea{Kind: "person", Name: g.Name, Note: g.Note, SuggestionID: g.ID, Mentions: g.Mentions, MessageID: g.MessageID})
		}
	}
	sort.SliceStable(people, func(i, j int) bool { return people[i].Mentions > people[j].Mentions })
	out = append(out, people[:min(len(people), maxIdeas)]...)

	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	lived := map[string]bool{}
	for _, c := range cast {
		if !c.IsPlayer && c.LocationID != "" {
			lived[c.LocationID] = true
		}
	}
	n := 0
	for _, l := range locs {
		if !lived[l.ID] && n < maxIdeas {
			out = append(out, Idea{Kind: "place", Name: l.Name, Note: ideaNote(l.Description), PlaceID: l.ID})
			n++
		}
	}

	threads, err := s.st.Threads(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	n = 0
	for _, t := range threads {
		if t.Status == store.ThreadOpen && !namesAnyone(t.Text, cast) && n < maxIdeas {
			out = append(out, Idea{Kind: "thread", Name: t.Text, Note: t.Note, ThreadID: t.ID, PlaceID: t.LocationID})
			n++
		}
	}
	return out, nil
}

// inCast says somebody of that name has a card now (a suggestion made one before it was
// marked added, say).
func inCast(name string, cast []store.Character) bool {
	for _, c := range cast {
		if prompt.SameName(name, c.Name) {
			return true
		}
	}
	return false
}

// namesAnyone says a text names somebody of the cast (the player aside) by their first name,
// as a whole word.
func namesAnyone(text string, cast []store.Character) bool {
	for _, c := range cast {
		first := strings.Fields(c.Name)
		if c.IsPlayer || len(first) == 0 {
			continue
		}
		if regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(first[0]) + `\b`).MatchString(text) {
			return true
		}
	}
	return false
}

// ideaNote is the first line of a text, trimmed and cut short.
func ideaNote(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return clipRunes(s, 160)
}
