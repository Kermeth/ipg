package app

import (
	"context"
	"slices"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// A new scene may need what the world does not have yet: somewhere the map lacks, or somebody
// with no card. A scene card may say so, and the player's own wish is read for it by one call
// (BuildSceneWish). Before the scene begins, the place is drawn on the map beside the place it
// lies near (from its lore entry when one describes it), and each newcomer is invented by the
// same call that invents a character from an idea, stored, and joins the scene. Their looks
// are drafted once the narrator has written the opening.

// leavesTheMap is how many minutes away a new place has to be from one that lies in another to
// be outside that other: a mill two hours from the kitchen is not in the apartment.
const leavesTheMap = 30

// maxSceneNewcomers bounds the people a new scene invents, whatever the screen sends.
const maxSceneNewcomers = prompt.MaxWishNewcomers

// growScene applies what a choice brings that the world lacks, inside NewScene's queue job:
// it reads the player's wish when asked to, draws a new place and invents the newcomers.
// It returns the choice with the place and the newcomers' names filled in, and the new
// characters' ids. A wish never decides the company (wishCompany); a failed reading keeps
// the place here; a newcomer who cannot be invented is left out.
func (s *ChatService) growScene(ctx context.Context, sc scene, choice SceneChoice) (SceneChoice, []string, error) {
	client := s.settings.llmClient()
	pitch := strings.TrimSpace(choice.Pitch)
	if choice.ReadWish && pitch != "" {
		// The player chose the company on the screen; the wish only adds whoever it names.
		picked := choice.With
		if client != nil {
			var err error
			if choice, err = s.readWish(ctx, client, sc, choice); err != nil {
				return choice, nil, err
			}
		}
		choice.With = wishCompany(picked, pitch, sc.cast)
	}
	if np := choice.NewPlace; np != nil && strings.TrimSpace(np.Name) != "" {
		name, err := s.addScenePlace(ctx, sc, *np)
		if err != nil {
			return choice, nil, err
		}
		choice.Place = name
	}
	if len(choice.Newcomers) == 0 || client == nil {
		return choice, nil, nil
	}
	dest := sc.open.LocationID
	if p := strings.TrimSpace(choice.Place); p != "" {
		locs, err := s.st.Locations(ctx, sc.world.ID)
		if err != nil {
			return choice, nil, codedStorageErr(err)
		}
		if l, ok := findPlace(locs, p, dest); ok {
			dest = l.ID
		}
	}
	mentioned, _ := s.st.Suggestions(ctx, sc.world.ID)
	places := s.placeNames(ctx, sc.world.ID)
	var ids []string
	for i, n := range choice.Newcomers {
		if i >= maxSceneNewcomers {
			break
		}
		name := clipRunes(strings.TrimSpace(n.Name), 40)
		if name == "" || prompt.SameName(name, sc.player.Name) {
			continue
		}
		if inCast(name, sc.cast) {
			choice.With = append(choice.With, name)
			continue
		}
		// Somebody the story knows only by a role ("the innkeeper at the Rusty Anchor") is
		// invented with a name of their own and keeps the role.
		role, roleOK := roleNewcomer(mentioned, name, places)
		if roleOK {
			if c, ok := castByRole(sc.cast, role.Role, place{role.LocationID, places[role.LocationID]}); ok {
				choice.With = append(choice.With, c.Name)
				continue
			}
		}
		idea := strings.Join(nonBlank(clipRunes(n.Idea, 300), "They come into the story in this scene: "+clipRunes(pitch, 700)), "\n")
		known := s.knownAbout(ctx, sc.world.ID, sc.player.ID, name)
		wished := name
		if roleOK {
			wished = ""
			idea = "The story calls them \"" + suggestionLabel(role, places) + "\" and has not named them yet, so give them a name of their own, " +
				"starting with the letter " + nameInitial() + ".\n" + idea
			known = s.knownAboutRole(ctx, sc.world.ID, sc.player.ID, role.Role, place{role.LocationID, places[role.LocationID]})
		}
		if len(known) > 0 {
			idea += "\nWhat the story has already told of them: " + strings.Join(known, " ")
		}
		c, err := s.conceiveIn(ctx, client, sc, ConceiveRequest{Idea: idea, Name: wished, PlaceID: dest}, nil)
		if ctx.Err() != nil {
			return choice, ids, apperr.New(apperr.CodeLLMAborted, "stopped")
		}
		if err != nil {
			continue
		}
		if roleOK {
			c.Fields.Role = roleWithPlace(role, places)
		}
		ch, err := s.storeConceived(ctx, sc.world.ID, c)
		if err != nil {
			return choice, ids, err
		}
		if roleOK {
			if err := s.rememberRole(ctx, sc.world.ID, ch.ID, role); err != nil {
				return choice, ids, err
			}
			_ = s.st.SetSuggestionStatus(ctx, role.ID, "added")
		}
		ids = append(ids, ch.ID)
		choice.With = append(choice.With, ch.Name)
		for _, g := range mentioned {
			if g.Kind == "person" && (prompt.SameName(g.Name, name) || prompt.SameName(g.Name, ch.Name)) {
				_ = s.st.SetSuggestionStatus(ctx, g.ID, "added")
			}
		}
		// The next newcomer is invented knowing this one.
		if next, err := s.load(ctx, sc.world.ID); err == nil {
			sc = next
		}
	}
	return choice, ids, nil
}

// wishCompany is who a scene begun from the player's wish opens with: everyone the player
// picked, then anyone of the cast the wish names (whole name or first name), whatever the
// model read: left to the model, people the wish named were dropped (the user's report).
func wishCompany(picked []string, wish string, cast []store.Character) []string {
	out := slices.Clone(picked)
	for _, c := range cast {
		if c.IsPlayer || slices.ContainsFunc(out, func(n string) bool { return strings.EqualFold(strings.TrimSpace(n), c.Name) }) {
			continue
		}
		first := strings.Fields(c.Name)
		if prompt.NamedIn(wish, c.Name) || (len(first) > 1 && prompt.NamedIn(wish, first[0])) {
			out = append(out, c.Name)
		}
	}
	return out
}

// readWish reads the player's own wish into the place, company and anything new the scene
// needs; the time stays the one the player chose.
func (s *ChatService) readWish(ctx context.Context, client *llm.Client, sc scene, choice SceneChoice) (SceneChoice, error) {
	in, err := s.sceneCardsInput(ctx, sc, choice.Pitch)
	if err != nil {
		return choice, err
	}
	s.queue.stage(sc.world.ID, StageSetting)
	msgs, grammar := prompt.BuildSceneWish(in)
	cctx, cancel := context.WithTimeout(ctx, setupTimeout)
	defer cancel()
	t := 0.5
	res, err := client.Chat(cctx, llm.ChatRequest{Purpose: capture.SceneWish,
		Messages: msgs, MaxTokens: prompt.SceneWishMaxTokens,
		Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
	})
	if ctx.Err() != nil {
		return choice, apperr.New(apperr.CodeLLMAborted, "stopped")
	}
	if err != nil {
		return choice, nil
	}
	card, ok := prompt.ParseSceneWish(res.Text, in)
	s.capture(capture.Record{Purpose: capture.SceneWish, WorldID: sc.world.ID, MsgIdx: lastIdx(sc.msgs),
		Messages: msgs, Grammar: grammar}, in, res.Text, card, nil)
	if ok {
		choice.Place, choice.NewPlace, choice.With, choice.Newcomers = card.Place, card.NewPlace, card.With, card.Newcomers
	}
	return choice, nil
}

// addScenePlace draws a new scene's place on the map and returns its name. A place already on
// the map under that name (or one of its lore entry's names) is that place; a lore entry that
// describes it gives the place its text and link, as when the map grows from lore. One inside
// another is drawn on that place's map, and only what that place holds counts as already there.
// Any other lies beside the place it is near (else here), on the same map, unless it is a real
// journey away: then it is out on the world's own. A way of the given minutes joins it. It
// belongs to no message, so no regeneration takes it off; the user may delete it.
func (s *ChatService) addScenePlace(ctx context.Context, sc scene, np prompt.NewPlace) (string, error) {
	worldID := sc.world.ID
	name := clipRunes(strings.Join(strings.Fields(np.Name), " "), 60)
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return "", codedStorageErr(err)
	}
	here := sc.open.LocationID
	tree := store.PlaceTree(locs)
	labels := map[string]string{}
	for _, l := range labelled(locs) {
		labels[l.ID] = l.Name
	}
	holder, within := findPlace(locs, np.Inside, here)
	if within {
		if strings.EqualFold(name, holder.Name) {
			return labels[holder.ID], nil
		}
		for _, l := range locs {
			if l.ParentID == holder.ID && strings.EqualFold(name, l.Name) {
				return labels[l.ID], nil
			}
		}
	} else if l, ok := findPlace(locs, name, here); ok {
		return labels[l.ID], nil
	}
	var entry *store.PlaceEntry
	if entries, err := s.st.PlaceEntries(ctx, worldID); err == nil {
		for i, e := range entries {
			if strings.EqualFold(strings.TrimSpace(e.PlaceName), name) ||
				slices.ContainsFunc(e.Keys, func(k string) bool { return strings.EqualFold(strings.TrimSpace(k), name) }) {
				entry = &entries[i]
				break
			}
		}
	}
	about, loreID := clipRunes(strings.TrimSpace(np.About), 400), ""
	if entry != nil {
		if l, ok := findByNames(outermostNames(locs), *entry); ok {
			if !within || tree.Holds(holder.ID, l.ID) {
				return labels[l.ID], nil
			}
			entry = nil // the lore's place of that name is another one
		}
	}
	if entry != nil {
		if n := strings.TrimSpace(entry.PlaceName); n != "" {
			name = n
		}
		about, loreID = entry.Content, entry.ID
	}
	var near *store.Location
	if l, ok := findPlace(locs, np.Near, here); ok {
		near = &l
	} else if sc.location != nil {
		near = sc.location
	}
	minutes, parent := np.Minutes, ""
	switch {
	case within:
		parent = holder.ID
		if near == nil || near.ID == holder.ID || !tree.Holds(holder.ID, near.ID) {
			near = &holder
		}
		if minutes <= 0 {
			minutes = prompt.DefaultInsideMinutes
		}
	default:
		if minutes <= 0 {
			minutes = prompt.DefaultNewPlaceMinutes
		}
		if near != nil && minutes < leavesTheMap {
			parent = near.ParentID
		} else if near != nil {
			// The journey starts from the outermost place, not from a room in it.
			root := tree.Root(near.ID)
			for i, l := range locs {
				if l.ID == root {
					near = &locs[i]
				}
			}
		}
	}
	var nearPts []world.Point
	if near != nil {
		if p := drawnOn(locs, parent, near.ID); p != nil {
			nearPts = []world.Point{*p}
		}
	}
	pt := world.Place(prompt.CompassKey(np.Dir), nearPts, nil, pointsOn(locs, parent), name)
	loc, err := s.st.CreateLocationIn(ctx, worldID, parent, name, about, pt.X, pt.Y, loreID, "")
	if err != nil {
		return "", codedStorageErr(err)
	}
	if near != nil {
		if err := s.st.Connect(ctx, worldID, loc.ID, near.ID, min(minutes, prompt.MaxNewPlaceMinutes)); err != nil {
			return "", codedStorageErr(err)
		}
	}
	if entry != nil {
		_ = s.st.SetMapState(ctx, entry.ID, "added")
	}
	s.resolvePlaceSuggestion(ctx, worldID, loc.Name)
	s.queue.report(EventMap, MapUpdated{WorldID: worldID, Added: []string{loc.Name}})
	for _, l := range labelled(append(locs, loc)) {
		if l.ID == loc.ID {
			return l.Name, nil
		}
	}
	return loc.Name, nil
}
