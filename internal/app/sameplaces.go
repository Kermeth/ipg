package app

import (
	"context"
	"slices"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

// notePlaces suggests the new places a memory window named. A name on the map or
// already suggested, however it was spelt and whatever the user answered, is left out.
func (s *ChatService) notePlaces(ctx context.Context, worldID string, places []prompt.Mention, onMap []string, messageID string) {
	if len(places) == 0 {
		return
	}
	names, _ := s.st.SuggestedNames(ctx, worldID, "place")
	names = append(names, onMap...)
	for _, p := range places {
		key := prompt.PlaceKey(p.Name)
		if !slices.ContainsFunc(names, func(n string) bool { return prompt.PlaceKey(n) == key }) {
			_ = s.st.AddSuggestion(ctx, worldID, "place", p.Name, p.Note, messageID)
			names = append(names, p.Name)
		}
	}
}

// samePlaces names, for each suggested place, the one it may be another name for: a place on
// the map first, else one suggested before it.
func samePlaces(gs []store.Suggestion, locs []store.Location) map[string]string {
	var known, earlier []string
	for _, l := range locs {
		known = append(known, l.Name)
	}
	out := map[string]string{}
	for _, g := range gs {
		if g.Kind != "place" {
			continue
		}
		if i := prompt.MatchPlace(g.Name, known); i >= 0 {
			out[g.ID] = known[i]
		} else if i := prompt.MatchPlace(g.Name, earlier); i >= 0 {
			out[g.ID] = earlier[i]
		}
		earlier = append(earlier, g.Name)
	}
	return out
}
