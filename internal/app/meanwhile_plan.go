package app

import (
	"context"
	"slices"
	"sort"
	"strings"

	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// socialFollowUps lets a pass follow up one incident between two absent
// people (docs/design/offstage.md). A variable so tests can compare both.
var socialFollowUps = true

type meanwhilePlan struct {
	input    prompt.MeanwhileInput
	byName   map[string]store.Character
	placeID  map[string]string
	audience []string
	evidence []store.Event
}

// planMeanwhile chooses the audience before selecting any private context.
// The private, social and ordinary variants share the same scene mark,
// generation budget and idle queue.
func (s *ChatService) planMeanwhile(ctx context.Context, sc scene, markClock int) (meanwhilePlan, error) {
	var plan meanwhilePlan
	w := sc.world
	in := &plan.input
	in.WorldName, in.WorldDescription, in.PlayerName, in.Now = w.Name, w.Description, sc.player.Name, sc.clock.String()
	in.WorldRules = w.Rules
	if markClock >= 0 && w.Clock > markClock {
		in.Elapsed = world.Duration(w.Clock - markClock)
	}
	names := map[string]int{}
	for _, c := range sc.cast {
		names[strings.ToLower(c.Name)]++
	}
	var away []store.Character
	for _, c := range sc.cast {
		if c.IsPlayer || isPresent(sc.present, c.ID) || c.LocationID != "" && c.LocationID == sc.open.LocationID {
			continue
		}
		// A name in a model answer must resolve to exactly one character.
		if c.Name != "" && names[strings.ToLower(c.Name)] == 1 {
			away = append(away, c)
		}
	}
	events, err := s.st.Events(ctx, w.ID)
	if err != nil {
		return plan, err
	}
	dirty := map[string]bool{}
	for _, win := range sc.windows {
		if win.Dirty {
			dirty[win.ID] = true
		}
	}
	// Pending re-extraction is not evidence, but it can still settle an
	// older incident.
	pending := slices.Clone(events)
	events = slices.DeleteFunc(events, func(e store.Event) bool { return dirty[e.WindowID] })
	if in.Elapsed != "" && len(away) > 0 {
		away, err = s.chooseOffstage(ctx, w.ID, away, events, pending, dirty, &plan)
		if err != nil {
			return plan, err
		}
	}
	if !in.Focused() {
		in.Rumour, in.Threads, err = s.wantSeed(ctx, w.ID)
		if err != nil {
			return plan, err
		}
		lastSeen := map[string]int{}
		for _, e := range events {
			for _, id := range e.Witnesses {
				lastSeen[id] = max(lastSeen[id], e.ToIdx+1)
			}
		}
		sort.SliceStable(away, func(i, j int) bool { return lastSeen[away[i].ID] > lastSeen[away[j].ID] })
		away = away[:min(len(away), prompt.MaxOffstage)]
	}
	locs, err := s.st.Locations(ctx, w.ID)
	if err != nil {
		return plan, err
	}
	conns, err := s.st.Connections(ctx, w.ID)
	if err != nil {
		return plan, err
	}
	keep := map[string]bool{}
	for _, c := range away {
		keep[c.LocationID] = true
	}
	locs = labelled(locs)
	listed := map[string]bool{}
	for _, l := range listedPlaces(locs, conns, sc.open.LocationID, keep) {
		listed[l.ID] = true
	}
	places := map[string]string{}
	placeCount := map[string]int{}
	plan.placeID = map[string]string{}
	for _, l := range locs {
		places[l.ID] = l.Name
		placeCount[strings.ToLower(l.Name)]++
	}
	for _, l := range locs {
		// If another location has the same name, a proposed move could
		// resolve to the player's scene even when its ID was excluded.
		if placeCount[strings.ToLower(l.Name)] != 1 {
			if !in.Focused() {
				// Equal display names do not prove co-location.
				delete(places, l.ID)
			}
			continue
		}
		plan.placeID[strings.ToLower(l.Name)] = l.ID
		if !listed[l.ID] {
			continue
		}
		if !in.Focused() && l.ID != sc.open.LocationID {
			in.Places = append(in.Places, l.Name)
		}
		if in.Rumour {
			in.RumourPlaces = append(in.RumourPlaces, l.Name)
		}
	}

	plan.byName = map[string]store.Character{}
	var audience []string
	for _, c := range away {
		plan.byName[c.Name] = c
		audience = append(audience, c.ID)
		in.Characters = append(in.Characters, prompt.Offstage{
			Name: c.Name, Description: c.Description, Where: places[c.LocationID],
		})
	}
	for _, c := range sc.cast {
		if !slices.Contains(audience, c.ID) {
			in.Excluded = append(in.Excluded, c.Name)
		}
	}
	// A rumour can reach the player. A model asked to generate one can
	// only read evidence the player also knows. The parser can still check
	// a proposed rumour against journal text omitted from the request.
	if in.Rumour {
		audience = append(audience, sc.player.ID)
	}
	if len(away) > 0 {
		plan.audience = audience
		if !in.Social {
			plan.evidence = meanwhileFacts(events, audience)
		}
		var recent []string
		for _, e := range plan.evidence {
			recent = append(recent, clipText(e.Text, prompt.MaxEventText))
		}
		if len(away) == 1 {
			in.Characters[0].Recent = recent
		} else {
			in.Shared = recent
		}
	}
	return plan, nil
}

// Rotate independently of recent mentions. Otherwise a private action
// could keep putting its own author back at the front of the list.
func (s *ChatService) chooseOffstage(ctx context.Context, worldID string, away []store.Character, events, pending []store.Event, dirty map[string]bool, p *meanwhilePlan) ([]store.Character, error) {
	n, err := s.st.EndedSceneCount(ctx, worldID)
	if err != nil {
		return nil, err
	}
	turn := max(0, n-1)
	// Reserve every other transition for ordinary activity and rumours.
	if turn%2 != 0 {
		return away, nil
	}
	round := turn / 2
	var pair []store.Character
	var incident *store.Event
	if socialFollowUps {
		pair, incident = socialIncident(away, pending, dirty)
	}
	// When both have work, alternate who gets the one generation.
	if incident == nil || round%2 == 0 {
		opts := loadGrowthOptions(ctx, s.st)
		if opts.On && opts.Wants {
			wants, err := s.st.LiveWants(ctx, worldID)
			if err != nil {
				return nil, err
			}
			if actor, goal := offstageGoal(away, events, wants, round); goal != "" {
				p.input.Goal = goal
				return []store.Character{actor}, nil
			}
		}
	}
	if incident != nil {
		p.input.Social = true
		p.evidence = []store.Event{*incident}
		return pair, nil
	}
	return away, nil
}

func offstageGoal(away []store.Character, events []store.Event, wants map[string]string, round int) (store.Character, string) {
	if len(wants) == 0 {
		return store.Character{}, ""
	}
	// A step can change the situation without proving the goal is complete.
	// Wait for new witnessed story evidence before pursuing it again. Other
	// generated developments cannot keep advancing the goal by themselves.
	acted := map[string]bool{}
	for _, e := range events {
		for _, id := range e.Witnesses {
			switch {
			case e.Origin == store.OriginMeanwhile && e.Kind == "action":
				acted[id] = true
			case e.Origin == store.OriginChat || e.Origin == store.OriginManual:
				delete(acted, id)
			}
		}
	}
	var owners []store.Character
	for _, c := range away {
		if !acted[c.ID] && strings.TrimSpace(wants[c.ID]) != "" {
			owners = append(owners, c)
		}
	}
	if len(owners) == 0 {
		return store.Character{}, ""
	}
	actor := owners[round%len(owners)]
	return actor, clipText(wants[actor.ID], prompt.MaxWantText)
}

// socialIncident picks a recent witnessed change between two direct
// participants, using their IDs and actual location before any movement.
// A later interaction closes the earlier one for this pair only, even when
// it involved more people: a reconciliation the player joined still counts.
// An event in a dirty window closes its pairs but never qualifies itself.
func socialIncident(away []store.Character, events []store.Event, dirty map[string]bool) ([]store.Character, *store.Event) {
	if len(away) < 2 {
		return nil, nil
	}
	byName := map[string]store.Character{}
	for _, c := range away {
		if c.LocationID != "" {
			byName[strings.ToLower(c.Name)] = c
		}
	}
	seen := map[[2]string]bool{}
	for i := len(events) - 1; i >= 0; i-- {
		e := &events[i]
		if e.Kind != "relationship" && e.Kind != "conflict" {
			continue
		}
		// The away characters this event involved who also witnessed it.
		var involved []store.Character
		for _, name := range e.Characters {
			c, ok := byName[strings.ToLower(strings.TrimSpace(name))]
			if ok && slices.Contains(e.Witnesses, c.ID) &&
				!slices.ContainsFunc(involved, func(x store.Character) bool { return x.ID == c.ID }) {
				involved = append(involved, c)
			}
		}
		fresh := false
		for x := range involved {
			for y := x + 1; y < len(involved); y++ {
				a, b := involved[x].ID, involved[y].ID
				key := [2]string{min(a, b), max(a, b)}
				if !seen[key] {
					seen[key], fresh = true, true
				}
			}
		}
		if !fresh || dirty[e.WindowID] || len(e.Characters) != 2 || len(involved) != 2 {
			continue
		}
		a, b := involved[0], involved[1]
		if a.LocationID != b.LocationID || (e.Origin != store.OriginChat && e.Origin != store.OriginManual) ||
			e.Importance < 5 || !prompt.NamedIn(e.Text, a.Name) || !prompt.NamedIn(e.Text, b.Name) {
			continue
		}
		return []store.Character{a, b}, e
	}
	return nil, nil
}

// meanwhileFacts takes the latest events all potential readers witnessed.
// A mention in the text or the characters list is never evidence of presence.
func meanwhileFacts(events []store.Event, audience []string) []store.Event {
	var facts []store.Event
	for i := len(events) - 1; i >= 0 && len(facts) < meanwhileRecent; i-- {
		e := events[i]
		if !slices.ContainsFunc(audience, func(id string) bool { return !slices.Contains(e.Witnesses, id) }) {
			facts = append(facts, e)
		}
	}
	slices.Reverse(facts)
	return facts
}

// current runs under the write transaction. Changing the player or
// editing a card, goal or memory can happen while the model is thinking.
func (p meanwhilePlan) current(ctx context.Context, tx *store.Store, sc scene) (bool, error) {
	player, err := tx.Player(ctx, sc.world.ID)
	if err != nil || player.ID != sc.player.ID || player.Name != sc.player.Name {
		return false, err
	}
	present, err := tx.PresentIDs(ctx, sc.sceneID)
	if err != nil {
		return false, err
	}
	for _, then := range p.byName {
		now, err := tx.Character(ctx, then.ID)
		if err == store.ErrNotFound {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if now.IsPlayer || slices.Contains(present, now.ID) || now.Name != then.Name ||
			now.LocationID != then.LocationID || now.Description != then.Description {
			return false, nil
		}
	}
	for _, e := range p.evidence {
		if ok, err := tx.EventStillKnown(ctx, e.ID, e.Text, p.audience); err != nil || !ok {
			return false, err
		}
	}
	if p.input.Goal != "" {
		opts := loadGrowthOptions(ctx, tx)
		if !opts.On || !opts.Wants {
			return false, nil
		}
		wants, err := tx.LiveWants(ctx, sc.world.ID)
		if err != nil {
			return false, err
		}
		actor := p.byName[p.input.Characters[0].Name]
		return clipText(wants[actor.ID], prompt.MaxWantText) == p.input.Goal, nil
	}
	return true, nil
}
