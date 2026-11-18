package app

import (
	"context"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/lore"
	"ipg/internal/store"
)

// The cast grows from the lorebooks as the story reaches their people, the way the map grows
// from their places. When a turn's lore activation brings in, by one of its keys, an entry the
// people pass found to be a person, nobody of the cast holds it, and the latest messages name
// them, the turn first fleshes the entry out into a card (the Conceive call, as "Make a
// character" does) and stores them, linked to the entry; then the reply is written as usual.
// At most maxLoreArrivals a turn, so a message naming a crowd costs a bounded wait; the rest
// come on later turns. Nothing asks: the user edits or deletes them afterwards, and deleting
// one dismisses the entry, so the next mention does not bring them back. Mentioned is not
// here: they start where the entry says they live, and join the scene only if that is where
// the scene is.

// maxLoreArrivals bounds how many lore people one turn brings into the cast.
const maxLoreArrivals = 3

// StageLoreCast is the stage shown while a turn brings people in from the lore.
const StageLoreCast = "lorecast"

// EventCastJoined says people joined the cast from the lore during a turn.
const EventCastJoined = "cast.joined"

// CastJoined is the payload of EventCastJoined.
type CastJoined struct {
	WorldID string   `json:"worldId"`
	Names   []string `json:"names"`
}

// loreArrivals are the lore people the turn should bring into the cast, in activation order.
// seed is text the turn is about beyond the transcript (an opening's wish, a scene's pitch).
func (s *ChatService) loreArrivals(ctx context.Context, sc scene, seed string) []store.PersonEntry {
	people, err := s.st.PersonEntries(ctx, sc.world.ID)
	if err != nil || len(people) == 0 {
		return nil
	}
	links, err := s.st.CharacterLore(ctx, sc.world.ID)
	if err != nil {
		return nil
	}
	byID := map[string]store.PersonEntry{}
	for _, p := range lorePeople(people, sc.cast, links) {
		byID[p.ID] = p
	}
	if len(byID) == 0 {
		return nil
	}
	// Activation by keys alone: a constant entry is always in, and meaning is not a mention.
	noEmbed := func() ([]float32, string) { return nil, "" }
	lookup := sc.msgs
	if seed = strings.TrimSpace(seed); seed != "" {
		lookup = append(append([]store.Message{}, sc.msgs...), store.Message{Role: store.RoleNarrator, Content: seed})
	}
	lr := s.loreBlocks(ctx, sc.world.ID, lookup, noEmbed, s.sceneLoreSkip(ctx, sc)...)
	// A key may be loose (a card site keyed one person "Oh"); their name must be in the
	// latest messages (or the seed) too.
	recent := scanText(lookup, growScan)
	var out []store.PersonEntry
	for _, h := range lr.hits {
		p, ok := byID[h.ID]
		if !ok || h.Reason != lore.ReasonKey || len(namesIn(recent, []string{p.Name})) == 0 {
			continue
		}
		delete(byID, h.ID)
		if out = append(out, p); len(out) == maxLoreArrivals {
			break
		}
	}
	return out
}

// castFromLore brings the people the story has just reached into the cast, inside the turn's
// queue job, and returns them. seed is text beyond the transcript that names them (an
// opening's wish, a scene's pitch). A person whose card fails is skipped (they come on a later
// turn); only Stop ends the turn.
func (s *ChatService) castFromLore(ctx context.Context, sc scene, seed string) ([]store.Character, error) {
	client := s.settings.llmClient()
	if client == nil || !loadMapGrow(ctx, s.st) {
		return nil, nil
	}
	arrivals := s.loreArrivals(ctx, sc, seed)
	if len(arrivals) == 0 {
		return nil, nil
	}
	var names []string
	var joined []store.Character
	for _, p := range arrivals {
		s.queue.stage(sc.world.ID, StageLoreCast)
		c, err := s.draftLore(ctx, client, sc, p)
		if ctx.Err() != nil {
			return joined, apperr.New(apperr.CodeLLMAborted, "stopped")
		}
		if err != nil || strings.TrimSpace(c.Fields.Name) == "" {
			continue
		}
		// Where they live is where the scene is: they are here.
		here := c.PlaceID != "" && c.PlaceID == sc.open.LocationID
		ad, err := s.adoptLore(ctx, sc.world.ID, p, c, here)
		if err != nil {
			return joined, err
		}
		names = append(names, ad.Character.Name)
		joined = append(joined, ad.Character)
		// The next card knows who just joined.
		if next, err := s.load(ctx, sc.world.ID); err == nil {
			sc = next
		}
	}
	if len(names) > 0 {
		s.queue.report(EventCastJoined, CastJoined{WorldID: sc.world.ID, Names: names})
	}
	return joined, nil
}

// bringLoreIn makes lore people an opening named part of its scene: naming somebody in the
// wish for a scene puts them in it. Presence and position move together, so joining moves
// them to the scene's place.
func (s *ChatService) bringLoreIn(ctx context.Context, worldID string, people []store.Character) error {
	if len(people) == 0 {
		return nil
	}
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return err
	}
	for _, c := range people {
		if !isPresent(sc.present, c.ID) {
			if err := joinScene(ctx, s.st, worldID, sc.open, c.ID); err != nil {
				return codedStorageErr(err)
			}
		}
	}
	return nil
}
