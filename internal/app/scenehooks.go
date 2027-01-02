package app

import (
	"context"
	"math/rand/v2"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"ipg/internal/dice"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Scene hooks: what each proposed next scene is built around, chosen in Go from the app's own
// state rather than left to the model, which, asked for ideas of its own, writes bland ones.
// Everything a hook says is something the player could know: they read the card.

// Caps on the hooks and the context they bring.
const (
	// sceneHookCards is how many hook cards a full suggestion has, after the follow card.
	sceneHookCards = 2
	// storySoFarScenes is how many earlier scene summaries the cards read.
	storySoFarScenes = 2
	maxHookLately    = 2
	maxNoteRunes     = 260
	// maxMissAfter caps what a miss's message says came of it.
	maxMissAfter = 300
)

// SceneRequest is what the screen asks for: Only "" for a full set (follow and two hooks),
// "follow" for the follow card alone, "hook" for one more hook. Avoid holds the keys of hooks
// already shown, so pressing again brings the story's other material. Mood, one of
// prompt.SceneShapes, makes every card that kind of scene ("" mixes them); Shapes are those of
// the cards left on screen, which a rerolled card does not repeat.
type SceneRequest struct {
	Hint   string   `json:"hint"`
	Avoid  []string `json:"avoid"`
	Only   string   `json:"only"`
	Mood   string   `json:"mood"`
	Shapes []string `json:"shapes"`
}

// hookCand is a hook with how strongly it asks to be played.
type hookCand struct {
	hook  prompt.SceneHook
	score float64
	// inScene marks a thread touched in the scene that is ending: the follow card's matter.
	inScene bool
}

// sceneBriefs picks the briefs for a request: follow first (unless only a hook is asked), then
// the best hooks of different kinds and different people, skipping avoided keys while others
// are left, each with its shape (assignShapes). Hooks recent scene ends showed give way
// (freshen). Short of hooks, the fixed directions stand in. rng may be nil (no chance).
func sceneBriefs(cands []hookCand, req SceneRequest, past pastShown, rng *rand.Rand) []prompt.SceneHook {
	out := pickBriefs(freshen(cands, past, validMood(req.Mood), rng), req)
	assignShapes(out, validMood(req.Mood), req.Shapes, past, rng)
	return out
}

func pickBriefs(cands []hookCand, req SceneRequest) []prompt.SceneHook {
	follow := prompt.SceneHook{Key: prompt.HookFollow, Kind: prompt.HookFollow}
	for _, c := range cands {
		if c.inScene && c.hook.Kind == prompt.HookThread {
			follow.Facts = append(follow.Facts, "Raised in this scene: "+c.hook.Label)
		}
	}
	var out []prompt.SceneHook
	want := sceneHookCards
	switch req.Only {
	case "follow":
		return []prompt.SceneHook{follow}
	case "hook":
		want = 1
	default:
		out = append(out, follow)
	}
	out = append(out, pickHooks(cands, req.Avoid, want)...)
	// A young story has few hooks: the fixed directions fill the rest.
	for _, d := range []string{prompt.HookComplication, prompt.HookCharacter} {
		if len(out) < want+boolInt(req.Only == "") && !slices.ContainsFunc(out, func(h prompt.SceneHook) bool { return h.Kind == d }) {
			out = append(out, prompt.SceneHook{Key: d, Kind: d})
		}
	}
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// pickHooks takes up to n hooks, best first: each of a kind and about people not taken yet. The
// avoided keys are skipped while anything else is left, then the kind rule is relaxed.
func pickHooks(cands []hookCand, avoid []string, n int) []prompt.SceneHook {
	sorted := append([]hookCand(nil), cands...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].score > sorted[j].score })
	avoided := map[string]bool{}
	for _, k := range avoid {
		avoided[k] = true
	}
	var out []prompt.SceneHook
	taken := map[string]bool{}
	kinds := map[string]bool{}
	people := map[string]bool{}
	pass := func(skipAvoided, oneKind bool) {
		for _, c := range sorted {
			h := c.hook
			if len(out) >= n || taken[h.Key] || (skipAvoided && avoided[h.Key]) || (oneKind && kinds[h.Kind]) {
				continue
			}
			clash := false
			for _, p := range h.People {
				clash = clash || people[strings.ToLower(p)]
			}
			if clash {
				continue
			}
			out = append(out, h)
			taken[h.Key], kinds[h.Kind] = true, true
			for _, p := range h.People {
				people[strings.ToLower(p)] = true
			}
		}
	}
	pass(true, true)
	pass(true, false)
	pass(false, true)
	pass(false, false)
	return out
}

// hookCands gathers every hook the story offers now, scored, with the places named as the
// cards' input names them, and places the story has not been yet.
func (s *ChatService) hookCands(ctx context.Context, sc scene, listed []prompt.ScenePlace, rng *rand.Rand) []hookCand {
	locs, _ := s.st.Locations(ctx, sc.world.ID)
	locName := placeNames(locs)
	locs = labelled(locs)
	if listed != nil {
		// A card can only open at a place its prompt lists.
		locs = slices.DeleteFunc(locs, func(l store.Location) bool {
			return !slices.ContainsFunc(listed, func(p prompt.ScenePlace) bool { return p.Name == l.Name })
		})
	}
	out := s.sceneHookCands(ctx, sc, s.loadArcLook(ctx, sc, sc.player.ID, ""), locName)
	if scenes, err := s.st.SceneList(ctx, sc.world.ID); err == nil {
		here := ""
		if sc.location != nil {
			here = sc.location.ID
		}
		out = append(out, placeHooks(locs, scenes, here, rng)...)
	}
	return out
}

// storySoFar is the summaries of the latest ended scenes, oldest first. Every summary is
// witnessed by the player, so the cards may read them.
func (s *ChatService) storySoFar(ctx context.Context, worldID string) []string {
	list, err := s.st.SceneList(ctx, worldID)
	if err != nil {
		return nil
	}
	var out []string
	for i := len(list) - 1; i >= 0 && len(out) < storySoFarScenes; i-- {
		if !list[i].Ended {
			continue
		}
		if sum, err := s.st.SceneSummary(ctx, worldID, list[i].ID); err == nil && sum != "" {
			out = append([]string{sum}, out...)
		}
	}
	return out
}

// sceneHookCands gathers every hook the story offers now, scored.
func (s *ChatService) sceneHookCands(ctx context.Context, sc scene, look arcLook, locName map[string]string) []hookCand {
	var out []hookCand
	p := sc.player.Name
	last := lastIdx(sc.msgs)
	sceneStart := last
	for _, m := range sc.msgs {
		if m.SceneID == sc.sceneID {
			sceneStart = m.Idx
			break
		}
	}
	var castNames []string
	byID := map[string]store.Character{}
	for _, c := range sc.cast {
		byID[c.ID] = c
		if !c.IsPlayer {
			castNames = append(castNames, c.Name)
		}
	}

	// Open threads, the stalest first; one touched in this scene is the follow card's already.
	// The unheard rumour reaches the player now.
	if ths, err := s.st.Threads(ctx, sc.world.ID); err == nil {
		for _, t := range ths {
			h := prompt.SceneHook{Key: "thread:" + t.ID, Label: t.Text, People: namesIn(t.Text+" "+t.Note, castNames),
				Place: locName[t.LocationID]}
			switch t.Status {
			case store.ThreadOpen:
				h.Kind = prompt.HookThread
				if t.Note != "" {
					h.Facts = append(h.Facts, "What is known: "+t.Note)
				}
				score := 2.5 + min(float64(last-t.TouchedIdx)/30, 1.5)
				in := t.TouchedIdx >= sceneStart
				if in {
					score -= 1
				}
				out = append(out, hookCand{hook: h, score: score, inScene: in})
			case store.ThreadSeed:
				h.Kind = prompt.HookRumour
				h.Key = "rumour:" + t.ID
				h.Facts = append(h.Facts, "Nobody has told "+p+" of this yet.")
				out = append(out, hookCand{hook: h, score: 2.75})
			}
		}
	}

	// Wants and bonds, as far as the player may know them.
	for _, c := range sc.cast {
		if c.IsPlayer {
			continue
		}
		st := look.states[c.ID]
		lately := visibleLately(look, st)
		if want := st.want(); want != nil && look.sees(*want) {
			h := prompt.SceneHook{Key: "want:" + want.ID, Kind: prompt.HookWant, Label: want.Text, People: []string{c.Name},
				Facts: []string{c.Name + " wants " + want.Text + "."}}
			for _, l := range lately {
				h.Facts = append(h.Facts, c.Name+" lately: "+l)
			}
			out = append(out, hookCand{hook: h, score: 2.5 + 0.25*float64(len(lately))})
		}
		ts := stateOf(sc.states, c.ID)
		var toward *store.ArcRow
		for i := len(st.changes) - 1; i >= 0; i-- {
			if r := st.changes[i]; r.Toward(sc.player.ID) && look.sees(r) {
				toward = &st.changes[i]
				break
			}
		}
		if toward == nil && abs(ts.Closeness) < 5 {
			continue
		}
		h := prompt.SceneHook{Key: "bond:" + c.ID, Kind: prompt.HookBond, Label: c.Name + " & " + p, People: []string{c.Name}}
		if toward != nil {
			h.Facts = append(h.Facts, c.Name+" "+toward.Text+".")
		}
		if ts.Relation != "" {
			h.Facts = append(h.Facts, c.Name+" sees "+p+" as "+ts.Relation+" (closeness "+strconv.Itoa(ts.Closeness)+" of ±10).")
		}
		if ts.Mood != "" {
			h.Facts = append(h.Facts, c.Name+"'s mood: "+ts.Mood+".")
		}
		score := 2.2
		if toward != nil {
			score = 2.6
		}
		out = append(out, hookCand{hook: h, score: score})
	}

	// A miss rolled in this scene comes back.
	for _, m := range sc.msgs {
		if m.SceneID != sc.sceneID {
			continue
		}
		lines := strings.Split(m.Content, "\n")
		for i, line := range lines {
			who, action, band, ok := dice.ParseRollLine(line)
			if !ok || band != dice.Miss {
				continue
			}
			h := prompt.SceneHook{Key: "miss:" + m.ID + ":" + action, Kind: prompt.HookMiss, Label: who + ": " + action,
				People: namesIn(who, castNames), Facts: []string{who + " tried to " + action + " and failed."}}
			if after := clipText(strings.TrimSpace(strings.Join(lines[i+1:], " ")), maxMissAfter); after != "" {
				h.Facts = append(h.Facts, "What came of it: "+after)
			}
			out = append(out, hookCand{hook: h, score: 3})
		}
	}

	// People the story keeps mentioning who have no card yet.
	var unknown []store.Suggestion
	if gs, err := s.st.Suggestions(ctx, sc.world.ID); err == nil {
		evs, _ := s.st.Events(ctx, sc.world.ID)
		for _, g := range strangers(gs, sc.cast, locName, evs) {
			unknown = append(unknown, g)
			label := suggestionLabel(g, locName)
			h := prompt.SceneHook{Key: "stranger:" + strings.ToLower(label), Kind: prompt.HookStranger, Label: label,
				People: []string{label}, Place: locName[g.LocationID]}
			if g.Name != "" {
				h.Place = ""
			}
			if g.Note != "" {
				h.Facts = append(h.Facts, label+": "+g.Note+".")
			}
			// Who mattered (impactOf: summed importance) counts most; how often, a little.
			impact := float64(min(impactOf(g, evs), 40)) / 40
			out = append(out, hookCand{hook: h, score: 2 + impact + 0.25*float64(min(g.Scenes, 4)) + 0.1*float64(min(g.Mentions, 4))})
		}
	}

	// The cast who are away: someone not seen for long comes back; someone never met arrives.
	if seen, err := s.st.LastSeen(ctx, sc.world.ID); err == nil {
		for _, c := range sc.cast {
			if c.IsPlayer || isPresent(sc.present, c.ID) {
				continue
			}
			ts := stateOf(sc.states, c.ID)
			lastSeen, met := seen[c.ID]
			h := prompt.SceneHook{People: []string{c.Name}, Label: c.Name, Place: locName[c.LocationID]}
			if core := prompt.CoreOf(toPromptChar(c), plainEx(c, sc)); core != "" {
				h.Facts = append(h.Facts, c.Name+": "+strings.TrimRight(core, ". ")+".")
			}
			if met {
				if lastSeen >= sceneStart {
					continue
				}
				h.Key, h.Kind = "absent:"+c.ID, prompt.HookAbsent
				if ts.Relation != "" {
					h.Facts = append(h.Facts, c.Name+" sees "+p+" as "+ts.Relation+".")
				}
				out = append(out, hookCand{hook: h, score: 1.5 + min(float64(last-lastSeen)/60, 1)})
				continue
			}
			h.Key, h.Kind = "meet:"+c.ID, prompt.HookMeet
			out = append(out, hookCand{hook: h, score: 2})
		}
	}
	return withStrangers(out, unknown)
}

// withStrangers tells each hook which uncarded people it names, so the model brings them by
// name rather than "two men in stained vests". A stranger's own hook already says so.
func withStrangers(cands []hookCand, strangers []store.Suggestion) []hookCand {
	for i := range cands {
		h := &cands[i].hook
		if h.Kind == prompt.HookStranger {
			continue
		}
		for _, g := range strangers {
			if g.Name == "" {
				continue // a role has no name to bring them by
			}
			if len(namesIn(h.Label+" "+strings.Join(h.Facts, " "), []string{g.Name})) == 0 {
				continue
			}
			line := g.Name + " has no card yet"
			if g.Note != "" {
				line = g.Name + " (" + g.Note + ") has no card yet"
			}
			h.Facts = append(h.Facts, line+"; if they appear, bring them as a newcomer under that name.")
		}
	}
	return cands
}

// visibleLately is a character's lasting changes the player may know of, pinned then newest.
func visibleLately(look arcLook, st arcState) []string {
	var pinned, rest []string
	for i := len(st.changes) - 1; i >= 0; i-- {
		r := st.changes[i]
		if !look.sees(r) {
			continue
		}
		if r.Pinned {
			pinned = append(pinned, r.Text)
		} else {
			rest = append(rest, r.Text)
		}
	}
	out := append(pinned, rest...)
	if len(out) > maxHookLately {
		out = out[:maxHookLately]
	}
	return out
}

// castNote is what the player knows of someone beyond their core, for the cards' cast list.
func castNote(c store.Character, ts store.CharacterState, lately []string, player string) string {
	var parts []string
	if ts.Mood != "" {
		parts = append(parts, "mood: "+ts.Mood)
	}
	if ts.Relation != "" {
		parts = append(parts, "sees "+player+" as "+ts.Relation)
	}
	if len(lately) > 0 {
		parts = append(parts, "lately "+lately[0])
	}
	return clipText(strings.Join(parts, "; "), maxNoteRunes)
}

// namesIn lists the names that appear in text: the whole name, or one of its words that is not
// a title or a common word ("Mira" for "Mira Vell", never "Old" for "Old Gerd").
func namesIn(text string, names []string) []string {
	words := nameWords(text)
	joined := " " + strings.Join(words, " ") + " "
	has := map[string]bool{}
	for _, w := range words {
		has[w] = true
	}
	var out []string
	for _, n := range names {
		nw := nameWords(n)
		if len(nw) == 0 {
			continue
		}
		found := strings.Contains(joined, " "+strings.Join(nw, " ")+" ")
		for _, w := range nw {
			found = found || (len(w) >= 3 && !nameFiller[w] && has[w])
		}
		if found {
			out = append(out, n)
		}
	}
	return out
}

// nameFiller are words of a name that do not name anybody alone.
var nameFiller = map[string]bool{"old": true, "the": true, "young": true, "brother": true, "sister": true, "lord": true,
	"lady": true, "sir": true, "master": true, "mistress": true, "captain": true, "father": true, "mother": true,
	"king": true, "queen": true, "prince": true, "princess": true, "doctor": true, "mister": true, "miss": true, "big": true, "little": true}

// nameWords are text's words, lower case, with a possessive "'s" dropped.
func nameWords(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && r != '\'' }) {
		if w = strings.Trim(strings.TrimSuffix(w, "'s"), "'"); w != "" {
			out = append(out, w)
		}
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
