package app

import (
	"context"

	"ipg/internal/apperr"
	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// The chat screen shows the open scene only; past scenes sit in a trail above it and open in a
// read-only reader. All of it is presentation: the prompt's history still spans scenes.

// Summary states of a scene in the trail.
const (
	// SummaryOpen is the scene being played.
	SummaryOpen = "open"
	// SummaryReady has a summary.
	SummaryReady = "ready"
	// SummaryPending is waiting on memory: not fully extracted, re-extracting, or next in line.
	SummaryPending = "pending"
	// SummaryShort has too few events the player witnessed to be summarised.
	SummaryShort = "short"
	// SummarySkipped had an unusable answer or a deleted summary; "Summarise scenes now"
	// retries it.
	SummarySkipped = "skipped"
)

// previousTail is how many of a past scene's last story lines stand in for its summary.
const previousTail = 3

// SceneEntry is one scene of the trail.
type SceneEntry struct {
	ID string `json:"id"`
	// N is its place in the story, counting from 1.
	N     int    `json:"n"`
	Title string `json:"title"`
	// Place names where it was ("" for nowhere in particular).
	Place string `json:"place"`
	// Clock is the story time it began at, or null from before the clock.
	Clock *world.Clock `json:"clock"`
	// Story counts its story messages.
	Story        int    `json:"story"`
	Open         bool   `json:"open"`
	Summary      string `json:"summary"`
	SummaryState string `json:"summaryState"`
}

// PreviousScene is the scene before the open one, with its last lines while it has no summary.
type PreviousScene struct {
	SceneEntry
	Tail []store.Message `json:"tail"`
}

// sceneIn returns sceneID ("" for the world's open scene) after checking it is the world's.
func (s *ChatService) sceneIn(ctx context.Context, worldID, sceneID string) (string, error) {
	if sceneID == "" {
		sc, err := s.st.OpenScene(ctx, worldID)
		if err != nil {
			return "", codedStorageErr(err)
		}
		return sc.ID, nil
	}
	sc, err := s.st.Scene(ctx, sceneID)
	if err != nil {
		return "", codedStorageErr(err)
	}
	if sc.WorldID != worldID {
		return "", apperr.New(apperr.CodeNotFound, "scene not in world")
	}
	return sc.ID, nil
}

// entryOf turns a listing into a trail entry, without its summary.
func entryOf(l store.SceneListing, n int, w store.World, places map[string]string) SceneEntry {
	e := SceneEntry{ID: l.ID, N: n, Title: l.Title, Place: places[l.LocationID], Story: l.Story, Open: !l.Ended}
	if l.Clock >= 0 {
		c := world.At(l.Clock, w.CalendarStart)
		e.Clock = &c
	}
	return e
}

// placeNames maps places by id to their names, each its own (labelled).
func placeNames(locs []store.Location) map[string]string {
	out := map[string]string{}
	for _, l := range labelled(locs) {
		out[l.ID] = l.Name
	}
	return out
}

// Scenes lists a world's scenes with messages, oldest first, with each one's summary and
// whether it has one yet. The open scene, when it has messages, is last.
func (s *ChatService) Scenes(ctx context.Context, worldID string) ([]SceneEntry, error) {
	w, err := s.st.World(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	listings, err := s.st.SceneList(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	player, err := ensurePlayer(ctx, s.st, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	cursor, err := s.st.ExtractedIdx(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	windows, err := s.st.Windows(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	dirty := map[string]bool{}
	for _, win := range windows {
		dirty[win.SceneID] = dirty[win.SceneID] || win.Dirty
	}
	evs, err := s.st.Events(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	summaries := map[string]string{}
	for _, e := range evs {
		if store.IsSummary(e.Origin) {
			summaries[e.SceneID] = e.Text
		}
	}
	skipped := s.skippedScenes(ctx, worldID)
	places := placeNames(locs)
	out := make([]SceneEntry, 0, len(listings))
	for i, l := range listings {
		e := entryOf(l, i+1, w, places)
		e.Summary = summaries[l.ID]
		switch {
		case e.Open:
			e.SummaryState = SummaryOpen
		case e.Summary != "":
			e.SummaryState = SummaryReady
		case skipped[l.ID]:
			e.SummaryState = SummarySkipped
		case l.ToIdx > cursor || dirty[l.ID]:
			e.SummaryState = SummaryPending
		case len(planSummary(store.SceneSpan{ID: l.ID}, evs, player.ID).inputs) < prompt.MinSummaryEvents:
			e.SummaryState = SummaryShort
		default:
			e.SummaryState = SummaryPending
		}
		out = append(out, e)
	}
	return out, nil
}

// previousScene is the latest scene with messages before the open one, or nil.
func (s *ChatService) previousScene(ctx context.Context, w store.World, openID string, locs []store.Location) (*PreviousScene, error) {
	listings, err := s.st.SceneList(ctx, w.ID)
	if err != nil {
		return nil, err
	}
	n := 0
	for n < len(listings) && listings[n].ID != openID {
		n++
	}
	if n == 0 {
		return nil, nil
	}
	prev := listings[n-1]
	p := &PreviousScene{SceneEntry: entryOf(prev, n, w, placeNames(locs))}
	if p.Summary, err = s.st.SceneSummary(ctx, w.ID, prev.ID); err != nil {
		return nil, err
	}
	if p.Summary != "" {
		p.SummaryState = SummaryReady
		return p, nil
	}
	p.SummaryState = SummaryPending
	if p.Tail, err = s.st.LatestSceneStory(ctx, prev.ID, previousTail); err != nil {
		return nil, err
	}
	return p, nil
}
