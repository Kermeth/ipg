package app

import (
	"slices"
	"strings"

	"ipg/internal/memory"
	"ipg/internal/store"
)

// A direct question can change the subject. Earlier lines still supply
// context, but their time words shouldn't turn it into a historical query.
func recallFocus(query string) string {
	last := strings.TrimSpace(query[strings.LastIndexByte(query, '\n')+1:])
	if strings.Contains(last, "?") {
		return last
	}
	return query
}

// revisions is local to one speaker and one query. Only a change they
// witnessed in a strictly later window can replace an earlier account.
// Both versions remain in the journal and available for historical queries.
func revisions(events []store.Event, query string) map[string]string {
	if memory.Historical(recallFocus(query)) {
		return nil
	}
	latest := map[memory.Topic]store.Event{}
	replaced := map[string]string{}
	scenes := map[string]bool{}
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Origin != store.OriginChat {
			continue
		}
		key, change := memory.UpdateTopic(e.Text, e.Characters, e.Keywords)
		if key == (memory.Topic{}) {
			continue
		}
		newer, ok := latest[key]
		ok = ok && key.CanReplace(change, e.Clock, newer.Clock)
		if ok && newer.FromIdx > e.ToIdx && !e.Pinned && !e.Edited() {
			replaced[e.ID] = newer.ID
			scenes[e.SceneID] = true
		}
		if !change {
			// Don't apply a single payment to multiple earlier debts.
			delete(latest, key)
		} else if !ok {
			latest[key] = e
		}
	}
	// Use the scene's individual events in place of an automatic summary
	// that could otherwise reintroduce the old fact.
	for _, e := range events {
		if e.Origin == store.OriginSummary && e.SceneID != "" && scenes[e.SceneID] && !e.Pinned {
			replaced[e.ID] = ""
		}
	}
	return replaced
}

// A query about the old terms can still find the correction. Count at most
// one hit per search even if both descriptions matched.
func redirectHits(ids []string, replaced map[string]string) []string {
	if len(replaced) == 0 {
		return ids
	}
	out := ids[:0]
	seen := map[string]bool{}
	for _, id := range ids {
		if newer, ok := replaced[id]; ok {
			id = newer
		}
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// includeContext reserves up to two of the existing recall slots. Keep the
// strongest keyword match even when importance and persistence would bury it.
// The explanation for a match can be a separate fact extracted beside it
// (e.g. the fear in one event and its cause in the preceding one).
func includeContext(ranked []memory.Scored, events []store.Event, allowed map[string]memory.Candidate, player string, limit int) []memory.Scored {
	if limit < 4 {
		return ranked
	}
	anchor := slices.IndexFunc(ranked, func(r memory.Scored) bool { return r.SparseRank == 1 })
	if anchor < 0 {
		return ranked
	}
	id := ranked[anchor].ID
	// Preserve the scores in Debug, changing only which events get a slot.
	if anchor >= limit {
		moveHit(ranked, anchor, limit-1)
		anchor = limit - 1
	}
	i := slices.IndexFunc(events, func(e store.Event) bool { return e.ID == id })
	if i < 0 || !events[i].Persist || events[i].WindowID == "" {
		return ranked
	}
	for _, j := range []int{i - 1, i + 1} {
		if j < 0 || j >= len(events) {
			continue
		}
		e := events[j]
		if _, ok := allowed[e.ID]; !ok || !e.Persist || e.WindowID != events[i].WindowID || e.Kind != events[i].Kind {
			continue
		}
		if !slices.ContainsFunc(e.Characters, func(name string) bool {
			return !strings.EqualFold(name, player) && slices.Contains(events[i].Characters, name)
		}) {
			continue
		}
		at := slices.IndexFunc(ranked, func(r memory.Scored) bool { return r.ID == e.ID })
		if at < 0 {
			at = len(ranked)
			ranked = append(ranked, memory.Scored{ID: e.ID})
		}
		if at >= limit {
			if anchor == limit-1 {
				moveHit(ranked, anchor, anchor-1)
				anchor--
			}
			moveHit(ranked, at, anchor+1)
		}
		break
	}
	return ranked
}

func moveHit(hits []memory.Scored, from, to int) {
	hit := hits[from]
	copy(hits[to+1:from+1], hits[to:from])
	hits[to] = hit
}
