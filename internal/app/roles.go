package app

import (
	"context"
	"strings"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Named roles: somebody the story knows by what they do ("the innkeeper") is suggested per
// place and counted in scenes; adopted, they get a name and keep the role, and "the
// innkeeper" at their place is them from then on (castByRole). The role is never the
// player's.

// PromoteScenes is how many scenes must bring up somebody with no card before the chat offers,
// once, to make them a character, and before a role-only person shows among the ideas. One
// long scene with the innkeeper is a busy evening, not somebody who keeps coming back.
const PromoteScenes = 2

// EventRecurring says somebody with no card keeps coming up in the story.
const EventRecurring = "cast.recurring"

// RecurringPerson is the payload of EventRecurring: the suggestion, and the latest message
// that brought them up (for drafting their card from). Name is empty for a role-only person,
// who is Role at Place.
type RecurringPerson struct {
	WorldID      string `json:"worldId"`
	SuggestionID string `json:"suggestionId"`
	Name         string `json:"name"`
	Role         string `json:"role"`
	Place        string `json:"place"`
	Mentions     int    `json:"mentions"`
	Scenes       int    `json:"scenes"`
	MessageID    string `json:"messageId"`
}

// place is a map place by id and name; the zero place is nowhere.
type place struct {
	ID   string
	Name string
}

// windowAt is where a memory window happened and its last message.
type windowAt struct {
	SceneID string
	Place   place
	MsgID   string
}

// roleAt says a character holds this role at this place: their role is the same job, and
// they are there now or their role names the place ("innkeeper of the Rusty Anchor", so it
// holds while they are offstage). The player never holds a role.
func roleAt(c store.Character, role string, at place) bool {
	if c.IsPlayer || c.Role == "" || at.ID == "" || !prompt.SameRole(c.Role, role) {
		return false
	}
	return c.LocationID == at.ID || (at.Name != "" && strings.Contains(strings.ToLower(c.Role), strings.ToLower(at.Name)))
}

// castByRole is the one character who holds the role at the place, if exactly one does.
func castByRole(cast []store.Character, role string, at place) (store.Character, bool) {
	var found []store.Character
	for _, c := range cast {
		if roleAt(c, role, at) {
			found = append(found, c)
		}
	}
	if len(found) != 1 {
		return store.Character{}, false
	}
	return found[0], true
}

// knownRoles are the cast's roles that hold at the place, for extraction.
func knownRoles(cast []store.Character, at place) []prompt.KnownRole {
	var out []prompt.KnownRole
	for _, c := range cast {
		if roleAt(c, c.Role, at) {
			out = append(out, prompt.KnownRole{Name: c.Name, Role: c.Role})
		}
	}
	return out
}

// whoIs resolves how the story names somebody to a card: by name, else, when the words are a
// role ("the innkeeper"), to whoever holds it at the place.
func whoIs(cast []store.Character, name string, at place) (store.Character, bool) {
	for _, c := range cast {
		if prompt.SameName(name, c.Name) {
			return c, true
		}
	}
	m := prompt.ClassifyName(name)
	role := m.Role
	if role == "" {
		role = name
	}
	if m.Kind == prompt.MentionRole || m.Kind == prompt.MentionPerson {
		return castByRole(cast, role, at)
	}
	return store.Character{}, false
}

// roleOnly says a suggestion is somebody known only by a role.
func roleOnly(g store.Suggestion) bool {
	return g.Kind == "person" && g.Name == "" && g.Role != ""
}

// worthOffering says a person suggestion shows among the ideas and scene hooks: a named one
// from the first mention, a role-only one once it came up in PromoteScenes scenes.
func worthOffering(g store.Suggestion) bool {
	return g.Kind == "person" && (g.Name != "" || (g.Role != "" && g.Scenes >= PromoteScenes))
}

// suggestionLabel is how a person suggestion reads to the model: the name, or "the
// innkeeper at Rusty Anchor".
func suggestionLabel(g store.Suggestion, places map[string]string) string {
	if g.Name != "" {
		return g.Name
	}
	l := prompt.RoleLabel(g.Role)
	if p := places[g.LocationID]; p != "" && !strings.Contains(strings.ToLower(g.Role), strings.ToLower(p)) {
		l += " at " + p
	}
	return l
}

// notePeople counts who a window brought up that has no card: the new people it lists
// (suggested on first sight) and the uncarded names its events involve (counted only once
// suggested), each once per window, with the scene. A role-only person is counted per place,
// and a named person whose role matches the one role-only suggestion at the place takes it
// over. Groups and creatures are never suggested. Somebody reaching PromoteScenes scenes is
// offered to the user once, through EventRecurring.
func (s *ChatService) notePeople(ctx context.Context, worldID string, x prompt.Extraction, cast []store.Character, at windowAt) {
	open, _ := s.st.Suggestions(ctx, worldID)
	// roleRow is the one open role-only suggestion for the role at this place.
	roleRow := func(role string) (store.Suggestion, bool) {
		var found []store.Suggestion
		for _, g := range open {
			if roleOnly(g) && at.Place.ID != "" && g.LocationID == at.Place.ID && prompt.SameRole(g.Role, role) {
				found = append(found, g)
			}
		}
		if len(found) != 1 {
			return store.Suggestion{}, false
		}
		return found[0], true
	}
	seen := map[string]bool{}
	note := func(m prompt.Mention, create bool) {
		pm := store.PersonMention{WorldID: worldID, Name: m.Name, Role: m.Role, LocationID: at.Place.ID,
			SceneID: at.SceneID, Note: m.Note, MessageID: at.MsgID, Create: create}
		var k string
		switch m.Kind {
		case prompt.MentionPerson:
			if m.Name == "" || prompt.BondIsPlayer(m.Name) {
				return
			}
			if _, ok := whoIs(cast, m.Name, at.Place); ok {
				return
			}
			k = "n:" + strings.ToLower(m.Name)
			if m.Role != "" {
				if g, ok := roleRow(m.Role); ok {
					pm.Takes = g.ID
				}
			}
		case prompt.MentionRole:
			if m.Role == "" || at.Place.ID == "" {
				return
			}
			if _, ok := castByRole(cast, m.Role, at.Place); ok {
				return
			}
			if g, ok := roleRow(m.Role); ok {
				pm.Role = g.Role // counted under the role as first written
			}
			k = "r:" + prompt.RoleHead(m.Role)
		default:
			return
		}
		if seen[k] {
			return
		}
		seen[k] = true
		g, err := s.st.MentionPerson(ctx, pm)
		if err != nil && !create && m.Kind == prompt.MentionPerson {
			// An event's "Innkeeper" may be a role-only suggestion's role.
			if r, ok := roleRow(m.Name); ok && !seen["r:"+prompt.RoleHead(r.Role)] {
				seen["r:"+prompt.RoleHead(r.Role)] = true
				g, err = s.st.MentionPerson(ctx, store.PersonMention{WorldID: worldID, Role: r.Role,
					LocationID: at.Place.ID, SceneID: at.SceneID, MessageID: at.MsgID})
			}
		}
		if err != nil || g.Status != "open" || g.Nudged || g.Scenes < PromoteScenes {
			return
		}
		if s.st.SetSuggestionNudged(ctx, g.ID) == nil {
			r := RecurringPerson{WorldID: worldID, SuggestionID: g.ID, Name: g.Name, Role: g.Role,
				Mentions: g.Mentions, Scenes: g.Scenes, MessageID: g.MessageID}
			if g.LocationID == at.Place.ID {
				r.Place = at.Place.Name
			}
			s.queue.report(EventRecurring, r)
		}
	}
	for _, p := range x.NewPeople {
		note(prompt.ClassifyMention(p), true)
	}
	for _, e := range x.Events {
		for _, n := range e.Characters {
			note(prompt.ClassifyName(n), false)
		}
	}
	// Models write "the innkeeper" in an event's text far more often than in its list of
	// characters: a role-only suggestion here that the events speak of counts too.
	for _, g := range open {
		if !roleOnly(g) || at.Place.ID == "" || g.LocationID != at.Place.ID {
			continue
		}
		for _, e := range x.Events {
			if prompt.TextNamesRole(e.Text, g.Role) {
				note(prompt.Mention{Kind: prompt.MentionRole, Role: g.Role}, false)
				break
			}
		}
	}
}

// unnamedAt are the roles suggested at a place with no name yet, for extraction.
func (s *ChatService) unnamedAt(ctx context.Context, worldID, locationID string) []string {
	if locationID == "" {
		return nil
	}
	gs, err := s.st.Suggestions(ctx, worldID)
	if err != nil {
		return nil
	}
	var out []string
	for _, g := range gs {
		if roleOnly(g) && g.LocationID == locationID {
			out = append(out, g.Role)
		}
	}
	return out
}

// placeNames maps a world's places by id to their names.
func (s *ChatService) placeNames(ctx context.Context, worldID string) map[string]string {
	out := map[string]string{}
	if locs, err := s.st.Locations(ctx, worldID); err == nil {
		for _, l := range locs {
			out[l.ID] = l.Name
		}
	}
	return out
}
