package app

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Adopting a suggested person: a named one is drafted as any person the story introduced; a
// role-only one ("the innkeeper" at the Rusty Anchor) gets a name from the model, keeps the
// role and its place, and becomes a witness of what the story remembers of them there.

// suggestedPerson reads a person suggestion of the world.
func (s *ChatService) suggestedPerson(ctx context.Context, worldID, id string) (store.Suggestion, error) {
	g, w, err := s.st.Suggestion(ctx, id)
	if err != nil || w != worldID || g.Kind != "person" {
		return store.Suggestion{}, apperr.New(apperr.CodeNotFound, "suggestion not in world")
	}
	return g, nil
}

// DraftSuggested proposes a card for a suggested person. Somebody known only by a role gets
// a name the model invents, and their role with its place. Nothing is stored: the user
// reviews the draft and keeps it through AdoptSuggested.
func (s *ChatService) DraftSuggested(ctx context.Context, worldID, suggestionID string) (store.CharacterFields, error) {
	g, err := s.suggestedPerson(ctx, worldID, suggestionID)
	if err != nil {
		return store.CharacterFields{}, err
	}
	if g.Name != "" {
		return s.draftCard(ctx, worldID, g.MessageID, g.Name, "", "")
	}
	f, err := s.draftCard(ctx, worldID, g.MessageID, "", g.Role, g.LocationID)
	if err != nil {
		return f, err
	}
	places := map[string]string{}
	if l, err := s.st.Location(ctx, g.LocationID); err == nil && l.WorldID == worldID {
		places[l.ID] = l.Name
	}
	f.Role = roleWithPlace(g, places)
	return f, nil
}

// roleWithPlace is the role a role-only suggestion's card keeps: "innkeeper · Rusty Anchor",
// so it names its place and holds there while they are offstage (roleAt).
func roleWithPlace(g store.Suggestion, places map[string]string) string {
	return prompt.RoleAt(g.Role, places[g.LocationID])
}

// rememberRole makes a new character a witness of the remembered events at the role's place
// that name the role: they were there.
func (s *ChatService) rememberRole(ctx context.Context, worldID, characterID string, g store.Suggestion) error {
	evs, err := s.roleEvents(ctx, worldID, g.Role, g.LocationID)
	if err != nil || len(evs) == 0 {
		return err
	}
	ids := make([]string, len(evs))
	for i, e := range evs {
		ids[i] = e.ID
	}
	if err := s.st.AddWitness(ctx, characterID, ids); err != nil {
		return codedStorageErr(err)
	}
	s.mem.invalidate(worldID)
	return nil
}

// roleNewcomer finds the role-only suggestion a scene's newcomer stands for: the model wrote
// its label ("the innkeeper at Rusty Anchor") or its role.
func roleNewcomer(sugg []store.Suggestion, name string, places map[string]string) (store.Suggestion, bool) {
	var found []store.Suggestion
	for _, g := range sugg {
		if !roleOnly(g) || g.Status != "open" {
			continue
		}
		if strings.EqualFold(name, suggestionLabel(g, places)) || namesRole(name, g.Role) {
			found = append(found, g)
		}
	}
	if len(found) != 1 {
		return store.Suggestion{}, false
	}
	return found[0], true
}

// AdoptSuggested stores the reviewed card of a suggested person and marks the suggestion
// added. A role-only person is placed at their place (and joins the scene there only with
// bringIn) and becomes a witness of the remembered events there that name their role.
func (s *ChatService) AdoptSuggested(ctx context.Context, worldID, suggestionID string, f store.CharacterFields, bringIn bool) (store.Character, error) {
	if blank(f.Name) {
		return store.Character{}, apperr.New(apperr.CodeInvalidInput, "character name is empty")
	}
	g, err := s.suggestedPerson(ctx, worldID, suggestionID)
	if err != nil {
		return store.Character{}, err
	}
	if err := s.refuseWhileBusy(); err != nil {
		return store.Character{}, err
	}
	c, err := s.st.CreateCharacter(ctx, worldID, f, "")
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	if roleOnly(g) && g.LocationID != "" {
		if err := s.rememberRole(ctx, worldID, c.ID, g); err != nil {
			return store.Character{}, err
		}
		if _, err := s.placeNew(ctx, worldID, c.ID, g.LocationID, bringIn); err != nil {
			return store.Character{}, err
		}
	}
	if err := s.st.SetSuggestionStatus(ctx, g.ID, "added"); err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	if next, err := s.st.Character(ctx, c.ID); err == nil {
		c = next
	}
	return c, nil
}

// nameInitials are the letters an invented name may start with: common at the start of given
// names in English and Spanish alike.
const nameInitials = "ABCDEFGHIJLMNOPRSTV"

// nameInitial rolls the first letter of a name the model invents, so each draft (and each
// "Again") brings a different one.
func nameInitial() string {
	return string(nameInitials[rand.IntN(len(nameInitials))])
}

// roleEvents are the remembered chat events at a place that name somebody by the role.
func (s *ChatService) roleEvents(ctx context.Context, worldID, role, placeID string) ([]store.Event, error) {
	evs, err := s.st.Events(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	var out []store.Event
	for _, e := range evs {
		if e.LocationID != placeID || e.Origin != store.OriginChat {
			continue
		}
		if slices.ContainsFunc(e.Characters, func(n string) bool { return namesRole(n, role) }) || prompt.TextNamesRole(e.Text, role) {
			out = append(out, e)
		}
	}
	return out, nil
}

// namesRole says the way an event names somebody is the role: "the innkeeper", "Innkeeper".
func namesRole(name, role string) bool {
	m := prompt.ClassifyName(name)
	if m.Kind == prompt.MentionRole {
		return prompt.SameRole(m.Role, role)
	}
	return m.Kind == prompt.MentionPerson && strings.EqualFold(name, prompt.RoleHead(role))
}

// knownAboutRole is what the player has witnessed of somebody known by a role at a place: the
// latest few events naming the role there, oldest first.
func (s *ChatService) knownAboutRole(ctx context.Context, worldID, playerID, role string, at place) []string {
	evs, err := s.roleEvents(ctx, worldID, role, at.ID)
	if err != nil {
		return nil
	}
	var out []string
	for i := len(evs) - 1; i >= 0 && len(out) < maxDraftKnown; i-- {
		if slices.Contains(evs[i].Witnesses, playerID) {
			out = append(out, evs[i].Text)
		}
	}
	slices.Reverse(out)
	return out
}

// withRoles puts in front of a recall query the role of each of the cast it names, so a
// turn about Bram also finds what memory holds of "the innkeeper" from before he had a name.
func withRoles(query string, cast []store.Character) string {
	lq := strings.ToLower(query)
	var heads []string
	for _, c := range cast {
		if c.IsPlayer || c.Role == "" {
			continue
		}
		f := strings.Fields(strings.ToLower(c.Name))
		if len(f) == 0 || !strings.Contains(lq, f[0]) {
			continue
		}
		if h := prompt.RoleHead(c.Role); h != "" && !slices.Contains(heads, h) {
			heads = append(heads, h)
		}
	}
	if len(heads) == 0 {
		return query
	}
	return strings.Join(heads, " ") + " " + query
}
