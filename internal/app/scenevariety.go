package app

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"slices"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Variety for the End scene cards: each card gets a shape (the kind of scene it is) apart from
// its hook (what it is about), and what earlier scene ends showed gives way to the story's other
// material. Measured with TestLiveSceneHooks' tone reading; plan in scene-variety.md.

const (
	// shownScenes is how many scene ends the record keeps, and recentShownScenes how many of
	// them, before this one, count as recent.
	shownScenes       = 4
	recentShownScenes = 3
	// shownPenalty is what a hook loses for each recent scene end that already showed it.
	shownPenalty = 0.8
	// hookJitter is the most a hook's score is nudged at random, so that near ties do not
	// break the same way at every scene end.
	hookJitter = 0.5
	// moodFit is what a hook gains when the chosen mood is one of its shapes, and moodMisfit
	// what one loses when it is not (a miss is never cozy): it is played only for want of others.
	moodFit    = 0.75
	moodMisfit = 3
	// maxPlaceHooks caps the unvisited places offered as hooks.
	maxPlaceHooks = 3
)

// shapeFits lists the shapes each hook kind can be played as, the likeliest first. A miss is
// never cozy, a bond never a fight.
var shapeFits = map[string][]string{
	prompt.HookThread:       {prompt.ShapeMystery, prompt.ShapeAction, prompt.ShapeDrama, prompt.ShapeDiscovery, prompt.ShapeFestivity},
	prompt.HookRumour:       {prompt.ShapeMystery, prompt.ShapeFestivity, prompt.ShapeDiscovery, prompt.ShapeComedy, prompt.ShapeAction},
	prompt.HookWant:         {prompt.ShapeDrama, prompt.ShapeRomance, prompt.ShapeComedy, prompt.ShapeCozy, prompt.ShapeAction},
	prompt.HookBond:         {prompt.ShapeCozy, prompt.ShapeRomance, prompt.ShapeDrama, prompt.ShapeComedy, prompt.ShapeFestivity},
	prompt.HookMiss:         {prompt.ShapeAction, prompt.ShapeComedy, prompt.ShapeDrama, prompt.ShapeMystery},
	prompt.HookStranger:     {prompt.ShapeMystery, prompt.ShapeComedy, prompt.ShapeFestivity, prompt.ShapeRomance, prompt.ShapeAction},
	prompt.HookAbsent:       {prompt.ShapeCozy, prompt.ShapeDrama, prompt.ShapeRomance, prompt.ShapeFestivity, prompt.ShapeComedy},
	prompt.HookMeet:         {prompt.ShapeFestivity, prompt.ShapeComedy, prompt.ShapeRomance, prompt.ShapeMystery, prompt.ShapeDiscovery},
	prompt.HookPlace:        {prompt.ShapeDiscovery, prompt.ShapeFestivity, prompt.ShapeCozy, prompt.ShapeMystery, prompt.ShapeAction},
	prompt.HookCharacter:    {prompt.ShapeCozy, prompt.ShapeRomance, prompt.ShapeDrama, prompt.ShapeComedy},
	prompt.HookComplication: {prompt.ShapeComedy, prompt.ShapeFestivity, prompt.ShapeDiscovery, prompt.ShapeAction, prompt.ShapeMystery},
}

// validMood is the request's mood when it is a shape, else "".
func validMood(m string) string {
	if slices.Contains(prompt.SceneShapes, m) {
		return m
	}
	return ""
}

// shownEnd is what one scene end's suggestions showed.
type shownEnd struct {
	Scene  string   `json:"scene"`
	Keys   []string `json:"keys"`
	Shapes []string `json:"shapes"`
}

func sceneShownKey(worldID string) string { return "scene.shown." + worldID }

// pastShown is what earlier scene ends showed: how many of them showed each hook and each shape.
type pastShown struct {
	keys   map[string]int
	shapes map[string]int
}

func (s *ChatService) loadShown(ctx context.Context, worldID string) []shownEnd {
	raw, err := s.st.Setting(ctx, sceneShownKey(worldID), "")
	if err != nil || raw == "" {
		return nil
	}
	var out []shownEnd
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

// recentShown reads the record of the scene ends before this scene.
func recentShown(ends []shownEnd, sceneID string) pastShown {
	p := pastShown{keys: map[string]int{}, shapes: map[string]int{}}
	n := 0
	for i := len(ends) - 1; i >= 0 && n < recentShownScenes; i-- {
		if ends[i].Scene == sceneID {
			continue
		}
		n++
		for _, k := range ends[i].Keys {
			p.keys[k]++
		}
		for _, sh := range ends[i].Shapes {
			p.shapes[sh]++
		}
	}
	return p
}

// noteShown adds the cards to this scene's entry of the record, keeping the latest scene ends.
func noteShown(ends []shownEnd, sceneID string, cards []prompt.SceneCard) []shownEnd {
	i := slices.IndexFunc(ends, func(e shownEnd) bool { return e.Scene == sceneID })
	if i < 0 {
		ends = append(ends, shownEnd{Scene: sceneID})
		i = len(ends) - 1
	}
	e := &ends[i]
	for _, c := range cards {
		if k := c.Hook.Key; k != "" && k != prompt.HookFollow && !slices.Contains(e.Keys, k) {
			e.Keys = append(e.Keys, k)
		}
		if sh := c.Hook.Shape; sh != "" && !slices.Contains(e.Shapes, sh) {
			e.Shapes = append(e.Shapes, sh)
		}
	}
	if len(ends) > shownScenes {
		ends = ends[len(ends)-shownScenes:]
	}
	return ends
}

func (s *ChatService) saveShown(ctx context.Context, worldID, sceneID string, cards []prompt.SceneCard) {
	ends := noteShown(s.loadShown(ctx, worldID), sceneID, cards)
	if b, err := json.Marshal(ends); err == nil {
		_ = s.st.SetSetting(ctx, sceneShownKey(worldID), string(b))
	}
}

// freshen re-scores the hooks: shown at recent scene ends costs, the chosen mood helps those it
// fits, and a little chance breaks near ties.
func freshen(cands []hookCand, past pastShown, mood string, rng *rand.Rand) []hookCand {
	out := make([]hookCand, len(cands))
	for i, c := range cands {
		c.score -= shownPenalty * float64(past.keys[c.hook.Key])
		if mood != "" {
			if slices.Contains(shapeFits[c.hook.Kind], mood) {
				c.score += moodFit
			} else {
				c.score -= moodMisfit
			}
		}
		if rng != nil {
			c.score += rng.Float64() * hookJitter
		}
		out[i] = c
	}
	return out
}

// assignShapes gives each brief its shape. A chosen mood is every card's, follow included.
// Otherwise follow keeps the scene's own momentum and each hook takes a shape that fits its
// kind, unlike the other cards' and the ones on screen (taken), preferring shapes the recent
// scene ends did not show; among the best, chance picks, weighted to the kind's likeliest.
func assignShapes(bs []prompt.SceneHook, mood string, taken []string, past pastShown, rng *rand.Rand) {
	if mood != "" {
		for i := range bs {
			bs[i].Shape = mood
		}
		return
	}
	used := map[string]bool{}
	for _, t := range taken {
		used[t] = true
	}
	for i := range bs {
		if bs[i].Kind == prompt.HookFollow {
			continue
		}
		fits := shapeFits[bs[i].Kind]
		if len(fits) == 0 {
			fits = prompt.SceneShapes
		}
		var pick string
		for _, pool := range [][]string{fits, prompt.SceneShapes} {
			best, bestSeen := []string(nil), -1
			for _, sh := range pool {
				if used[sh] {
					continue
				}
				switch seen := past.shapes[sh]; {
				case bestSeen < 0 || seen < bestSeen:
					best, bestSeen = []string{sh}, seen
				case seen == bestSeen:
					best = append(best, sh)
				}
			}
			if len(best) > 0 {
				pick = best[0]
				if rng != nil && len(best) > 1 {
					// The likeliest of the fitting shapes are listed first: favour them two to one.
					pick = best[min(rng.IntN(len(best)), rng.IntN(len(best)))]
				}
				break
			}
		}
		bs[i].Shape = pick
		used[pick] = true
	}
}

// placeHooks offers places on the map no scene has been set at yet, other than here.
func placeHooks(locs []store.Location, scenes []store.SceneListing, here string, rng *rand.Rand) []hookCand {
	been := map[string]bool{here: true}
	for _, sc := range scenes {
		been[sc.LocationID] = true
	}
	var out []hookCand
	for _, l := range locs {
		if been[l.ID] {
			continue
		}
		h := prompt.SceneHook{Key: "place:" + l.ID, Kind: prompt.HookPlace, Label: l.Name, Place: l.Name}
		if d := clipText(l.Description, maxNoteRunes); d != "" {
			h.Facts = append(h.Facts, l.Name+": "+d)
		}
		out = append(out, hookCand{hook: h, score: 2})
	}
	if rng != nil {
		rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	}
	if len(out) > maxPlaceHooks {
		out = out[:maxPlaceHooks]
	}
	return out
}
