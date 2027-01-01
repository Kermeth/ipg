package app

import (
	"context"
	"slices"
	"sort"
	"strings"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Idea is somebody the world already implies: a person the story keeps mentioning, a place
// nobody lives at, or an open thread with nobody of the cast in it. Ideas cost no model call;
// the screen turns one into a draft or an idea to invent from.
type Idea struct {
	Kind string `json:"kind"` // lore | person | place | thread
	Name string `json:"name"`
	Note string `json:"note"`
	// Person: the suggestion, how often the story brought them up (memory windows and
	// scenes), and the latest message. A person known only by a role has no Name: they are
	// Role at Place.
	SuggestionID string `json:"suggestionId"`
	Role         string `json:"role"`
	Place        string `json:"place"`
	Mentions     int    `json:"mentions"`
	Scenes       int    `json:"scenes"`
	MessageID    string `json:"messageId"`
	// Place and thread: what they point at.
	PlaceID  string `json:"placeId"`
	ThreadID string `json:"threadId"`
	// Lore: the entry a lorebook person is described in.
	LoreEntryID string `json:"loreEntryId"`
}

// maxIdeas caps each kind of idea.
const maxIdeas = 8

// Ideas lists the people a world implies but has no card for: those its lorebooks describe
// first, then those the story keeps mentioning, most mentioned first; then the places nobody
// lives at, then the open threads that name nobody of the cast.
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
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	label := placeNames(locs)
	placeName := map[string]string{}
	for _, l := range locs {
		placeName[l.ID] = l.Name
	}
	links, err := s.st.CharacterLore(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	lore, err := s.st.PersonEntries(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	n := 0
	for _, p := range lorePeople(lore, cast, links) {
		if n == maxIdeas {
			break
		}
		out = append(out, Idea{Kind: "lore", Name: p.Name, Place: p.Place, Note: ideaNote(p.Content), LoreEntryID: p.ID})
		n++
	}
	var people []Idea
	evs, err := s.st.Events(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	for _, g := range strangers(sugg, cast, placeName, evs) {
		people = append(people, Idea{Kind: "person", Name: g.Name, Role: g.Role, Place: label[g.LocationID], Note: g.Note,
			SuggestionID: g.ID, Mentions: g.Mentions, Scenes: g.Scenes, MessageID: g.MessageID})
	}
	out = append(out, people[:min(len(people), maxIdeas)]...)

	lived := map[string]bool{}
	for _, c := range cast {
		if !c.IsPlayer && c.LocationID != "" {
			lived[c.LocationID] = true
		}
	}
	n = 0
	for _, l := range locs {
		if !lived[l.ID] && n < maxIdeas {
			out = append(out, Idea{Kind: "place", Name: label[l.ID], Note: ideaNote(l.Description), PlaceID: l.ID})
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

// strangers are the person suggestions worth offering (worthOffering) that no card holds yet,
// by name or by role at their place, those who mattered most first (impactOf), then those
// seen in the most scenes, then the most mentioned. A fence who betrayed the player once
// outranks the bandits who were talked about all evening.
func strangers(sugg []store.Suggestion, cast []store.Character, placeName map[string]string, evs []store.Event) []store.Suggestion {
	var out []store.Suggestion
	for _, g := range sugg {
		if !worthOffering(g) {
			continue
		}
		if g.Name != "" && inCast(g.Name, cast) {
			continue
		}
		if g.Name == "" {
			if _, ok := castByRole(cast, g.Role, place{g.LocationID, placeName[g.LocationID]}); ok {
				continue
			}
		}
		out = append(out, g)
	}
	impact := map[string]int{}
	for _, g := range out {
		impact[g.ID] = impactOf(g, evs)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := impact[out[i].ID], impact[out[j].ID]; a != b {
			return a > b
		}
		if out[i].Scenes != out[j].Scenes {
			return out[i].Scenes > out[j].Scenes
		}
		return out[i].Mentions > out[j].Mentions
	})
	return out
}

// impactOf is how much a suggested person has mattered to the story: the importance of the
// chat events about them, summed. A named person is in an event that lists or says their
// name; a role-only one, in an event at their place that speaks of the role.
func impactOf(g store.Suggestion, evs []store.Event) int {
	n := 0
	for _, e := range evs {
		if e.Origin != store.OriginChat {
			continue
		}
		var about bool
		if g.Name != "" {
			about = slices.ContainsFunc(e.Characters, func(c string) bool { return prompt.SameName(c, g.Name) }) ||
				len(namesIn(e.Text, []string{g.Name})) > 0
		} else if e.LocationID == g.LocationID {
			about = slices.ContainsFunc(e.Characters, func(c string) bool { return namesRole(c, g.Role) }) ||
				prompt.TextNamesRole(e.Text, g.Role)
		}
		if about {
			n += e.Importance
		}
	}
	return n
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
		if prompt.NamedIn(text, first[0]) {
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
