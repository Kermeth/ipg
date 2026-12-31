package app

import (
	"context"
	"slices"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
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
	return s.readPlaceBatches(ctx, worldID, func() ([]store.LoreEntry, error) {
		if maxBatches--; maxBatches < 0 {
			return nil, nil
		}
		return s.st.UnreadPlaces(ctx, worldID, prompt.PlacesBatch)
	})
}

// rereadPlaces reads every entry of the world's enabled books, read before or not.
func (s *ChatService) rereadPlaces(ctx context.Context, worldID string) (int, error) {
	entries, err := s.st.WorldLore(ctx, worldID)
	if err != nil {
		return 0, codedStorageErr(err)
	}
	entries = slices.DeleteFunc(entries, func(e store.LoreEntry) bool { return !e.Enabled })
	return s.readPlaceBatches(ctx, worldID, func() ([]store.LoreEntry, error) {
		n := min(len(entries), prompt.PlacesBatch)
		batch := entries[:n]
		entries = entries[n:]
		return batch, nil
	})
}

// readPlaceBatches reads the batches next gives until it gives none, storing each as it comes.
func (s *ChatService) readPlaceBatches(ctx context.Context, worldID string, next func() ([]store.LoreEntry, error)) (int, error) {
	client := s.settings.llmClient()
	if client == nil {
		return 0, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	w, err := s.st.World(ctx, worldID)
	if err != nil {
		return 0, codedStorageErr(err)
	}
	read := 0
	for ctx.Err() == nil {
		batch, err := next()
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
		res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Places,
			Messages: msgs, MaxTokens: prompt.PlacesMaxTokens, Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
		})
		if err != nil {
			return read, err
		}
		if ctx.Err() != nil {
			break
		}
		answers, err := prompt.ParsePlaces(res.Text, cands)
		s.capture(capture.Record{Purpose: capture.Places, WorldID: worldID, MsgIdx: -1, Messages: msgs, Grammar: grammar},
			prompt.PlacesInput{WorldName: w.Name, Candidates: cands}, res.Text, answers, err)
		noted(ctx, func(n *ActivityEntry) { n.Capture, n.MsgIdx = capture.Places, -1 })
		if err != nil {
			return read, apperr.New(apperr.CodeLLMBadResponse, "%v", err)
		}
		for i, e := range batch {
			a := answers[i] // an entry the answer skipped reads as "not a place"
			info := store.PlaceInfo{IsPlace: a.Place, Name: a.Name, Dir: a.Dir, Inside: a.Inside}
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
	return s.addPlaces(ctx, worldID, false)
}

// drawPlaces puts every lore place not yet on the map on it, whether the story has reached it
// or not. Places drawn this way belong to no message, so no regeneration takes them off.
func (s *ChatService) drawPlaces(ctx context.Context, worldID string) ([]string, error) {
	return s.addPlaces(ctx, worldID, true)
}

// addPlaces adds lore places to the map: with all, every one not on it yet, nearest to what
// is already drawn first; otherwise those the latest story messages name.
func (s *ChatService) addPlaces(ctx context.Context, worldID string, all bool) ([]string, error) {
	places, err := s.st.PlaceEntries(ctx, worldID)
	if err != nil || len(places) == 0 {
		return nil, codedStorageErr(err)
	}
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return nil, err
	}
	var recent []store.Message // newest first
	if !all {
		for i := len(sc.msgs) - 1; i >= 0 && len(recent) < growScan; i-- {
			if m := sc.msgs[i]; remembered(m) {
				recent = append(recent, m)
			}
		}
		if len(recent) == 0 {
			return nil, nil
		}
	}
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	m := &placeMap{byName: map[string]store.Location{}, byEntry: map[string]store.Location{}}
	for _, l := range outermostFirst(locs) {
		m.put(l)
	}
	keyOf := map[string]string{} // lower key or place name -> entry id, for names in "near"
	for _, p := range places {
		for _, k := range append([]string{p.PlaceName}, p.Keys...) {
			k = strings.ToLower(strings.TrimSpace(k))
			if _, taken := keyOf[k]; !taken && len([]rune(k)) >= 3 {
				keyOf[k] = p.ID
			}
		}
	}
	// resolve finds the location a "near" name means: a place on the map by that name, or the
	// drawn place of the lore entry the name is a key of.
	resolve := func(name, self string) (store.Location, bool) {
		n := strings.ToLower(strings.TrimSpace(name))
		if l, ok := m.byName[n]; ok && l.LoreEntryID != self {
			return l, true
		}
		if id, ok := keyOf[n]; ok && id != self {
			l, ok := m.byEntry[id]
			return l, ok
		}
		return store.Location{}, false
	}

	entryOf := map[string]store.PlaceEntry{}
	named := map[string]int{} // how many entries give a place that name
	for _, p := range places {
		entryOf[p.ID] = p
		named[strings.ToLower(p.PlaceName)]++
	}
	// onMap is the place already drawn for an entry, by any of its names. A place inside something
	// is it only when that is what the lore puts it in: two inns may each have a cellar. One on the
	// world's own map was drawn before anything held it.
	onMap := func(p store.PlaceEntry) (store.Location, bool) {
		inside := strings.ToLower(strings.TrimSpace(p.Inside))
		for seen := map[string]bool{}; inside != "" && !seen[inside]; { // a holder taken off is passed over
			seen[inside] = true
			outer, ok := entryOf[keyOf[inside]]
			if !ok || outer.MapState != "removed" {
				break
			}
			inside = strings.ToLower(strings.TrimSpace(outer.Inside))
		}
		known := keyOf[inside]
		if _, drawn := m.byName[inside]; !drawn && known == "" {
			inside = "" // held by nothing the map or the lore has
		}
		byID := map[string]store.Location{}
		for _, l := range m.all {
			byID[l.ID] = l
		}
		tree := store.PlaceTree(m.all)
		fits := func(l store.Location) bool {
			return inside == "" || l.ParentID == "" || slices.ContainsFunc(tree.Chain(l.ParentID), func(id string) bool {
				return strings.ToLower(byID[id].Name) == inside || (known != "" && byID[id].LoreEntryID == known)
			})
		}
		for _, k := range append([]string{p.PlaceName}, p.Keys...) {
			for _, l := range m.all {
				if strings.EqualFold(l.Name, strings.TrimSpace(k)) && fits(l) {
					return l, true
				}
			}
		}
		return store.Location{}, false
	}
	// meant says whether a message naming an entry's place means that one: when others share the
	// name, only if the message names what holds it too, or the scene is in there.
	meant := func(p store.PlaceEntry, text string) bool {
		if _, taken := m.byName[strings.ToLower(p.PlaceName)]; p.Inside == "" || (!taken && named[strings.ToLower(p.PlaceName)] < 2) {
			return true
		}
		if _, ok := lore.Matches(lore.Entry{Keys: []string{p.Inside}, WholeWords: true}, text); ok {
			return true
		}
		l, ok := resolve(p.Inside, p.ID)
		return ok && sc.location != nil && store.PlaceTree(m.all).Holds(l.ID, sc.location.ID)
	}
	var added []string
	drawing := map[string]bool{}
	var add func(p store.PlaceEntry, origin string) error
	// holder is the place on the map that p is a part of, drawn first when only the lore knows
	// it. One the user took off the map is passed over for what that one was in.
	holder := func(p store.PlaceEntry, origin string) (string, error) {
		seen := map[string]bool{p.ID: true}
		for p.Inside != "" {
			if l, ok := resolve(p.Inside, p.ID); ok {
				return l.ID, nil
			}
			outer, known := entryOf[keyOf[strings.ToLower(strings.TrimSpace(p.Inside))]]
			if !known || seen[outer.ID] {
				return "", nil
			}
			seen[outer.ID] = true
			if outer.MapState != "removed" {
				if drawing[outer.ID] { // each says it is inside the other
					return "", nil
				}
				if l, ok := onMap(outer); ok {
					return l.ID, nil
				}
				err := add(outer, origin)
				return m.byEntry[outer.ID].ID, err
			}
			p = outer
		}
		return "", nil
	}
	add = func(p store.PlaceEntry, origin string) error {
		drawing[p.ID] = true
		parent, err := holder(p, origin)
		if err != nil {
			return err
		}
		var near []world.Point
		ways := map[string]int{}
		for _, n := range p.Near {
			if l, ok := resolve(n.Name, p.ID); ok {
				if at := drawnOn(m.all, parent, l.ID); at != nil {
					near = append(near, *at)
				}
				ways[l.ID] = shorter(ways[l.ID], n.Minutes)
			}
		}
		// Ways from places that said they are near this one. When the two entries disagree on
		// the time, the shorter wins.
		for _, other := range places {
			l, drawn := m.byEntry[other.ID]
			if !drawn || other.ID == p.ID {
				continue
			}
			for _, n := range other.Near {
				if id, ok := keyOf[strings.ToLower(strings.TrimSpace(n.Name))]; ok && id == p.ID {
					ways[l.ID] = shorter(ways[l.ID], n.Minutes)
				}
			}
		}
		if parent != "" {
			// A way in, unless it is reached from something else in there.
			reached := false
			tree := store.PlaceTree(m.all)
			for id := range ways {
				reached = reached || tree.Holds(parent, id)
			}
			if !reached {
				ways[parent] = wayInMinutes
			}
		}
		var current *world.Point
		if sc.location != nil && !all {
			current = drawnOn(m.all, parent, sc.location.ID)
		}
		dir := p.Dir
		if parent != "" {
			dir = "" // it is from the middle of the world, not of the place holding this one
		}
		pt := world.Place(dir, near, current, pointsOn(m.all, parent), p.ID)
		loc, err := s.st.CreateLocationIn(ctx, worldID, parent, p.PlaceName, p.Content, pt.X, pt.Y, p.ID, origin)
		if err != nil {
			return codedStorageErr(err)
		}
		for id, minutes := range ways {
			_ = s.st.Connect(ctx, worldID, loc.ID, id, minutes)
		}
		_ = s.st.SetMapState(ctx, p.ID, "added")
		s.resolvePlaceSuggestion(ctx, worldID, p.PlaceName)
		m.put(loc)
		added = append(added, loc.Name)
		return nil
	}

	var todo []store.PlaceEntry
	for _, p := range places {
		if _, ok := m.byEntry[p.ID]; ok || p.MapState == "removed" {
			continue
		}
		// A place already on the map under one of its names (drawn by hand, or by another
		// entry for the same place): link it, add nothing.
		if l, ok := onMap(p); ok {
			if l.LoreEntryID == "" {
				_ = s.st.LinkLocationLore(ctx, l.ID, p.ID)
				l.LoreEntryID = p.ID
				m.put(l)
			}
			m.byEntry[p.ID] = l
			_ = s.st.SetMapState(ctx, p.ID, "added")
			continue
		}
		if all {
			todo = append(todo, p)
			continue
		}
		keys := placeKeys(p)
		for i := range recent {
			if _, ok := lore.Matches(lore.Entry{Keys: keys, CaseSensitive: p.CaseSensitive, WholeWords: true}, recent[i].Content); ok && meant(p, recent[i].Content) {
				if err := add(p, recent[i].ID); err != nil {
					return added, err
				}
				break
			}
		}
	}

	// Drawing everything: each round adds the places that touch one already drawn (by their
	// own "near" or another's), so they land beside it. When none do, the first left with a
	// compass direction (else the first left) starts a new cluster.
	touches := func(p store.PlaceEntry) bool {
		for _, n := range p.Near {
			if _, ok := resolve(n.Name, p.ID); ok {
				return true
			}
		}
		for _, other := range places {
			if _, drawn := m.byEntry[other.ID]; !drawn || other.ID == p.ID {
				continue
			}
			for _, n := range other.Near {
				if id, ok := keyOf[strings.ToLower(strings.TrimSpace(n.Name))]; ok && id == p.ID {
					return true
				}
			}
		}
		return false
	}
	for len(todo) > 0 && ctx.Err() == nil {
		next := -1
		for i, p := range todo {
			if touches(p) {
				next = i
				break
			}
		}
		if next < 0 {
			next = 0
			for i, p := range todo {
				if p.Dir != "" {
					next = i
					break
				}
			}
		}
		p := todo[next]
		todo = append(todo[:next], todo[next+1:]...)
		if _, ok := m.byEntry[p.ID]; ok { // drawn already, for something inside it
			continue
		}
		if l, ok := onMap(p); ok { // another entry drew it this run
			if l.LoreEntryID == "" {
				_ = s.st.LinkLocationLore(ctx, l.ID, p.ID)
			}
			m.byEntry[p.ID] = l
			_ = s.st.SetMapState(ctx, p.ID, "added")
			continue
		}
		if err := add(p, ""); err != nil {
			return added, err
		}
	}

	if len(added) > 0 {
		s.queue.report(EventMap, MapUpdated{WorldID: worldID, Added: added})
		noted(ctx, func(n *ActivityEntry) { n.Code, n.Names = "mapAdded", added })
	}
	return added, nil
}

// placeMap is the map as addPlaces sees it while adding to it.
type placeMap struct {
	all     []store.Location
	byName  map[string]store.Location // by lower name
	byEntry map[string]store.Location // by lore entry id
}

func (m *placeMap) put(l store.Location) {
	replaced := false
	for i := range m.all {
		if m.all[i].ID == l.ID {
			m.all[i], replaced = l, true
		}
	}
	if !replaced {
		m.all = append(m.all, l)
	}
	// Of two places of one name, the lore means the outer: they are put outermost first.
	k := strings.ToLower(l.Name)
	if had, ok := m.byName[k]; !ok || had.ID == l.ID {
		m.byName[k] = l
	}
	if l.LoreEntryID != "" {
		m.byEntry[l.LoreEntryID] = l
	}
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

// ungrow takes off the map the places a message brought onto it, unless someone is there or in
// something it holds, or it holds a place the message did not bring.
func (s *ChatService) ungrow(ctx context.Context, worldID string, m store.Message, changes *revisionChanges) error {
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
	all, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return err
	}
	batch := make([]string, len(locs))
	for i, l := range locs {
		batch[i] = l.ID
	}
	occupied := keptPlaces(all, chars, open.LocationID, batch)
	for _, l := range locs {
		if occupied[l.ID] {
			continue
		}
		if err := s.st.DeleteLocation(ctx, l.ID); err != nil {
			return err
		}
		changes.places = true
		if l.LoreEntryID != "" {
			if err := s.st.SetMapState(ctx, l.LoreEntryID, ""); err != nil {
				return err
			}
		}
	}
	return nil
}
