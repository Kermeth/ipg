package app

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// Presence and position are kept in step: a character present in a scene is at the scene's
// location, and one who leaves it goes offstage. A scene with no location (no map yet) leaves
// positions alone.

// joinScene brings a character into a scene and puts them where it is.
func joinScene(ctx context.Context, st *store.Store, worldID string, sc store.Scene, characterID string) error {
	if err := st.SetPresence(ctx, worldID, sc.ID, characterID, true); err != nil {
		return err
	}
	if sc.LocationID != "" {
		return st.SetCharacterLocation(ctx, characterID, sc.LocationID)
	}
	return nil
}

// leaveScene sends a character out of a scene, offstage.
func leaveScene(ctx context.Context, st *store.Store, worldID string, sc store.Scene, characterID string) error {
	if err := st.SetPresence(ctx, worldID, sc.ID, characterID, false); err != nil {
		return err
	}
	if sc.LocationID != "" {
		return st.SetCharacterLocation(ctx, characterID, "")
	}
	return nil
}

// edgesOf turns stored connections into graph edges.
func edgesOf(conns []store.Connection) []world.Edge {
	out := make([]world.Edge, len(conns))
	for i, c := range conns {
		out[i] = world.Edge{A: c.A, B: c.B, Minutes: c.Minutes}
	}
	return out
}

// Destination is somewhere the player could go from the current scene.
type Destination struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Minutes is the quickest journey there; meaningless when Reachable is false.
	Minutes   int  `json:"minutes"`
	Reachable bool `json:"reachable"`
	// Adjacent is true when one way leads straight there.
	Adjacent bool `json:"adjacent"`
}

// destinations lists every other location, reachable ones first by journey time.
func destinations(here string, locs []store.Location, conns []store.Connection) []Destination {
	edges := edgesOf(conns)
	dist := map[string]int{}
	if here != "" {
		dist = world.Distances(here, edges)
	}
	adjacent := map[string]bool{}
	for _, n := range world.Neighbours(here, edges) {
		adjacent[n.ID] = true
	}
	out := []Destination{}
	for _, l := range locs {
		if l.ID == here {
			continue
		}
		d, ok := dist[l.ID]
		out = append(out, Destination{ID: l.ID, Name: l.Name, Minutes: d, Reachable: ok, Adjacent: adjacent[l.ID]})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Reachable != b.Reachable {
			return a.Reachable
		}
		if a.Reachable && a.Minutes != b.Minutes {
			return a.Minutes < b.Minutes
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return out
}

// exitsOf lists the ways on from a location for the prompt, quickest first.
// Each says which way it lies on the map, as the user sees it.
func exitsOf(here string, locs []store.Location, conns []store.Connection) []prompt.Exit {
	byID := map[string]store.Location{}
	for _, l := range locs {
		byID[l.ID] = l
	}
	from, placed := byID[here]
	var out []prompt.Exit
	for _, n := range world.Neighbours(here, edgesOf(conns)) {
		if to, ok := byID[n.ID]; ok {
			e := prompt.Exit{Name: to.Name, Minutes: n.Minutes, Took: world.Duration(n.Minutes)}
			if placed {
				e.Dir = world.Compass(from.X, from.Y, to.X, to.Y)
			}
			out = append(out, e)
		}
	}
	return out
}

// locateScene gives a scene with no location one, without a journey: the player and everyone
// present are there now, and whoever lives there joins. It returns the scene as located.
func locateScene(ctx context.Context, st *store.Store, worldID string, open store.Scene, playerID string,
	present []string, chars []store.Character, locationID string) (store.Scene, error) {
	if err := st.SetSceneLocation(ctx, open.ID, locationID); err != nil {
		return open, err
	}
	open.LocationID = locationID
	if err := st.SetCharacterLocation(ctx, playerID, locationID); err != nil {
		return open, err
	}
	for _, id := range present {
		if err := st.SetCharacterLocation(ctx, id, locationID); err != nil {
			return open, err
		}
	}
	for _, c := range chars {
		if !c.IsPlayer && c.LocationID == locationID {
			if err := joinScene(ctx, st, worldID, open, c.ID); err != nil {
				return open, err
			}
		}
	}
	return open, nil
}

// Travel takes the player to a location. Companions (present characters) go along; everyone
// else present stays where they were, and whoever is at the destination is there to meet
// them. The scene ends and a new one opens, story time moves on by the quickest journey (none
// if no way leads there), and a line in the transcript marks the move.
//
// When the current scene has no location yet, this only says where it is: no new scene, no
// time, no line. That is how a chat begun before the map gets placed on it.
func (s *ChatService) Travel(ctx context.Context, worldID, locationID string, companions []string) (ChatView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return ChatView{}, err
	}
	dest, err := s.st.Location(ctx, locationID)
	if err != nil || dest.WorldID != worldID {
		return ChatView{}, apperr.New(apperr.CodeNotFound, "location not in world")
	}
	player, err := ensurePlayer(ctx, s.st, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	open, err := s.st.OpenScene(ctx, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	if open.LocationID == locationID {
		return ChatView{}, apperr.New(apperr.CodeInvalidInput, "already there")
	}
	if err := s.st.ClearPendingRoll(ctx, worldID); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	present, err := s.st.PresentIDs(ctx, open.ID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	chars, err := s.st.Characters(ctx, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}

	if open.LocationID == "" {
		if _, err := locateScene(ctx, s.st, worldID, open, player.ID, present, chars, locationID); err != nil {
			return ChatView{}, codedStorageErr(err)
		}
		return s.View(ctx, worldID)
	}

	conns, err := s.st.Connections(ctx, worldID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	minutes := max(world.Distance(open.LocationID, locationID, edgesOf(conns)), 0)

	going := map[string]bool{}
	isPresent := map[string]bool{}
	for _, id := range present {
		isPresent[id] = true
	}
	for _, id := range companions {
		if isPresent[id] {
			going[id] = true
		}
	}

	next, err := s.st.StartScene(ctx, worldID, locationID)
	if err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	if minutes > 0 {
		if err := s.st.AdvanceClock(ctx, worldID, minutes); err != nil {
			return ChatView{}, codedStorageErr(err)
		}
	}
	if err := s.st.SetCharacterLocation(ctx, player.ID, locationID); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	var withNames, metNames []string
	for _, c := range chars {
		switch {
		case c.IsPlayer:
		case going[c.ID]:
			withNames = append(withNames, c.Name)
			if err := joinScene(ctx, s.st, worldID, next, c.ID); err != nil {
				return ChatView{}, codedStorageErr(err)
			}
		case isPresent[c.ID]:
			// Left behind: they stay where the old scene was.
			if err := s.st.SetCharacterLocation(ctx, c.ID, open.LocationID); err != nil {
				return ChatView{}, codedStorageErr(err)
			}
		case c.LocationID == locationID:
			metNames = append(metNames, c.Name)
			if err := joinScene(ctx, s.st, worldID, next, c.ID); err != nil {
				return ChatView{}, codedStorageErr(err)
			}
		}
	}
	line := travelLine(player.Name, dest.Name, withNames, metNames, minutes)
	if _, err := s.st.AppendMessage(ctx, store.NewMessage{
		WorldID: worldID, SceneID: next.ID, Role: store.RoleSystem, Swipes: []string{line},
	}); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	// The narrator's arrival opens the new scene as NewScene's openings do (arrivalOf):
	// asked for a plain reply over a history that ends in the old place, a small model went
	// on describing the marsh at the tavern, and the tracker pass followed it.
	from := ""
	if old, err := s.st.Location(ctx, open.LocationID); err == nil {
		from = old.Name
	}
	elapsed := ""
	if minutes > 0 {
		elapsed = world.Duration(minutes)
	}
	kept, _ := json.Marshal(scenePitch{Scene: next.ID, Pitch: arrivalPitch(player.Name, from, dest.Name, withNames, metNames), Elapsed: elapsed})
	if err := s.st.SetSetting(ctx, scenePitchKey(worldID), string(kept)); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	if sc, err := s.load(ctx, worldID); err == nil {
		s.announceScene(ctx, sc, SceneKindTravel, "", minutes)
	}
	// The scene that ended is remembered whatever is left of it.
	s.scheduleBackground(worldID)
	return s.View(ctx, worldID)
}

// arrivalPitch is what the narrator's arrival opens on, in English like every prompt.
func arrivalPitch(player, from, dest string, with, met []string) string {
	s := player + " has just arrived at " + dest
	if len(with) > 0 {
		s = player + " and " + andList(with) + " have just arrived at " + dest
	}
	if from != "" {
		s += ", leaving " + from + " behind"
	}
	s += "."
	switch len(met) {
	case 0:
	case 1:
		s += " " + met[0] + " is already here."
	default:
		s += " " + andList(met) + " are already here."
	}
	return s
}

// travelLine is the transcript's record of a journey, in English like every prompt.
func travelLine(player, dest string, with, met []string, minutes int) string {
	s := player + " travelled to " + dest
	if len(with) > 0 {
		s += " with " + andList(with)
	}
	if minutes > 0 {
		s += ", taking " + world.Duration(minutes)
	}
	s += "."
	switch len(met) {
	case 0:
	case 1:
		s += " " + met[0] + " is here."
	default:
		s += " " + andList(met) + " are here."
	}
	return s
}

func andList(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// ClockInput sets the story time by hand.
type ClockInput struct {
	Day    int `json:"day"`
	Hour   int `json:"hour"`
	Minute int `json:"minute"`
	// CalendarStart is the date of day 1 (YYYY-MM-DD), or "" for numbered days.
	CalendarStart string `json:"calendarStart"`
}

// SetClock sets the story time and calendar.
func (s *ChatService) SetClock(ctx context.Context, worldID string, in ClockInput) (ChatView, error) {
	if in.Day < 1 || in.Hour < 0 || in.Hour > 23 || in.Minute < 0 || in.Minute > 59 {
		return ChatView{}, apperr.New(apperr.CodeInvalidInput, "time out of range")
	}
	start := strings.TrimSpace(in.CalendarStart)
	if _, err := world.ParseDate(start); err != nil {
		return ChatView{}, apperr.New(apperr.CodeInvalidInput, "%v", err)
	}
	minutes := (in.Day-1)*world.MinutesPerDay + in.Hour*60 + in.Minute
	if err := s.st.SetClock(ctx, worldID, minutes, start); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// AdvanceClock moves story time on by minutes (back, if negative).
func (s *ChatService) AdvanceClock(ctx context.Context, worldID string, minutes int) (ChatView, error) {
	if err := s.st.AdvanceClock(ctx, worldID, minutes); err != nil {
		return ChatView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// notHere names the cast the player knows who are not in the scene, for the story prompt: the
// ones who have been in a scene, latest first, then the ones the trackers hold a relation for,
// at most prompt.MaxNotHere. It never says where they are (the meanwhile pass must not leak).
// Best effort: a failed read leaves the line out.
func (s *ChatService) notHere(ctx context.Context, sc scene) []string {
	seen, err := s.st.LastSeen(ctx, sc.world.ID)
	if err != nil {
		return nil
	}
	type cand struct {
		name string
		last int
	}
	var cands []cand
	for _, c := range sc.cast {
		if c.IsPlayer || isPresent(sc.present, c.ID) {
			continue
		}
		last, met := seen[c.ID]
		st := stateOf(sc.states, c.ID)
		if !met && st.Relation == "" && st.Closeness == 0 {
			continue
		}
		if !met {
			last = -1
		}
		cands = append(cands, cand{c.Name, last})
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].last > cands[j].last })
	var out []string
	for _, c := range cands {
		if len(out) == prompt.MaxNotHere {
			break
		}
		out = append(out, c.name)
	}
	return out
}
