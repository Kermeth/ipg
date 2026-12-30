package app

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// Ending a scene without travelling: after a night's sleep, a time skip or a big event. One
// call proposes three openings (SuggestScenes); the chosen one, or the player's own wish, is
// applied as app state, place, time and company, exactly as travel and the story's opening
// apply theirs, and the narrator opens the new scene (NewScene). The scene that ended is then
// remembered and the off-screen world moves on, as after a journey.

// StageScenes is the stage shown while the next scene's openings are proposed.
const StageScenes = "scenes"

// sceneCardsTimeout bounds the call that proposes the openings.
const sceneCardsTimeout = 120 * time.Second

// maxSceneCompany bounds who a new scene may begin with, when the player chooses.
const maxSceneCompany = 8

// SceneChoice is how the next scene begins: a card's, or the player's own.
type SceneChoice struct {
	// Title names the scene in the transcript's divider; may be empty.
	Title string `json:"title"`
	// Pitch is what the scene opens on: the card's pitch, or the player's wish.
	Pitch string `json:"pitch"`
	// Place is a map place's name, or "" for here.
	Place string `json:"place"`
	// Hours is how much time passes, besides any journey.
	Hours int `json:"hours"`
	// With names the cast who are there.
	With []string `json:"with"`
	// NewPlace, when set, is drawn on the map and the scene opens there instead of Place.
	NewPlace *prompt.NewPlace `json:"newPlace"`
	// Newcomers are invented, stored and join the scene.
	Newcomers []prompt.Newcomer `json:"newcomers"`
	// ReadWish asks one call to read Pitch, the player's own wish, into Place, NewPlace and
	// Newcomers before the scene begins (Hours stay as given). With stays the player's pick,
	// plus anyone of the cast the wish names.
	ReadWish bool `json:"readWish"`
}

// scenePitch is what NewScene keeps so that regenerating the new scene's opening writes it
// from the same pitch.
type scenePitch struct {
	Scene   string `json:"scene"`
	Pitch   string `json:"pitch"`
	Elapsed string `json:"elapsed"`
}

func scenePitchKey(worldID string) string { return "scene.pitch." + worldID }

// SuggestScenes proposes ways the next scene could open: what follows from how this one ended,
// and hooks Go picks from the story (sceneHookCands: threads, the rumour, wants, bonds, a miss,
// people mentioned or away), skipping the keys in req.Avoid while others are left. req.Only asks
// for one card (see SceneRequest). The player's wish (req.Hint, may be empty) steers them all.
// It changes nothing.
func (s *ChatService) SuggestScenes(ctx context.Context, worldID string, req SceneRequest) ([]prompt.SceneCard, error) {
	var cards []prompt.SceneCard
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		sc, err := s.load(ctx, worldID)
		if err != nil {
			return err
		}
		if len(sc.msgs) == 0 {
			return apperr.New(apperr.CodeInvalidInput, "the story has not begun")
		}
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		in, err := s.sceneCardsInput(ctx, sc, req.Hint)
		if err != nil {
			return err
		}
		rng := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), uint64(lastIdx(sc.msgs))))
		in.Briefs = sceneBriefs(s.hookCands(ctx, sc, in.Places, rng), req, recentShown(s.loadShown(ctx, worldID), sc.sceneID), rng)
		s.queue.stage(worldID, StageScenes)
		msgs, grammar := prompt.BuildSceneCards(in)
		cctx, cancel := context.WithTimeout(ctx, sceneCardsTimeout)
		defer cancel()
		t := 0.9
		res, err := client.Chat(cctx, llm.ChatRequest{Purpose: capture.Scenes,
			Messages: msgs, MaxTokens: prompt.SceneCardsMaxTokens,
			Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
		})
		if ctx.Err() != nil {
			return apperr.New(apperr.CodeLLMAborted, "stopped")
		}
		if err != nil {
			return err
		}
		cards = prompt.ParseSceneCards(res.Text, in)
		s.capture(capture.Record{Purpose: capture.Scenes, WorldID: worldID, MsgIdx: lastIdx(sc.msgs),
			Messages: msgs, Grammar: grammar}, in, res.Text, cards, nil)
		if len(cards) == 0 {
			return apperr.New(apperr.CodeLLMBadResponse, "no usable scene")
		}
		s.saveShown(ctx, worldID, sc.sceneID, cards)
		return nil
	})
	return cards, err
}

// sceneCardsInput gathers what the cards are proposed from.
func (s *ChatService) sceneCardsInput(ctx context.Context, sc scene, hint string) (prompt.SceneCardsInput, error) {
	in := prompt.SceneCardsInput{
		WorldName: sc.world.Name, PlayerName: sc.player.Name, Hint: strings.TrimSpace(hint), Now: sc.clock.String(),
		Clock: sc.clock.Minutes, WorldRules: sc.world.Rules,
	}
	locs, err := s.st.Locations(ctx, sc.world.ID)
	if err != nil {
		return in, codedStorageErr(err)
	}
	conns, err := s.st.Connections(ctx, sc.world.ID)
	if err != nil {
		return in, codedStorageErr(err)
	}
	locName := map[string]string{}
	here := ""
	if sc.location != nil {
		here = sc.location.ID
		in.Here = sc.here
	}
	keep := map[string]bool{}
	placesNamedIn(keep, locs, hint)
	for _, c := range sc.cast {
		keep[c.LocationID] = true
	}
	ths, _ := s.st.Threads(ctx, sc.world.ID)
	for _, t := range ths {
		if t.Status == store.ThreadOpen || t.Status == store.ThreadSeed {
			keep[t.LocationID] = true
		}
	}
	tree := store.PlaceTree(locs)
	all := labelled(locs)
	for _, l := range all {
		locName[l.ID] = l.Name
	}
	locs = listedPlaces(all, conns, here, keep)
	for _, l := range locs {
		minutes := -1
		if here != "" {
			minutes = world.Distance(here, l.ID, edgesOf(conns))
		}
		in.Places = append(in.Places, prompt.ScenePlace{Name: l.Name, Minutes: minutes, Inside: locName[l.ParentID]})
	}
	byID, any := map[string]store.Location{}, map[string]store.Location{}
	for _, l := range locs {
		byID[l.ID] = l
	}
	for _, l := range all {
		any[l.ID] = l
	}
	for _, c := range conns {
		a, okA := byID[c.A]
		b, okB := byID[c.B]
		if okA && okB {
			dir := ""
			if x, y, ok := tree.Lift(a.ID, b.ID); ok {
				dir = world.Compass(any[x].X, any[x].Y, any[y].X, any[y].Y)
			}
			in.Ways = append(in.Ways, prompt.SceneWay{From: a.Name, To: b.Name, Minutes: c.Minutes, Dir: dir})
		}
	}
	look := s.loadArcLook(ctx, sc, sc.player.ID, "")
	for _, c := range sc.cast {
		if c.IsPlayer {
			continue
		}
		where := locName[c.LocationID]
		if isPresent(sc.present, c.ID) {
			where = "here"
		}
		note := castNote(c, stateOf(sc.states, c.ID), visibleLately(look, look.states[c.ID]), sc.player.Name)
		in.Cast = append(in.Cast, prompt.OpeningChar{Name: c.Name, Core: prompt.CoreOf(toPromptChar(c), plainEx(c, sc)), Where: where, Note: note})
	}
	in.StorySoFar = s.storySoFar(ctx, sc.world.ID)
	// People the story keeps bringing up who have no card yet, most mentioned first: a newcomer
	// may be one of them.
	if gs, err := s.st.Suggestions(ctx, sc.world.ID); err == nil {
		places := s.placeNames(ctx, sc.world.ID)
		evs, _ := s.st.Events(ctx, sc.world.ID)
		for _, g := range strangers(gs, sc.cast, places, evs) {
			in.Mentioned = append(in.Mentioned, prompt.OpeningChar{Name: suggestionLabel(g, places), Core: g.Note})
		}
	}
	if ths, err := s.st.Threads(ctx, sc.world.ID); err == nil {
		open, _ := promptThreads(ths, here)
		for _, t := range open {
			in.Threads = append(in.Threads, t.Text)
		}
	}
	// The end of the scene that is ending: its story lines, not journeys or rolls.
	for _, m := range sc.msgs {
		if m.SceneID != sc.sceneID || m.Role == store.RoleSystem {
			continue
		}
		in.Recent = append(in.Recent, speakerOf(m, sc)+": "+m.Content)
	}
	return in, nil
}

// speakerOf names who wrote a message, for a transcript excerpt.
func speakerOf(m store.Message, sc scene) string {
	switch m.Role {
	case store.RolePlayer:
		return sc.player.Name
	case store.RoleNarrator:
		return prompt.NarratorName
	}
	if m.SpeakerName != "" {
		return m.SpeakerName
	}
	return prompt.NarratorName
}

// NewScene ends the scene and begins the next as choice says: at a place on the map (travelling
// there, with the journey's time) or here, after Hours more, with the cast it names; whoever
// was present and is not named leaves (offstage when the scene stays here, behind at the old
// place when it moves), and whoever is at a new place is there to meet them. A line in the
// transcript marks the change, and the narrator opens the scene from the choice's pitch.
func (s *ChatService) NewScene(ctx context.Context, worldID string, choice SceneChoice) (ChatView, error) {
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		sc, err := s.load(ctx, worldID)
		if err != nil {
			return err
		}
		if len(sc.msgs) == 0 {
			return apperr.New(apperr.CodeInvalidInput, "the story has not begun")
		}
		if err := s.st.ClearPendingRoll(ctx, worldID); err != nil {
			return codedStorageErr(err)
		}
		// People of the lore the scene names (its pitch, its newcomers) join the cast first:
		// a wish then reads them as cast, and a newcomer by their name is them, not invented.
		seed := []string{choice.Title, choice.Pitch}
		for _, n := range choice.Newcomers {
			seed = append(seed, n.Name)
		}
		fromLore, err := s.castFromLore(ctx, sc, strings.Join(nonBlank(seed...), "\n"))
		if err != nil {
			return err
		}
		if len(fromLore) > 0 {
			if sc, err = s.load(ctx, worldID); err != nil {
				return err
			}
		}
		// Somewhere or somebody new comes first, so the scene begins with them in it.
		choice, newcomers, err := s.growScene(ctx, sc, choice)
		if err != nil {
			return err
		}
		// Whoever the scene named is in it.
		for _, c := range fromLore {
			if !slices.ContainsFunc(choice.With, func(w string) bool { return prompt.SameName(w, c.Name) }) {
				choice.With = append(choice.With, c.Name)
			}
		}
		if len(newcomers) > 0 {
			if sc, err = s.load(ctx, worldID); err != nil {
				return err
			}
		}
		next, passed, err := s.startNextScene(ctx, sc, choice)
		if err != nil {
			return err
		}
		elapsed := ""
		if passed > 0 {
			elapsed = world.Duration(passed)
		}
		pitch := strings.TrimSpace(choice.Pitch)
		kept, _ := json.Marshal(scenePitch{Scene: next.ID, Pitch: pitch, Elapsed: elapsed})
		if err := s.st.SetSetting(ctx, scenePitchKey(worldID), string(kept)); err != nil {
			return codedStorageErr(err)
		}
		if sc, err = s.load(ctx, worldID); err != nil {
			return err
		}
		s.announceScene(ctx, sc, SceneKindScene, strings.TrimSpace(choice.Title), passed, false)
		res, err := s.generate(ctx, genRequest{sc: sc, history: sc.msgs, mode: genSceneOpening, noRoll: true,
			hint: pitch, elapsed: elapsed})
		if res.text == "" {
			return err
		}
		if _, werr := s.st.AppendMessage(keepCtx(ctx), store.NewMessage{
			WorldID: worldID, SceneID: sc.sceneID, Role: store.RoleNarrator,
			SpeakerName: prompt.NarratorName, Swipes: []string{res.text}, Reasoning: res.reasoning,
		}); werr != nil {
			return codedStorageErr(werr)
		}
		// How the newcomers look, for the image prompts, once the opening is written; a failure
		// costs only that.
		if client := s.settings.llmClient(); err == nil && client != nil {
			for _, id := range newcomers {
				s.queue.stage(worldID, StageConceiving)
				s.seedAppearance(ctx, client, id)
			}
		}
		return keepPartial(err)
	})
	if err != nil {
		return ChatView{}, err
	}
	// The scene that ended is remembered whatever is left of it, and the world moves on.
	s.scheduleBackground(worldID)
	return s.View(ctx, worldID)
}

// startNextScene applies a choice: opens the next scene, moves the clock, the player and the
// cast, and writes the transcript's line. It returns the scene and the minutes that passed.
func (s *ChatService) startNextScene(ctx context.Context, sc scene, choice SceneChoice) (store.Scene, int, error) {
	worldID := sc.world.ID
	from := sc.open.LocationID
	dest := from
	destName := ""
	if sc.location != nil {
		destName = sc.location.Name
	}
	if p := strings.TrimSpace(choice.Place); p != "" {
		locs, err := s.st.Locations(ctx, worldID)
		if err != nil {
			return store.Scene{}, 0, codedStorageErr(err)
		}
		l, ok := findPlace(locs, p, from)
		if !ok {
			return store.Scene{}, 0, apperr.New(apperr.CodeNotFound, "no place %q", p)
		}
		dest, destName = l.ID, l.Name
	}
	minutes := min(max(choice.Hours, 0), prompt.MaxSceneHours) * 60
	if dest != from && from != "" && dest != "" {
		conns, err := s.st.Connections(ctx, worldID)
		if err != nil {
			return store.Scene{}, 0, codedStorageErr(err)
		}
		minutes += max(world.Distance(from, dest, edgesOf(conns)), 0)
	}
	with := map[string]bool{}
	for _, n := range choice.With {
		for _, c := range sc.cast {
			if !c.IsPlayer && strings.EqualFold(c.Name, strings.TrimSpace(n)) && len(with) < maxSceneCompany {
				with[c.ID] = true
			}
		}
	}

	next, err := s.st.StartScene(ctx, worldID, dest)
	if err != nil {
		return store.Scene{}, 0, codedStorageErr(err)
	}
	if minutes > 0 {
		if err := s.st.AdvanceClock(ctx, worldID, minutes); err != nil {
			return store.Scene{}, 0, codedStorageErr(err)
		}
	}
	if dest != "" {
		if err := s.st.SetCharacterLocation(ctx, sc.player.ID, dest); err != nil {
			return store.Scene{}, 0, codedStorageErr(err)
		}
	}
	var here []string
	for _, c := range sc.cast {
		switch {
		case c.IsPlayer:
		case with[c.ID] || (dest != "" && dest != from && c.LocationID == dest):
			// Named by the choice, or living where the scene moves to: there.
			here = append(here, c.Name)
			if err := joinScene(ctx, s.st, worldID, next, c.ID); err != nil {
				return store.Scene{}, 0, codedStorageErr(err)
			}
		case isPresent(sc.present, c.ID) && dest == from && from != "":
			// Was here and is not in the new scene: gone their own way.
			if err := s.st.SetCharacterLocation(ctx, c.ID, ""); err != nil {
				return store.Scene{}, 0, codedStorageErr(err)
			}
		}
	}
	elapsed := ""
	if minutes > 0 {
		elapsed = world.Duration(minutes)
	}
	line := sceneLine(choice.Title, elapsed, destName, dest != from, here)
	if _, err := s.st.AppendMessage(ctx, store.NewMessage{
		WorldID: worldID, SceneID: next.ID, Role: store.RoleSystem, Swipes: []string{line},
	}); err != nil {
		return store.Scene{}, 0, codedStorageErr(err)
	}
	return next, minutes, nil
}

// sceneLine is the transcript's record of a new scene, in English like every prompt.
func sceneLine(title, elapsed, place string, moved bool, here []string) string {
	s := "A new scene begins"
	if t := strings.TrimSpace(title); t != "" {
		s += ": " + t
	}
	s += "."
	var when []string
	if elapsed != "" {
		when = append(when, elapsed+" later")
	}
	if place != "" {
		if moved {
			when = append(when, "at "+place)
		} else {
			when = append(when, "still at "+place)
		}
	}
	if len(when) > 0 {
		w := strings.Join(when, ", ")
		s += " " + strings.ToUpper(w[:1]) + w[1:] + "."
	}
	switch len(here) {
	case 0:
	case 1:
		s += " " + here[0] + " is here."
	default:
		s += " " + andList(here) + " are here."
	}
	return s
}

// arrivalOf reports whether the open scene holds nothing yet but the line of the journey
// that began it, with the pitch Travel kept for it: the narrator then writes its opening.
func (s *ChatService) arrivalOf(ctx context.Context, sc scene) (scenePitch, bool) {
	n := len(sc.msgs)
	if n == 0 || sc.msgs[n-1].SceneID != sc.sceneID {
		return scenePitch{}, false
	}
	for _, m := range sc.msgs {
		if m.SceneID == sc.sceneID && m.Role != store.RoleSystem {
			return scenePitch{}, false
		}
	}
	raw, _ := s.st.Setting(ctx, scenePitchKey(sc.world.ID), "")
	var p scenePitch
	if json.Unmarshal([]byte(raw), &p) != nil || p.Scene != sc.sceneID {
		return scenePitch{}, false
	}
	return p, true
}

// sceneOpeningOf reports whether the transcript ends on the narrator's opening of a scene that
// NewScene began, with nothing after it but that opening, and the pitch it was written from.
func (s *ChatService) sceneOpeningOf(ctx context.Context, sc scene) (scenePitch, bool) {
	n := len(sc.msgs)
	if n < 2 || sc.msgs[n-1].Role != store.RoleNarrator || sc.msgs[n-1].SceneID != sc.sceneID {
		return scenePitch{}, false
	}
	for _, m := range sc.msgs[:n-1] {
		if m.SceneID == sc.sceneID && m.Role != store.RoleSystem {
			return scenePitch{}, false
		}
	}
	raw, _ := s.st.Setting(ctx, scenePitchKey(sc.world.ID), "")
	var p scenePitch
	if json.Unmarshal([]byte(raw), &p) != nil || p.Scene != sc.sceneID {
		return scenePitch{}, false
	}
	return p, true
}
