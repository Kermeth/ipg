package app

import (
	"context"
	"errors"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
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
	done := func() error {
		_, err := s.commitMeanwhile(ctx, sc, mark, nil)
		return err
	}
	if mark == "" {
		return false, done()
	}

	if near, err := s.stillThere(ctx, sc, mark, markClock); err != nil || near {
		return false, codedStorageErr(err)
	}

	plan, err := s.planMeanwhile(ctx, sc, markClock)
	if err != nil {
		return false, codedStorageErr(err)
	}
	in := plan.input
	if len(in.Characters) == 0 && !in.Rumour {
		return false, done()
	}

	client := s.settings.llmClient()
	if client == nil {
		return false, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	// Only KoboldCpp enforces the grammar; anywhere else the prompt must state the shape.
	if info, _ := s.settings.serverInfo(ctx); !info.Kobold {
		in.Shape = true
	}
	s.queue.stage(worldID, StageMeanwhile)
	req := meanwhileRequest(in)
	res, err := client.Chat(ctx, req)
	if err != nil {
		return true, err
	}
	if ctx.Err() != nil {
		return true, apperr.New(apperr.CodeLLMAborted, "meanwhile stopped")
	}
	// An unreadable answer still marks the scene: the world simply stood still this time.
	m, perr := prompt.ParseMeanwhile(res.Text, in)

	s.capture(capture.Record{Purpose: capture.Meanwhile, WorldID: worldID, MsgIdx: lastIdx(sc.msgs),
		Messages: req.Messages, Grammar: req.Grammar}, in, res.Text, m, perr)
	noted(ctx, func(n *ActivityEntry) { n.Capture, n.MsgIdx = capture.Meanwhile, lastIdx(sc.msgs) })
	saved, err := s.commitMeanwhile(ctx, sc, mark, func(local *ChatService) error {
		valid, err := plan.current(ctx, local.st, sc)
		if err != nil {
			return err
		}
		if !valid {
			// A hand edit overtook a completed request. Count a quiet scene
			// instead of applying stale work or spending another generation.
			m = prompt.Meanwhile{}
			return nil
		}
		return local.applyMeanwhile(ctx, sc, m, plan)
	})
	if err != nil || !saved {
		return true, err
	}
	s.mem.invalidate(worldID)
	if m.Rumour != nil {
		s.queue.report(EventTrackers, TrackersUpdated{WorldID: worldID})
	}
	noted(ctx, func(n *ActivityEntry) {
		n.Code, n.N, n.M = "meanwhile", len(m.Events), len(m.Moves)
		if m.Rumour != nil {
			n.Code = "meanwhileRumour"
		}
	})
	s.queue.report(EventMemory, MemoryUpdated{WorldID: worldID})
	return true, nil
}

// meanwhileWithin is how many minutes must pass before going from room to room is worth an
// off-screen update.
const meanwhileWithin = 30

// stillThere reports whether the player has only gone from one place to another within the same
// outermost place (rooms of a dungeon) a little while since the last update. Every such step is
// a scene, and a generation each would cost more than it tells. Nothing is marked, so the time
// adds up and a later step, or staying put, brings the update.
func (s *ChatService) stillThere(ctx context.Context, sc scene, mark string, markClock int) (bool, error) {
	if markClock < 0 || sc.world.Clock-markClock >= meanwhileWithin || sc.open.LocationID == "" {
		return false, nil
	}
	last, err := s.st.Scene(ctx, mark)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil || last.LocationID == "" || last.LocationID == sc.open.LocationID {
		return false, err
	}
	locs, err := s.st.Locations(ctx, sc.world.ID)
	if err != nil {
		return false, err
	}
	tree := store.PlaceTree(locs)
	return tree.Root(last.LocationID) == tree.Root(sc.open.LocationID), nil
}

// commitMeanwhile publishes one complete pass. Never hold the one database
// connection over a model call. A late answer for a closed or already processed
// scene has no effects, including no notifications.
func (s *ChatService) commitMeanwhile(ctx context.Context, sc scene, since string, apply func(*ChatService) error) (bool, error) {
	saved := false
	err := s.st.Atomic(ctx, func(tx *store.Store) error {
		mark, _, err := tx.MeanwhileMark(ctx, sc.world.ID)
		if err != nil || mark != since || mark == sc.sceneID {
			return err
		}
		current, err := tx.Scene(ctx, sc.sceneID)
		if err != nil || current.EndedAt != nil || current.LocationID != sc.open.LocationID {
			return err
		}
		if apply != nil {
			if err := apply(&ChatService{st: tx}); err != nil {
				return err
			}
		}
		if err := tx.SetMeanwhileMark(ctx, sc.world.ID, sc.sceneID, sc.world.Clock); err != nil {
			return err
		}
		saved = true
		return ctx.Err()
	})
	if err != nil && ctx.Err() != nil {
		return false, apperr.New(apperr.CodeLLMAborted, "meanwhile stopped")
	}
	return saved && err == nil, codedStorageErr(err)
}

// applyMeanwhile runs inside commitMeanwhile with only its scoped store.
func (s *ChatService) applyMeanwhile(ctx context.Context, sc scene, m prompt.Meanwhile, plan meanwhilePlan) error {
	byName, placeID := plan.byName, plan.placeID
	kind := "other"
	if plan.input.Goal != "" {
		kind = "action"
	} else if plan.input.Social {
		kind = "relationship"
	}
	worldID, at := sc.world.ID, max(0, lastIdx(sc.msgs))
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
			LocationID: loc, FromIdx: at, ToIdx: at, Clock: sc.world.Clock, Kind: kind,
			Importance: e.Importance, Text: e.Text, Characters: e.Characters, Persist: e.Persist,
			Origin: store.OriginMeanwhile, Witnesses: wit,
		}); err != nil {
			return err
		}
	}
	for _, mv := range m.Moves {
		c, ok := byName[mv.Name]
		to, ok2 := placeID[strings.ToLower(mv.To)]
		if ok && ok2 && to != sc.open.LocationID {
			if err := s.st.SetCharacterLocation(ctx, c.ID, to); err != nil {
				return err
			}
		}
	}
	if m.Rumour != nil {
		return s.plantSeed(ctx, worldID, *m.Rumour, placeID, at)
	}
	return nil
}

func meanwhileRequest(in prompt.MeanwhileInput) llm.ChatRequest {
	msgs, grammar := prompt.BuildMeanwhile(in)
	t := 0.8
	return llm.ChatRequest{Purpose: capture.Meanwhile, Messages: msgs, MaxTokens: in.MaxTokens(),
		Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar}
}
