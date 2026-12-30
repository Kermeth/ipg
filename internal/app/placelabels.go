package app

import (
	"slices"
	"sort"
	"strings"

	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// maxListedPlaces caps the places a prompt lists: a map with rooms in it soon has more than a
// small context has room for, and nearly all of them are beside the point.
const maxListedPlaces = 24

// maxPlaceName caps the name of a place a model or the user's idea made.
const maxPlaceName = 60

// maxExits caps the ways on a story prompt lists, the quickest first.
const maxExits = 8

// maxContainerAbout caps what the story prompt says of the place the scene's place is in.
const maxContainerAbout = 200

// labelled returns the places with a name of their own each. A name only one place has stays as
// it is; the kitchens of two apartments become "Kitchen (Apartment 1)" and "Kitchen (Apartment
// 2)", with as much of what they lie in as it takes. Every name a model reads, or answers with,
// comes from here: a plain name would resolve to whichever kitchen came last. Two places of one
// name on the world's own map cannot be told apart and keep it. Never store a labelled name.
func labelled(locs []store.Location) []store.Location {
	out := append([]store.Location(nil), locs...)
	tree := store.PlaceTree(locs)
	name := map[string]string{}
	groups := map[string][]int{}
	for i, l := range locs {
		name[l.ID] = l.Name
		k := strings.ToLower(l.Name)
		groups[k] = append(groups[k], i)
	}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		for depth, more := 1, true; more; depth++ {
			more = false
			seen := map[string]bool{}
			clash := false
			for _, i := range g {
				chain := tree.Chain(locs[i].ID)[1:]
				if len(chain) > depth {
					chain, more = chain[:depth], true
				}
				in := make([]string, len(chain))
				for j, id := range chain {
					in[j] = name[id]
				}
				out[i].Name = locs[i].Name
				if len(in) > 0 {
					out[i].Name += " (" + strings.Join(in, ", ") + ")"
				}
				k := strings.ToLower(out[i].Name)
				clash = clash || seen[k]
				seen[k] = true
			}
			if !clash {
				break
			}
		}
	}
	return out
}

// findPlace is the place a name means: the one so labelled, else one of that plain name, the
// one on the same map as here (or inside it) before another. locs are as stored.
func findPlace(locs []store.Location, name, here string) (store.Location, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return store.Location{}, false
	}
	for i, l := range labelled(locs) {
		if strings.EqualFold(l.Name, name) {
			return locs[i], true
		}
	}
	tree := store.PlaceTree(locs)
	best, found := store.Location{}, false
	for _, l := range locs {
		if !strings.EqualFold(l.Name, name) {
			continue
		}
		if here != "" && (l.ParentID == here || l.ParentID == tree[here]) {
			return l, true
		}
		if !found {
			best, found = l, true
		}
	}
	return best, found
}

// listedPlaces is what a prompt lists of the map: all of it while it is small, else the nearest
// by journey from here (the outermost first when the story is nowhere yet). Places in keep stay
// in whatever their distance: a thread or a wish names them.
func listedPlaces(locs []store.Location, conns []store.Connection, here string, keep map[string]bool) []store.Location {
	if len(locs) <= maxListedPlaces {
		return locs
	}
	tree := store.PlaceTree(locs)
	dist := world.Distances(here, edgesOf(conns))
	rank := func(l store.Location) int {
		if keep[l.ID] || l.ID == here {
			return -1
		}
		if d, ok := dist[l.ID]; ok {
			return d
		}
		return 1<<30 + len(tree.Chain(l.ID))
	}
	out := append([]store.Location(nil), locs...)
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	n := maxListedPlaces
	for n < len(out) && rank(out[n]) < 0 {
		n++
	}
	return out[:n]
}

// placesNamedIn marks the places whose name a text holds.
func placesNamedIn(keep map[string]bool, locs []store.Location, text string) {
	text = strings.ToLower(text)
	for _, l := range locs {
		if strings.Contains(text, strings.ToLower(l.Name)) {
			keep[l.ID] = true
		}
	}
}

// aroundPlace are the names no part of this place may take: what is on its map level, what holds
// it, what it holds, and the world's own places. A room elsewhere does not count, or one
// apartment's "Bar" would keep every tavern from having a bar.
func aroundPlace(locs []store.Location, here string) []string {
	tree := store.PlaceTree(locs)
	var out []string
	for _, l := range locs {
		if l.ID != here && (l.ParentID == "" || l.ParentID == here || l.ParentID == tree[here] || tree.Holds(l.ID, here)) {
			out = append(out, l.Name)
		}
	}
	return out
}

// exitsOf lists the ways on from a location for the prompt, quickest first and capped. Each says
// which way it lies on the innermost map showing both ends, as the user sees it there, or that
// it leads out of the place or into something in it.
func exitsOf(here string, locs []store.Location, conns []store.Connection) []prompt.Exit {
	byID := map[string]store.Location{}
	for _, l := range labelled(locs) {
		byID[l.ID] = l
	}
	tree := store.PlaceTree(locs)
	var out []prompt.Exit
	for _, n := range world.Neighbours(here, edgesOf(conns)) {
		to, ok := byID[n.ID]
		if !ok {
			continue
		}
		e := prompt.Exit{Name: to.Name, Minutes: n.Minutes, Took: world.Duration(n.Minutes)}
		if a, b, ok := tree.Lift(here, n.ID); ok {
			e.Dir = world.Compass(byID[a].X, byID[a].Y, byID[b].X, byID[b].Y)
		} else if tree.Holds(n.ID, here) {
			e.Dir = "the way out"
		} else {
			e.Dir = "inside it"
		}
		if len(out) < maxExits {
			out = append(out, e)
		} else if e.Dir == "the way out" {
			out[maxExits-1] = e
		}
	}
	return out
}

// outermostFirst sorts places by how deep they lie, those on the world's own map first.
func outermostFirst(locs []store.Location) []store.Location {
	tree := store.PlaceTree(locs)
	out := append([]store.Location(nil), locs...)
	sort.SliceStable(out, func(i, j int) bool { return len(tree.Chain(out[i].ID)) < len(tree.Chain(out[j].ID)) })
	return out
}

// outermostNames finds places by lower name, the outermost of those that share one.
func outermostNames(locs []store.Location) map[string]store.Location {
	out := map[string]store.Location{}
	for _, l := range outermostFirst(locs) {
		k := strings.ToLower(l.Name)
		if _, taken := out[k]; !taken {
			out[k] = l
		}
	}
	return out
}

// keptPlaces are the places that may not be taken back with the batch that brought them: those
// somebody is at or in, the scene's, and those holding a place from outside the batch.
func keptPlaces(locs []store.Location, chars []store.Character, sceneAt string, batch []string) map[string]bool {
	tree := store.PlaceTree(locs)
	out := map[string]bool{}
	keep := func(id string) {
		for _, x := range tree.Chain(id) {
			out[x] = true
		}
	}
	keep(sceneAt)
	for _, c := range chars {
		keep(c.LocationID)
	}
	for _, l := range locs {
		if !slices.Contains(batch, l.ID) {
			keep(l.ParentID)
		}
	}
	return out
}

// pointsOn are where the places on one map are drawn; parent "" is the world's own.
func pointsOn(locs []store.Location, parent string) []world.Point {
	var out []world.Point
	for _, l := range locs {
		if l.ParentID == parent {
			out = append(out, world.Point{X: l.X, Y: l.Y})
		}
	}
	return out
}

// placeBeside is where a map draws a new place: beside another when it is on that map, on the
// side dir says if any.
func placeBeside(locs []store.Location, parent, near, dir, seed string) world.Point {
	var beside []world.Point
	if p := drawnOn(locs, parent, near); p != nil {
		beside = []world.Point{*p}
	}
	return world.Place(dir, beside, nil, pointsOn(locs, parent), seed)
}

// drawnOn is where a map draws a place: itself, or whatever there holds it. It is nil when the
// place is nowhere on that map.
func drawnOn(locs []store.Location, parent, id string) *world.Point {
	tree := store.PlaceTree(locs)
	for _, l := range locs {
		if l.ParentID == parent && tree.Holds(l.ID, id) {
			return &world.Point{X: l.X, Y: l.Y}
		}
	}
	return nil
}
