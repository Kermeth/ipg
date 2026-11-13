package app

import (
	"context"
	"encoding/json"
	"slices"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// Scene summaries are the chapter layer above events (prompt/summary.go). Each ended scene
// with enough events gets one, written by one model call from the events the player
// witnessed, and saved as an event of origin summary. Its witnesses are the player and those
// who witnessed every one of those events: someone who missed any part of the scene gets no
// summary of it and keeps recalling its events one by one, so a summary never tells anyone
// what they did not see.
//
// A summary goes stale when its scene's events change: re-extraction (and the windows being
// marked dirty before it) and hand edits of the scene's events delete it, and the next run
// writes it again. A summary the user edited is never replaced; one they deleted is not
// written again in the background.

// summariesPerRun bounds the background: one summary per reply works off a backlog.
const summariesPerRun = 1

// StageSummarising is the stage shown while a scene is summarised.
const StageSummarising = "summarising"

func summarySkipKey(worldID string) string { return "summary.skipped." + worldID }

// skippedScenes are the scenes not to summarise in the background: their answer was unusable,
// or the user deleted their summary.
func (s *ChatService) skippedScenes(ctx context.Context, worldID string) map[string]bool {
	out := map[string]bool{}
	raw, err := s.st.Setting(ctx, summarySkipKey(worldID), "")
	if err != nil || raw == "" {
		return out
	}
	var ids []string
	_ = json.Unmarshal([]byte(raw), &ids)
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func (s *ChatService) setSkipped(ctx context.Context, worldID, sceneID string, skip bool) error {
	set := s.skippedScenes(ctx, worldID)
	if set[sceneID] == skip {
		return nil
	}
	if skip {
		set[sceneID] = true
	} else {
		delete(set, sceneID)
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	raw, _ := json.Marshal(ids)
	return s.st.SetSetting(ctx, summarySkipKey(worldID), string(raw))
}

// summaryPlan is one scene ready to summarise.
type summaryPlan struct {
	span      store.SceneSpan
	inputs    []store.Event
	witnesses []string // character ids, the player first
}

// planSummary works out a scene's summary inputs and witnesses: the chat events the player
// witnessed, and who witnessed all of them.
func planSummary(span store.SceneSpan, evs []store.Event, playerID string) summaryPlan {
	p := summaryPlan{span: span}
	for _, e := range evs {
		if e.SceneID == span.ID && e.Origin == store.OriginChat && slices.Contains(e.Witnesses, playerID) {
			p.inputs = append(p.inputs, e)
		}
	}
	p.witnesses = []string{playerID}
	if len(p.inputs) == 0 {
		return p
	}
	for _, id := range p.inputs[0].Witnesses {
		if id == playerID || slices.Contains(p.witnesses, id) {
			continue
		}
		all := true
		for _, e := range p.inputs[1:] {
			all = all && slices.Contains(e.Witnesses, id)
		}
		if all {
			p.witnesses = append(p.witnesses, id)
		}
	}
	return p
}

// summariseNext writes the summary of the oldest ended scene that needs one: fully extracted,
// with no dirty window, at least prompt.MinSummaryEvents inputs and no summary yet. Scenes in
// the skip list count only when retrySkipped, and scenes in tried (when given) not at all; the
// scene it works on is added to tried. It reports whether it did anything.
func (s *ChatService) summariseNext(ctx context.Context, worldID string, retrySkipped bool, tried map[string]bool) (bool, error) {
	spans, err := s.st.EndedScenes(ctx, worldID)
	if err != nil || len(spans) == 0 {
		return false, codedStorageErr(err)
	}
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return false, err
	}
	cursor, err := s.st.ExtractedIdx(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	windows, err := s.st.Windows(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	dirty := map[string]bool{}
	for _, w := range windows {
		dirty[w.SceneID] = dirty[w.SceneID] || w.Dirty
	}
	evs, err := s.st.Events(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	summarised := map[string]bool{}
	for _, e := range evs {
		if store.IsSummary(e.Origin) {
			summarised[e.SceneID] = true
		}
	}
	skipped := s.skippedScenes(ctx, worldID)
	for _, span := range spans {
		if summarised[span.ID] || span.ToIdx > cursor || dirty[span.ID] || skipped[span.ID] && !retrySkipped || tried[span.ID] {
			continue
		}
		p := planSummary(span, evs, sc.player.ID)
		if len(p.inputs) < prompt.MinSummaryEvents {
			continue
		}
		if tried != nil {
			tried[span.ID] = true
		}
		return true, s.writeSummary(ctx, sc, p)
	}
	return false, nil
}

// writeSummary makes the call for one scene and saves what it gives.
func (s *ChatService) writeSummary(ctx context.Context, sc scene, p summaryPlan) error {
	worldID := sc.world.ID
	client := s.settings.llmClient()
	if client == nil {
		return apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	names := map[string]string{}
	in := prompt.SummaryInput{PlayerName: sc.player.Name}
	for _, c := range sc.cast {
		names[c.ID] = c.Name
		in.KnownPeople = append(in.KnownPeople, c.Name)
	}
	for _, id := range p.witnesses {
		if n := names[id]; n != "" {
			in.Witnesses = append(in.Witnesses, n)
		}
	}
	if p.span.LocationID != "" {
		if l, err := s.st.Location(ctx, p.span.LocationID); err == nil {
			in.Place = l.Name
		}
	}
	first, last := p.inputs[0], p.inputs[len(p.inputs)-1]
	if first.Clock >= 0 {
		in.From = world.At(first.Clock, sc.world.CalendarStart).String()
	}
	if last.Clock >= 0 {
		in.To = world.At(last.Clock, sc.world.CalendarStart).String()
	}
	e := store.NewEvent{
		SceneID: p.span.ID, LocationID: p.span.LocationID, FromIdx: first.FromIdx, ToIdx: last.ToIdx,
		Clock: last.Clock, Kind: "other", Persist: true, Origin: store.OriginSummary, Witnesses: p.witnesses,
	}
	seen := map[string]bool{}
	for _, ev := range p.inputs {
		in.Events = append(in.Events, prompt.SummaryEvent{Text: ev.Text, Characters: ev.Characters})
		e.Importance = max(e.Importance, ev.Importance)
		e.FromIdx, e.ToIdx = min(e.FromIdx, ev.FromIdx), max(e.ToIdx, ev.ToIdx)
		for _, c := range ev.Characters {
			if !seen[c] {
				seen[c] = true
				e.Characters = append(e.Characters, c)
			}
		}
	}

	s.queue.stage(worldID, StageSummarising)
	msgs, grammar := prompt.BuildSummary(in)
	t := 0.3
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Summary,
		Messages: msgs, MaxTokens: prompt.SummaryMaxTokens, Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
	})
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return apperr.New(apperr.CodeLLMAborted, "summary stopped")
	}
	sum := prompt.ParseSummary(res.Text, in)
	s.capture(capture.Record{Purpose: capture.Summary, WorldID: worldID, MsgIdx: e.ToIdx, Messages: msgs, Grammar: grammar},
		in, res.Text, sum, nil)
	noted(ctx, func(n *ActivityEntry) { n.Capture, n.MsgIdx = capture.Summary, e.ToIdx })
	if sum.Text == "" {
		// An unusable answer is not retried every run: "Summarise scenes now" tries again.
		noted(ctx, func(n *ActivityEntry) { n.Code, n.From, n.To = "summaryFailed", e.FromIdx, e.ToIdx })
		return codedStorageErr(s.setSkipped(ctx, worldID, p.span.ID, true))
	}
	e.Text, e.Keywords = sum.Text, sum.Keywords
	if _, err := s.st.AddEvent(ctx, worldID, e); err != nil {
		return codedStorageErr(err)
	}
	if err := s.setSkipped(ctx, worldID, p.span.ID, false); err != nil {
		return codedStorageErr(err)
	}
	s.mem.invalidate(worldID)
	s.queue.report(EventMemory, MemoryUpdated{WorldID: worldID})
	noted(ctx, func(n *ActivityEntry) {
		n.Code, n.N, n.From, n.To = "summarised", len(p.inputs), e.FromIdx, e.ToIdx
		if in.Place != "" {
			n.Names = []string{in.Place}
		}
	})
	return nil
}
