package app

import (
	"context"
	"sort"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Open threads: the story's loose ends the player knows about. The tracker pass opens, moves
// and closes them (undoable like the rest of the pass); the meanwhile pass may plant one rumour
// (a seed) while few are open; the user can edit everything by hand. The story prompt shows a
// few open ones and at most one seed, as hooks rather than orders.

// ThreadPlace is a place a thread may point at, for the panel's picker.
type ThreadPlace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ThreadInput is a hand edit of a thread.
type ThreadInput struct {
	Text       string `json:"text"`
	Note       string `json:"note"`
	LocationID string `json:"locationId"`
}

// threadInfo is what a tracker pass knows about the threads it was shown.
type threadInfo struct {
	byID    map[string]store.Thread
	placeID map[string]string // lower-cased name -> location id
	later   []string          // compare for duplicates without showing them to the model
}

// threadPassInput fills the pass's threads, rumours and places.
func (s *ChatService) threadPassInput(ctx context.Context, worldID, here string, ths []store.Thread, through int, in *prompt.TrackerInput) (threadInfo, error) {
	info := threadInfo{byID: map[string]store.Thread{}, placeID: map[string]string{}}
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return info, err
	}
	conns, err := s.st.Connections(ctx, worldID)
	if err != nil {
		return info, err
	}
	keep := map[string]bool{}
	for _, l := range in.New {
		placesNamedIn(keep, locs, l.Content)
	}
	for _, t := range ths {
		keep[t.LocationID] = true
	}
	locs = labelled(locs)
	name := placeNames(locs)
	for _, l := range locs {
		info.placeID[strings.ToLower(l.Name)] = l.ID
	}
	for _, l := range listedPlaces(locs, conns, here, keep) {
		in.Places = append(in.Places, l.Name)
	}
	for _, t := range ths {
		// Catch-up must not resolve a thread or hear a rumour from the future.
		if t.TouchedIdx > through || t.EditedFrom > through {
			info.later = append(info.later, t.Text)
			continue
		}
		ref := prompt.ThreadRef{ID: t.ID, Text: t.Text, Note: t.Note, Place: name[t.LocationID]}
		switch t.Status {
		case store.ThreadOpen:
			if len(in.Threads) < prompt.MaxOpenThreads {
				in.Threads = append(in.Threads, ref)
				info.byID[t.ID] = t
			}
		case store.ThreadSeed:
			in.Rumours = append(in.Rumours, ref)
			info.byID[t.ID] = t
		}
	}
	return info, nil
}

// applyThreads writes a pass's thread changes, snapshotting each thread before it changes.
func (s *ChatService) applyThreads(ctx context.Context, worldID string, d prompt.ThreadDelta, info threadInfo, at int, snap *trackerSnapshot) error {
	saved := map[string]bool{}
	change := func(id string, fn func(*store.Thread)) error {
		t, ok := info.byID[id]
		if !ok {
			return nil
		}
		if !saved[id] {
			saved[id] = true
			snap.Threads = append(snap.Threads, t)
		}
		fn(&t)
		t.TouchedIdx = at
		info.byID[id] = t
		return s.st.SetThread(ctx, t)
	}
	for _, c := range d.Closed {
		if err := change(c.ID, func(t *store.Thread) {
			t.Status, t.ClosedIdx = store.ThreadResolved, at
			if c.Outcome == "faded" {
				t.Status = store.ThreadFaded
			}
		}); err != nil {
			return err
		}
	}
	for _, a := range d.Advanced {
		if err := change(a.ID, func(t *store.Thread) { t.Note = a.Note }); err != nil {
			return err
		}
	}
	for _, h := range d.Heard {
		if err := change(h.ID, func(t *store.Thread) {
			t.Status, t.OpenedIdx = store.ThreadOpen, at
			if h.Note != "" {
				t.Note = h.Note
			}
		}); err != nil {
			return err
		}
	}
	for _, o := range d.Opened {
		t, err := s.st.AddThread(ctx, store.Thread{
			WorldID: worldID, Text: o.Text, Status: store.ThreadOpen, Origin: store.ThreadFromStory,
			LocationID: info.placeID[strings.ToLower(o.Place)], OpenedIdx: at, TouchedIdx: at, ClosedIdx: -1,
		})
		if err != nil {
			return err
		}
		snap.OpenedThreads = append(snap.OpenedThreads, t.ID)
	}
	// Past the cap, the threads touched longest ago fade.
	if d.Empty() {
		return nil
	}
	ths, err := s.st.Threads(ctx, worldID)
	if err != nil {
		return err
	}
	var open []store.Thread
	for _, t := range ths {
		if t.Status == store.ThreadOpen && t.TouchedIdx <= at && t.EditedFrom <= at {
			open = append(open, t)
		}
	}
	for _, t := range fadeOverCap(open) {
		if !saved[t.ID] {
			saved[t.ID] = true
			snap.Threads = append(snap.Threads, t)
		}
		t.Status, t.ClosedIdx = store.ThreadFaded, at
		if err := s.st.SetThread(ctx, t); err != nil {
			return err
		}
	}
	return nil
}

// fadeOverCap returns the open threads past prompt.MaxOpenThreads, touched longest ago first
// to go. open is newest first, as store.Threads lists it.
func fadeOverCap(open []store.Thread) []store.Thread {
	if len(open) <= prompt.MaxOpenThreads {
		return nil
	}
	return open[prompt.MaxOpenThreads:]
}

// undoThreads restores what a pass changed in the threads.
func (s *ChatService) undoThreads(ctx context.Context, worldID string, snap trackerSnapshot, through int) error {
	if len(snap.Threads)+len(snap.OpenedThreads) == 0 {
		return nil
	}
	live, err := s.st.Threads(ctx, worldID)
	if err != nil {
		return err
	}
	restore := make(map[string]bool, len(live))
	for _, t := range live {
		restore[t.ID] = t.EditedFrom <= through
	}
	for _, t := range snap.Threads {
		if !restore[t.ID] {
			continue
		}
		if err := s.st.SetThread(ctx, t); err != nil && err != store.ErrNotFound {
			return err
		}
	}
	for _, id := range snap.OpenedThreads {
		if !restore[id] {
			continue
		}
		if err := s.st.DeleteThread(ctx, id); err != nil && err != store.ErrNotFound {
			return err
		}
	}
	return nil
}

// promptThreads picks what the story prompt shows: up to prompt.PromptThreads open threads,
// the ones at the current place first, then the most recently touched; and at most one seed,
// one about the current place first, then the newest.
func promptThreads(ths []store.Thread, here string) ([]prompt.ThreadRef, *prompt.ThreadRef) {
	var open, seeds []store.Thread
	for _, t := range ths {
		switch t.Status {
		case store.ThreadOpen:
			open = append(open, t)
		case store.ThreadSeed:
			seeds = append(seeds, t)
		}
	}
	atHere := func(list []store.Thread) {
		sort.SliceStable(list, func(i, j int) bool {
			return here != "" && list[i].LocationID == here && list[j].LocationID != here
		})
	}
	atHere(open)
	atHere(seeds)
	ref := func(t store.Thread) prompt.ThreadRef {
		return prompt.ThreadRef{ID: t.ID, Text: t.Text, Note: t.Note}
	}
	var out []prompt.ThreadRef
	for _, t := range open {
		if len(out) == prompt.PromptThreads {
			break
		}
		out = append(out, ref(t))
	}
	var seed *prompt.ThreadRef
	if len(seeds) > 0 {
		r := ref(seeds[0])
		seed = &r
	}
	return out, seed
}

// Read the thread snapshot before a regeneration preview rolls back. The
// actual writer determines which parts can enter the prompt.
func (s *ChatService) sceneThreads(ctx context.Context, sc scene) ([]prompt.ThreadRef, *prompt.ThreadRef) {
	ths, err := s.st.Threads(ctx, sc.world.ID)
	if err != nil || len(ths) == 0 {
		return nil, nil
	}
	here := ""
	if sc.location != nil {
		here = sc.location.ID
	}
	return promptThreads(ths, here)
}

// plantSeed stores the rumour the meanwhile pass planted, replacing any older seed that never
// reached the player: a rumour that did not come up in a whole scene gives way to a fresher one.
func (s *ChatService) plantSeed(ctx context.Context, worldID string, r prompt.NewThread, placeID map[string]string, at int) error {
	ths, err := s.st.Threads(ctx, worldID)
	if err != nil {
		return err
	}
	for _, t := range ths {
		if t.Status == store.ThreadSeed {
			if err := s.st.DeleteThread(ctx, t.ID); err != nil && err != store.ErrNotFound {
				return err
			}
		}
	}
	_, err = s.st.AddThread(ctx, store.Thread{
		WorldID: worldID, Text: r.Text, Status: store.ThreadSeed, Origin: store.ThreadFromSeed,
		LocationID: placeID[strings.ToLower(r.Place)], OpenedIdx: -1, TouchedIdx: at, ClosedIdx: -1,
	})
	return err
}

// wantSeed reports whether the meanwhile pass should plant a rumour, and the open threads it
// must not repeat.
func (s *ChatService) wantSeed(ctx context.Context, worldID string) (bool, []string, error) {
	if !loadTrackerOptions(ctx, s.st).Seeds {
		return false, nil, nil
	}
	ths, err := s.st.Threads(ctx, worldID)
	if err != nil {
		return false, nil, err
	}
	var open []string
	for _, t := range ths {
		if t.Status == store.ThreadOpen {
			open = append(open, t.Text)
		}
	}
	return len(open) < prompt.SeedBelow, open, nil
}

// --- Hand edits. They are not tracker passes: no pass undoes them.

func clipText(v string, n int) string {
	v = strings.Join(strings.Fields(v), " ")
	if r := []rune(v); len(r) > n {
		v = string(r[:n])
	}
	return v
}

// worldThread reads a thread and checks it belongs to the world.
func (s *ChatService) worldThread(ctx context.Context, worldID, threadID string) (store.Thread, error) {
	t, err := s.st.Thread(ctx, threadID)
	if err != nil || t.WorldID != worldID {
		return store.Thread{}, apperr.New(apperr.CodeNotFound, "thread not in world")
	}
	return t, nil
}

// worldPlace checks a location id belongs to the world ("" is no place).
func (s *ChatService) worldPlace(ctx context.Context, worldID, locationID string) (string, error) {
	if locationID == "" {
		return "", nil
	}
	l, err := s.st.Location(ctx, locationID)
	if err != nil || l.WorldID != worldID {
		return "", apperr.New(apperr.CodeNotFound, "location not in world")
	}
	return l.ID, nil
}

// AddThread opens a thread by hand.
func (s *ChatService) AddThread(ctx context.Context, worldID string, in ThreadInput) (TrackerView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return TrackerView{}, err
	}
	text := clipText(in.Text, prompt.MaxThreadText)
	if text == "" {
		return TrackerView{}, apperr.New(apperr.CodeInvalidInput, "thread text is empty")
	}
	loc, err := s.worldPlace(ctx, worldID, in.LocationID)
	if err != nil {
		return TrackerView{}, err
	}
	at, err := s.st.LatestIdx(ctx, worldID)
	if err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	if _, err := s.st.AddThread(ctx, store.Thread{
		WorldID: worldID, Text: text, Note: clipText(in.Note, prompt.MaxThreadNote), Status: store.ThreadOpen,
		Origin: store.ThreadByHand, LocationID: loc, OpenedIdx: at, TouchedIdx: at, ClosedIdx: -1,
	}); err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	return s.Trackers(ctx, worldID)
}

// SaveThread edits a thread's text, note and place.
func (s *ChatService) SaveThread(ctx context.Context, worldID, threadID string, in ThreadInput) (TrackerView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return TrackerView{}, err
	}
	t, err := s.worldThread(ctx, worldID, threadID)
	if err != nil {
		return TrackerView{}, err
	}
	text := clipText(in.Text, prompt.MaxThreadText)
	if text == "" {
		return TrackerView{}, apperr.New(apperr.CodeInvalidInput, "thread text is empty")
	}
	if t.LocationID, err = s.worldPlace(ctx, worldID, in.LocationID); err != nil {
		return TrackerView{}, err
	}
	t.Text, t.Note = text, clipText(in.Note, prompt.MaxThreadNote)
	if err := s.st.SetEditedThread(ctx, t); err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	return s.Trackers(ctx, worldID)
}

// SetThreadStatus opens, resolves or fades a thread. Opening a rumour that has not come up
// yet makes it a thread the player knows.
func (s *ChatService) SetThreadStatus(ctx context.Context, worldID, threadID, status string) (TrackerView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return TrackerView{}, err
	}
	switch status {
	case store.ThreadOpen, store.ThreadResolved, store.ThreadFaded:
	default:
		return TrackerView{}, apperr.New(apperr.CodeInvalidInput, "unknown thread status %q", status)
	}
	t, err := s.worldThread(ctx, worldID, threadID)
	if err != nil {
		return TrackerView{}, err
	}
	at, err := s.st.LatestIdx(ctx, worldID)
	if err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	if status == store.ThreadOpen {
		if t.Status == store.ThreadSeed {
			t.OpenedIdx = at
		}
		t.ClosedIdx = -1
	} else {
		t.ClosedIdx = at
	}
	t.Status, t.TouchedIdx = status, at
	if err := s.st.SetEditedThread(ctx, t); err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	return s.Trackers(ctx, worldID)
}

// DeleteThread forgets a thread, or discards a rumour that has not come up.
func (s *ChatService) DeleteThread(ctx context.Context, worldID, threadID string) (TrackerView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return TrackerView{}, err
	}
	if _, err := s.worldThread(ctx, worldID, threadID); err != nil {
		return TrackerView{}, err
	}
	if err := s.st.DeleteThread(ctx, threadID); err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	return s.Trackers(ctx, worldID)
}
