package app

import (
	"context"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/mapread"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Matching places with the lore entries that describe them, for the map import's review and
// for places already on a map. Go finds candidates by name (prompt.LoreCandidates); an exact
// name is matched with no model; the rest go to the model in batches (prompt.BuildLoreMatch).
// Nothing is stored here: the review applies matches with the import, and ApplyLoreMatches
// applies the ones the user kept for places already on the map.

// LoreMatch is a proposed link between a place and the lore entry that describes it.
type LoreMatch struct {
	// Index is the place's position in the names asked about.
	Index   int    `json:"index"`
	EntryID string `json:"entryId"`
	Title   string `json:"title"`
	Gist    string `json:"gist"`
	// Name is the spelling to use: the entry's when the map's was misread, else the map's.
	Name string `json:"name"`
	// Exact: the names were the same, so no model was asked.
	Exact bool `json:"exact"`
}

// EventLoreMatchProgress reports progress while places are matched with the lore.
const EventLoreMatchProgress = "lorematch.progress"

// LoreMatchProgress is the payload of EventLoreMatchProgress.
type LoreMatchProgress struct {
	WorldID string `json:"worldId"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
}

// StageMatchingLore is the stage shown while places are matched with the lore.
const StageMatchingLore = "lorematch"

// MatchLore proposes, for each place name, the lore entry that describes it, if any. Entries
// already linked to a place on the map are not offered. The user waits; Stop keeps what was
// matched.
func (s *MapImportService) MatchLore(ctx context.Context, worldID string, names []string) ([]LoreMatch, error) {
	return s.chat.matchLore(ctx, worldID, names, nil)
}

// MapLoreMatch is a proposed link for a place already on the map.
type MapLoreMatch struct {
	LocationID string `json:"locationId"`
	Current    string `json:"current"`
	LoreMatch
}

// MatchMapLore proposes lore entries for the places on the world's map that have none.
func (s *MapImportService) MatchMapLore(ctx context.Context, worldID string) ([]MapLoreMatch, error) {
	c := s.chat
	locs, err := c.st.Locations(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	var unlinked []store.Location
	var names []string
	for _, l := range locs {
		if l.LoreEntryID == "" {
			unlinked = append(unlinked, l)
			names = append(names, l.Name)
		}
	}
	matches, err := c.matchLore(ctx, worldID, names, locs)
	if err != nil {
		return nil, err
	}
	out := []MapLoreMatch{}
	for _, m := range matches {
		l := unlinked[m.Index]
		out = append(out, MapLoreMatch{LocationID: l.ID, Current: l.Name, LoreMatch: m})
	}
	return out, nil
}

// LoreLink is a match the user kept: link the place to the entry, and rename it when Name
// differs from its name.
type LoreLink struct {
	LocationID string `json:"locationId"`
	EntryID    string `json:"entryId"`
	Name       string `json:"name"`
}

// ApplyLoreMatches links places on the map to the lore entries the user kept. A place with
// no description takes the entry's text; one with a description keeps it. An entry already
// linked to another place is skipped.
func (s *MapImportService) ApplyLoreMatches(ctx context.Context, worldID string, links []LoreLink) (MapView, error) {
	c := s.chat
	if err := c.queue.clear(); err != nil {
		return MapView{}, err
	}
	entries, err := c.st.WorldLore(ctx, worldID)
	if err != nil {
		return MapView{}, codedStorageErr(err)
	}
	byID := map[string]store.LoreEntry{}
	for _, e := range entries {
		byID[e.ID] = e
	}
	locs, err := c.st.Locations(ctx, worldID)
	if err != nil {
		return MapView{}, codedStorageErr(err)
	}
	locByID := map[string]store.Location{}
	linked := map[string]bool{}
	for _, l := range locs {
		locByID[l.ID] = l
		if l.LoreEntryID != "" {
			linked[l.LoreEntryID] = true
		}
	}
	for _, k := range links {
		l, ok := locByID[k.LocationID]
		e, known := byID[k.EntryID]
		if !ok || !known || linked[e.ID] || l.LoreEntryID != "" {
			continue
		}
		name := strings.TrimSpace(k.Name)
		if name == "" {
			name = l.Name
		}
		desc := l.Description
		if strings.TrimSpace(desc) == "" {
			desc = e.Content
		}
		if name != l.Name || desc != l.Description {
			if err := c.st.UpdateLocation(ctx, l.ID, name, desc); err != nil {
				return MapView{}, codedStorageErr(err)
			}
		}
		if err := c.st.LinkLocationLore(ctx, l.ID, e.ID); err != nil {
			return MapView{}, codedStorageErr(err)
		}
		_ = c.st.SetMapState(ctx, e.ID, "added")
		linked[e.ID] = true
	}
	c.queue.report(EventMap, MapUpdated{WorldID: worldID})
	return NewMapService(c.st, c.queue).View(ctx, worldID)
}

// loreNames is the world's lore as the matcher sees it, without entries already linked to a
// place on the map (locs; nil reads them).
func (s *ChatService) loreNames(ctx context.Context, worldID string, locs []store.Location) ([]prompt.LoreName, error) {
	entries, err := s.st.WorldLore(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	if locs == nil {
		if locs, err = s.st.Locations(ctx, worldID); err != nil {
			return nil, codedStorageErr(err)
		}
	}
	linked := map[string]bool{}
	for _, l := range locs {
		if l.LoreEntryID != "" {
			linked[l.LoreEntryID] = true
		}
	}
	var out []prompt.LoreName
	for _, e := range entries {
		if !e.Enabled || linked[e.ID] {
			continue
		}
		names := []string{}
		for _, n := range append([]string{e.Title, e.PlaceName}, e.Keys...) {
			n = strings.TrimSpace(n)
			if n != "" && !containsKey(names, n) {
				names = append(names, n)
			}
		}
		if len(names) == 0 {
			continue
		}
		title := e.Title
		if strings.TrimSpace(title) == "" {
			title = names[0]
		}
		out = append(out, prompt.LoreName{ID: e.ID, Title: title, Names: names, Gist: prompt.LoreGist(e.Content)})
	}
	return out, nil
}

// containsKey says names holds one that compares equal to n as a place name.
func containsKey(names []string, n string) bool {
	k := mapread.Key(n)
	for _, x := range names {
		if mapread.Key(x) == k {
			return true
		}
	}
	return false
}

// matchLore matches names with the lore: exact names at once, the rest by the model.
func (s *ChatService) matchLore(ctx context.Context, worldID string, names []string, locs []store.Location) ([]LoreMatch, error) {
	if _, err := s.st.World(ctx, worldID); err != nil {
		return nil, codedStorageErr(err)
	}
	lore, err := s.loreNames(ctx, worldID, locs)
	if err != nil {
		return nil, err
	}
	out := []LoreMatch{}
	if len(lore) == 0 {
		return out, nil
	}
	byID := map[string]prompt.LoreName{}
	for _, e := range lore {
		byID[e.ID] = e
	}
	taken := map[string]bool{} // one entry describes one place
	type ask struct {
		index int
		place prompt.LoreMatchPlace
	}
	var asks []ask
	for i, n := range names {
		exact, cands := prompt.LoreCandidates(n, lore, prompt.MaxLoreCandidates)
		if exact >= 0 && !taken[lore[exact].ID] {
			e := lore[exact]
			taken[e.ID] = true
			out = append(out, LoreMatch{Index: i, EntryID: e.ID, Title: e.Title, Gist: e.Gist, Name: n, Exact: true})
			continue
		}
		if len(cands) == 0 {
			continue
		}
		p := prompt.LoreMatchPlace{Name: n}
		for _, ci := range cands {
			p.Candidates = append(p.Candidates, lore[ci])
		}
		asks = append(asks, ask{i, p})
	}
	if len(asks) == 0 {
		return out, nil
	}
	if s.settings.llmClient() == nil {
		return nil, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	total := (len(asks) + prompt.LoreMatchBatch - 1) / prompt.LoreMatchBatch
	err = s.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		s.queue.stage(worldID, StageMatchingLore)
		for b := 0; b < total; b++ {
			s.queue.report(EventLoreMatchProgress, LoreMatchProgress{WorldID: worldID, Done: b, Total: total})
			batch := asks[b*prompt.LoreMatchBatch : min(len(asks), (b+1)*prompt.LoreMatchBatch)]
			in := prompt.LoreMatchInput{}
			for _, a := range batch {
				in.Places = append(in.Places, a.place)
			}
			results, err := s.loreMatchCall(ctx, client, worldID, in)
			if err != nil {
				return err
			}
			for _, r := range results {
				e, ok := byID[r.Entry]
				if r.Entry == "" || !ok || taken[e.ID] {
					continue
				}
				taken[e.ID] = true
				out = append(out, LoreMatch{Index: batch[r.Place].index, EntryID: e.ID, Title: e.Title, Gist: e.Gist, Name: r.Name})
			}
		}
		s.queue.report(EventLoreMatchProgress, LoreMatchProgress{WorldID: worldID, Done: total, Total: total})
		return nil
	})
	if err != nil && apperr.CodeOf(err) != apperr.CodeLLMAborted {
		return nil, err
	}
	return out, nil
}

// loreMatchCall runs one batch. An unusable answer matches nothing in the batch.
func (s *ChatService) loreMatchCall(ctx context.Context, client *llm.Client, worldID string, in prompt.LoreMatchInput) ([]prompt.LoreMatchResult, error) {
	msgs, grammar := prompt.BuildLoreMatch(in)
	t := 0.1
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.LoreMatch,
		Messages: msgs, MaxTokens: prompt.LoreMatchMaxTokens,
		Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
	})
	if ctx.Err() != nil {
		return nil, apperr.New(apperr.CodeLLMAborted, "stopped")
	}
	if err != nil {
		return nil, err
	}
	results, err := prompt.ParseLoreMatch(res.Text, in)
	s.capture(capture.Record{Purpose: capture.LoreMatch, WorldID: worldID, MsgIdx: -1, Messages: msgs, Grammar: grammar},
		in, res.Text, results, err)
	if err != nil {
		return nil, nil
	}
	return results, nil
}
