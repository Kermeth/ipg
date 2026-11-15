package app

import (
	"context"
	"sort"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// StageMeanwhile is the stage shown while the off-screen world moves.
const StageMeanwhile = "meanwhile"

// meanwhileRecent is how many of a character's latest witnessed events the pass shows them.
const meanwhileRecent = 3

// meanwhile runs the off-screen pass once per scene: when the open scene is not the one it
// last ran for. The first time it only marks the scene, so a world's first pass has a "since".
// It reports whether it called the model.
func (s *ChatService) meanwhile(ctx context.Context, worldID string) (bool, error) {
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return false, err
	}
	mark, markClock, err := s.st.MeanwhileMark(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	if mark == sc.sceneID {
		return false, nil
	}
	done := func() error { return codedStorageErr(s.st.SetMeanwhileMark(ctx, worldID, sc.sceneID, sc.world.Clock)) }
	if mark == "" {
		return false, done()
	}

	evs, err := s.st.Events(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	placeName := map[string]string{}
	placeID := map[string]string{}
	for _, l := range locs {
		placeName[l.ID] = l.Name
		placeID[strings.ToLower(l.Name)] = l.ID
	}

	// Who is away: everyone but the player and the present, the most recently involved first.
	lastSeen := map[string]int{}
	recent := map[string][]string{}
	for _, e := range evs {
		for _, w := range e.Witnesses {
			lastSeen[w] = max(lastSeen[w], e.ToIdx+1)
			recent[w] = append(recent[w], e.Text)
		}
	}
	var away []store.Character
	for _, c := range sc.cast {
		if !c.IsPlayer && !isPresent(sc.present, c.ID) {
			away = append(away, c)
		}
	}
	seed, openThreads, err := s.wantSeed(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	if len(away) == 0 && !seed {
		return false, done()
	}
	sort.SliceStable(away, func(i, j int) bool { return lastSeen[away[i].ID] > lastSeen[away[j].ID] })
	if len(away) > prompt.MaxOffstage {
		away = away[:prompt.MaxOffstage]
	}

	in := prompt.MeanwhileInput{
		WorldName: sc.world.Name, WorldDescription: sc.world.Description, PlayerName: sc.player.Name,
		Now: sc.clock.String(),
	}
	if markClock >= 0 && sc.world.Clock > markClock {
		in.Elapsed = world.Duration(sc.world.Clock - markClock)
	}
	if sc.location != nil {
		in.PlayerWhere = sc.location.Name
	}
	byName := map[string]store.Character{}
	for _, c := range away {
		byName[c.Name] = c
		r := recent[c.ID]
		if len(r) > meanwhileRecent {
			r = r[len(r)-meanwhileRecent:]
		}
		in.Characters = append(in.Characters, prompt.Offstage{
			Name: c.Name, Description: c.Description, Where: placeName[c.LocationID], Recent: r,
		})
	}
	for _, l := range locs {
		if sc.location == nil || l.ID != sc.location.ID {
			in.Places = append(in.Places, l.Name)
		}
		if seed {
			in.RumourPlaces = append(in.RumourPlaces, l.Name)
		}
	}
	in.Rumour, in.Threads = seed, openThreads

	client := s.settings.llmClient()
	if client == nil {
		return false, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	// Only KoboldCpp enforces the grammar; anywhere else the prompt must state the shape.
	if info, _ := s.settings.serverInfo(ctx); !info.Kobold {
		in.Shape = true
	}
	s.queue.stage(worldID, StageMeanwhile)
	msgs, grammar := prompt.BuildMeanwhile(in)
	t := 0.8
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Meanwhile,
		Messages: msgs, MaxTokens: prompt.MeanwhileMaxTokens, Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
	})
	if err != nil {
		return true, err
	}
	if ctx.Err() != nil {
		return true, apperr.New(apperr.CodeLLMAborted, "meanwhile stopped")
	}
	// An unreadable answer still marks the scene: the world simply stood still this time.
	m, perr := prompt.ParseMeanwhile(res.Text, in)

	at := 0
	if n := len(sc.msgs); n > 0 {
		at = sc.msgs[n-1].Idx
	}
	s.capture(capture.Record{Purpose: capture.Meanwhile, WorldID: worldID, MsgIdx: lastIdx(sc.msgs),
		Messages: msgs, Grammar: grammar}, in, res.Text, m, perr)
	noted(ctx, func(n *ActivityEntry) { n.Capture, n.MsgIdx = capture.Meanwhile, lastIdx(sc.msgs) })
	for _, e := range m.Events {
		var wit []string
		loc := ""
		for _, n := range e.Witnesses {
			if c, ok := byName[n]; ok {
				wit = append(wit, c.ID)
				if loc == "" {
					loc = c.LocationID
				}
			}
		}
		if _, err := s.st.AddEvent(ctx, worldID, store.NewEvent{
			LocationID: loc, FromIdx: at, ToIdx: at, Clock: sc.world.Clock, Kind: "other",
			Importance: e.Importance, Text: e.Text, Characters: e.Characters, Persist: e.Persist,
			Origin: store.OriginMeanwhile, Witnesses: wit,
		}); err != nil {
			return true, codedStorageErr(err)
		}
	}
	for _, mv := range m.Moves {
		c, ok := byName[mv.Name]
		to, ok2 := placeID[strings.ToLower(mv.To)]
		if ok && ok2 {
			if err := s.st.SetCharacterLocation(ctx, c.ID, to); err != nil {
				return true, codedStorageErr(err)
			}
		}
	}
	if m.Rumour != nil {
		if err := s.plantSeed(ctx, worldID, *m.Rumour, placeID, at); err != nil {
			return true, codedStorageErr(err)
		}
		s.queue.report(EventTrackers, TrackersUpdated{WorldID: worldID})
	}
	if err := done(); err != nil {
		return true, err
	}
	noted(ctx, func(n *ActivityEntry) {
		n.Code, n.N, n.M = "meanwhile", len(m.Events), len(m.Moves)
		if m.Rumour != nil {
			n.Code = "meanwhileRumour"
		}
	})
	s.mem.invalidate(worldID)
	s.queue.report(EventMemory, MemoryUpdated{WorldID: worldID})
	return true, nil
}
