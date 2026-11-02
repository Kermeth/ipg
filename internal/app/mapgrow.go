package app

import (
	"context"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/llm"
	"ipg/internal/lore"
	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// The map grows from the lorebooks as the story reaches their places. A background pass reads
// each entry once (is it a place, what is it called, what is it near, which way does it lie);
// after each reply the latest messages are scanned with the entries' own keys, and a place the
// story mentions that is not on the map yet is added, with no model call. A place the user
// deletes is never added again; one added because of a message goes again if that message is
// regenerated, swiped, edited or deleted.

const mapGrowKey = "map.grow"

// growScan is how many of the latest story messages are scanned for places.
const growScan = 6

// placeBatchesPerRun bounds the place pass in one background run.
const placeBatchesPerRun = 2

// StageReadingPlaces is the stage shown while the place pass reads the lorebooks.
const StageReadingPlaces = "places"

// EventMap says places were added to (or taken off) a world's map in the background.
const EventMap = "map.updated"

// MapUpdated is the payload of EventMap.
type MapUpdated struct {
	WorldID string   `json:"worldId"`
	Added   []string `json:"added"`
}

func loadMapGrow(ctx context.Context, st *store.Store) bool {
	v, err := st.Setting(ctx, mapGrowKey, "1")
	return err != nil || v != "0"
}

// readPlaces runs up to maxBatches of the place pass. It reports how many entries it read.
func (s *ChatService) readPlaces(ctx context.Context, worldID string, maxBatches int) (int, error) {
	client := s.settings.llmClient()
	if client == nil {
		return 0, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	w, err := s.st.World(ctx, worldID)
	if err != nil {
		return 0, codedStorageErr(err)
	}
	read := 0
	for range maxBatches {
		if ctx.Err() != nil {
			break
		}
		batch, err := s.st.UnreadPlaces(ctx, worldID, prompt.PlacesBatch)
		if err != nil {
			return read, codedStorageErr(err)
		}
		if len(batch) == 0 {
			break
		}
		cands := make([]prompt.PlaceCandidate, len(batch))
		for i, e := range batch {
			cands[i] = prompt.PlaceCandidate{Title: firstOf(e.Title, strings.Join(e.Keys, ", ")), Keys: e.Keys, Content: e.Content}
		}
		s.queue.stage(worldID, StageReadingPlaces)
		msgs, grammar := prompt.BuildPlaces(w.Name, cands)
		t := 0.1
		res, err := client.Chat(ctx, llm.ChatRequest{
			Messages: msgs, MaxTokens: prompt.PlacesMaxTokens, Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
		})
		if err != nil {
			return read, err
		}
		if ctx.Err() != nil {
			break
		}
		answers, err := prompt.ParsePlaces(res.Text, cands)
		if err != nil {
			return read, apperr.New(apperr.CodeLLMBadResponse, "%v", err)
		}
		for i, e := range batch {
			a := answers[i] // an entry the answer skipped reads as "not a place"
			info := store.PlaceInfo{IsPlace: a.Place, Name: a.Name, Dir: a.Dir}
			for _, n := range a.Near {
				info.Near = append(info.Near, store.Near{Name: n.Name, Minutes: n.Minutes})
			}
			if err := s.st.SetPlaceInfo(ctx, e.ID, info); err != nil {
				return read, codedStorageErr(err)
			}
			read++
			if info.IsPlace {
				noted(ctx, func(n *ActivityEntry) { n.M++ })
			}
		}
	}
	if read > 0 {
		noted(ctx, func(n *ActivityEntry) { n.Code, n.N = "placesRead", read })
	}
	return read, nil
}

func firstOf(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// growMap adds the lore places the latest messages mention. It returns their names.
func (s *ChatService) growMap(ctx context.Context, worldID string) ([]string, error) {
	places, err := s.st.PlaceEntries(ctx, worldID)
	if err != nil || len(places) == 0 {
		return nil, codedStorageErr(err)
	}
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return nil, err
	}
	var recent []store.Message // newest first
	for i := len(sc.msgs) - 1; i >= 0 && len(recent) < growScan; i-- {
		if m := sc.msgs[i]; remembered(m) {
			recent = append(recent, m)
		}
	}
	if len(recent) == 0 {
		return nil, nil
	}
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	byName := map[string]store.Location{}
	linked := map[string]bool{}
	for _, l := range locs {
		byName[strings.ToLower(l.Name)] = l
		if l.LoreEntryID != "" {
			linked[l.LoreEntryID] = true
		}
	}
	placeOf := map[string]store.PlaceEntry{} // by lower place name, for reverse links
	for _, p := range places {
		placeOf[strings.ToLower(p.PlaceName)] = p
	}

	var added []string
	for _, p := range places {
		if linked[p.ID] || p.MapState == "removed" {
			continue
		}
		// A place already drawn by hand under one of its names: link it, add nothing.
		if l, ok := findByNames(byName, p); ok {
			if l.LoreEntryID == "" {
				_ = s.st.LinkLocationLore(ctx, l.ID, p.ID)
			}
			linked[p.ID] = true
			continue
		}
		var from *store.Message
		keys := placeKeys(p)
		for i := range recent {
			if _, ok := lore.Matches(lore.Entry{Keys: keys, CaseSensitive: p.CaseSensitive, WholeWords: true}, recent[i].Content); ok {
				from = &recent[i]
				break
			}
		}
		if from == nil {
			continue
		}
		var near []world.Point
		for _, n := range p.Near {
			if l, ok := byName[strings.ToLower(n.Name)]; ok {
				near = append(near, world.Point{X: l.X, Y: l.Y})
			}
		}
		var current *world.Point
		if sc.location != nil {
			current = &world.Point{X: sc.location.X, Y: sc.location.Y}
		}
		existing := make([]world.Point, 0, len(locs))
		for _, l := range locs {
			existing = append(existing, world.Point{X: l.X, Y: l.Y})
		}
		pt := world.Place(p.Dir, near, current, existing, p.ID)
		loc, err := s.st.CreateLocationFrom(ctx, worldID, p.PlaceName, p.Content, pt.X, pt.Y, p.ID, from.ID)
		if err != nil {
			return added, codedStorageErr(err)
		}
		// Ways to the places it is near, and from places that said they are near it. When the
		// two entries disagree on the time, the shorter wins.
		ways := map[string]int{}
		for _, n := range p.Near {
			if l, ok := byName[strings.ToLower(n.Name)]; ok {
				ways[l.ID] = shorter(ways[l.ID], n.Minutes)
			}
		}
		for _, l := range locs {
			if other, ok := placeOf[strings.ToLower(l.Name)]; ok {
				for _, n := range other.Near {
					if strings.EqualFold(n.Name, p.PlaceName) {
						ways[l.ID] = shorter(ways[l.ID], n.Minutes)
					}
				}
			}
		}
		for id, minutes := range ways {
			_ = s.st.Connect(ctx, worldID, loc.ID, id, minutes)
		}
		_ = s.st.SetMapState(ctx, p.ID, "added")
		s.resolvePlaceSuggestion(ctx, worldID, p.PlaceName)
		locs = append(locs, loc)
		byName[strings.ToLower(loc.Name)] = loc
		linked[p.ID] = true
		added = append(added, loc.Name)
	}
	if len(added) > 0 {
		s.queue.report(EventMap, MapUpdated{WorldID: worldID, Added: added})
		noted(ctx, func(n *ActivityEntry) { n.Code, n.Names = "mapAdded", added })
	}
	return added, nil
}

func shorter(have, m int) int {
	if have == 0 || m < have {
		return m
	}
	return have
}

// placeKeys are the words that bring a place onto the map: its name, and those of its entry's
// keys that are about that place (containing its name, or contained in it). An entry about a
// race whose keys include its village grows the village only when the village is named, not
// whenever the race is.
func placeKeys(p store.PlaceEntry) []string {
	name := strings.ToLower(p.PlaceName)
	keys := []string{p.PlaceName}
	for _, k := range p.Keys {
		lk := strings.ToLower(strings.TrimSpace(k))
		if len([]rune(lk)) < 3 || lk == name {
			continue
		}
		if strings.Contains(lk, name) || strings.Contains(name, lk) {
			keys = append(keys, k)
		}
	}
	return keys
}

// findByNames looks for a place on the map under the entry's place name or any of its keys.
func findByNames(byName map[string]store.Location, p store.PlaceEntry) (store.Location, bool) {
	if l, ok := byName[strings.ToLower(p.PlaceName)]; ok {
		return l, true
	}
	for _, k := range p.Keys {
		if l, ok := byName[strings.ToLower(strings.TrimSpace(k))]; ok {
			return l, true
		}
	}
	return store.Location{}, false
}

// resolvePlaceSuggestion closes a memory suggestion for a place now on the map.
func (s *ChatService) resolvePlaceSuggestion(ctx context.Context, worldID, name string) {
	gs, err := s.st.Suggestions(ctx, worldID)
	if err != nil {
		return
	}
	for _, g := range gs {
		if g.Kind == "place" && strings.EqualFold(g.Name, name) {
			_ = s.st.SetSuggestionStatus(ctx, g.ID, "added")
		}
	}
}

// ungrow takes off the map the places a message brought onto it, unless someone is there.
func (s *ChatService) ungrow(ctx context.Context, worldID string, m store.Message) error {
	locs, err := s.st.LocationsFrom(ctx, worldID, m.ID)
	if err != nil || len(locs) == 0 {
		return err
	}
	chars, err := s.st.Characters(ctx, worldID)
	if err != nil {
		return err
	}
	open, err := s.st.OpenScene(ctx, worldID)
	if err != nil {
		return err
	}
	occupied := map[string]bool{open.LocationID: true}
	for _, c := range chars {
		occupied[c.LocationID] = true
	}
	for _, l := range locs {
		if occupied[l.ID] {
			continue
		}
		if err := s.st.DeleteLocation(ctx, l.ID); err != nil {
			return err
		}
		if l.LoreEntryID != "" {
			if err := s.st.SetMapState(ctx, l.LoreEntryID, ""); err != nil {
				return err
			}
		}
	}
	s.queue.report(EventMap, MapUpdated{WorldID: worldID})
	return nil
}
