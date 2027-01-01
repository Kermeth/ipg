package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// Trackers are app state the model reads but never writes directly. After each reply a small
// structured call (the tracker pass) reports what changed; Go validates and applies it, and
// records what it overwrote so the latest pass can be undone when the reply it read changes.
// The pass runs in the background: anything the user does stops it.

const trackerOptionsKey = "trackers.options"

// trackerBefore is how many already-read lines the pass sees ahead of the new ones.
const trackerBefore = 2

// One extra catch-up pass when needed. Leave idle time for memory extraction.
const trackerBatchesPerRun = 2

// TrackerOptions says whether the pass runs after each reply and what it may change.
type TrackerOptions struct {
	Auto      bool `json:"auto"`
	Time      bool `json:"time"`
	Wardrobe  bool `json:"wardrobe"`
	Relations bool `json:"relations"`
	Presence  bool `json:"presence"`
	Threads   bool `json:"threads"`
	Positions bool `json:"positions"`
	// Seeds lets the off-screen pass plant a rumour while few threads are open.
	Seeds bool `json:"seeds"`
}

func (o TrackerOptions) kinds() prompt.TrackerKinds {
	return prompt.TrackerKinds{Time: o.Time, Wardrobe: o.Wardrobe, Relations: o.Relations, Presence: o.Presence, Threads: o.Threads,
		Positions: o.Positions}
}

func loadTrackerOptions(ctx context.Context, st *store.Store) TrackerOptions {
	o := TrackerOptions{Auto: true, Time: true, Wardrobe: true, Relations: true, Presence: true, Threads: true, Seeds: true, Positions: true}
	if raw, err := st.Setting(ctx, trackerOptionsKey, ""); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &o)
	}
	return o
}

func saveTrackerOptions(ctx context.Context, st *store.Store, o TrackerOptions) error {
	raw, _ := json.Marshal(o)
	return st.SetSetting(ctx, trackerOptionsKey, string(raw))
}

// TrackedCharacter is one person in the trackers panel.
type TrackedCharacter struct {
	CastEntry
	State store.CharacterState `json:"state"`
}

// TrackerChange is one recorded pass that changed something.
type TrackerChange struct {
	ID        string              `json:"id"`
	MessageID string              `json:"messageId"`
	Delta     prompt.TrackerDelta `json:"delta"`
}

// TrackerView is everything the trackers panel draws.
type TrackerView struct {
	Options TrackerOptions `json:"options"`
	// Characters is the player, then everyone present, then the rest of the cast.
	Characters []TrackedCharacter `json:"characters"`
	// Changes are the latest passes that changed something, newest first.
	Changes []TrackerChange `json:"changes"`
	// CanUndo is true when there is a pass to undo.
	CanUndo bool `json:"canUndo"`
	// Unread counts messages the pass has not read yet.
	Unread int `json:"unread"`
	// Running is true while a background pass works on this world.
	Running bool `json:"running"`
	// Threads are every thread and seed, the most recently touched first; Places are the
	// places one may point at.
	Threads []store.Thread `json:"threads"`
	Places  []ThreadPlace  `json:"places"`
	// Spots are the named parts of the scene's place, for the spot field.
	Spots []string `json:"spots"`
}

// trackerSnapshot is what a pass overwrote. Time and presence are undone from the delta.
type trackerSnapshot struct {
	TrackedIdx int `json:"trackedIdx"`
	// A pass can read several lines. Older snapshots only identify the last
	// message, via TrackerUpdate.MessageID.
	ReadIDs []string               `json:"readIds,omitempty"`
	SceneID string                 `json:"sceneId"`
	States  []store.CharacterState `json:"states"`
	Arrived []string               `json:"arrived"` // character ids
	Left    []string               `json:"left"`
	// Threads are the threads the pass changed, as they were; OpenedThreads the ones it opened.
	Threads       []store.Thread `json:"threads,omitempty"`
	OpenedThreads []string       `json:"openedThreads,omitempty"`
	// LocationSpots are the place's spots before the pass added some (LocationID says which
	// place); MsgSpots is what the read message recorded of where people stood before.
	LocationID    string   `json:"locationId,omitempty"`
	LocationSpots []string `json:"locationSpots,omitempty"`
	MsgID         string   `json:"msgId,omitempty"`
	MsgSpots      *string  `json:"msgSpots,omitempty"`
	// MsgMoods are the moods the pass recorded over on the messages it read, by message id.
	MsgMoods map[string]string `json:"msgMoods,omitempty"`
}

// Trackers returns the trackers panel's state.
func (s *ChatService) Trackers(ctx context.Context, worldID string) (TrackerView, error) {
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return TrackerView{}, err
	}
	cast, err := castOf(ctx, s.st, worldID, sc.sceneID)
	if err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	v := TrackerView{Options: loadTrackerOptions(ctx, s.st), Running: s.queue.backgroundFor(worldID)}
	var player, present, rest []TrackedCharacter
	for _, c := range cast {
		tc := TrackedCharacter{CastEntry: c, State: stateOf(sc.states, c.ID)}
		// The panel shows (and edits) only a position that still holds, and the garments that
		// show in this scene (an outfit never split yet shows split, as the prompt sees it).
		tc.State.Position, tc.State.Spot = c.Position, c.Spot
		tc.State.Outfit = visibleOutfit(tc.State, sc.sceneID)
		tc.State.Garments = storeGarmentsOf(visibleGarments(tc.State, sc.sceneID))
		switch {
		case c.IsPlayer:
			player = append(player, tc)
		case c.Present:
			present = append(present, tc)
		default:
			rest = append(rest, tc)
		}
	}
	v.Characters = append(append(player, present...), rest...)

	ups, err := s.st.TrackerUpdates(ctx, worldID, 30)
	if err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	v.CanUndo = len(ups) > 0
	v.Changes = []TrackerChange{}
	for _, u := range ups {
		var d prompt.TrackerDelta
		if json.Unmarshal([]byte(u.Delta), &d) == nil && !d.Empty() && len(v.Changes) < 10 {
			v.Changes = append(v.Changes, TrackerChange{ID: u.ID, MessageID: u.MessageID, Delta: d})
		}
	}
	idx, err := s.st.TrackedIdx(ctx, worldID)
	if err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	if v.Unread, err = s.st.CountStoryAfter(ctx, worldID, idx); err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	if v.Threads, err = s.st.Threads(ctx, worldID); err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	v.Places = []ThreadPlace{}
	for _, l := range locs {
		v.Places = append(v.Places, ThreadPlace{ID: l.ID, Name: l.Name})
	}
	v.Spots = []string{}
	if sc.location != nil {
		v.Spots = sc.location.Spots
	}
	return v, nil
}

// visiblePosition is a stored position while it still holds: set in this scene, after the
// character last joined it. Leaving and coming back later, or travelling, hides an old one
// without anything being written, so undoing presence needs no position bookkeeping.
func visiblePosition(st store.CharacterState, sceneID string, joined map[string]int) string {
	if !positionHolds(st, sceneID, joined) {
		return ""
	}
	return st.Position
}

// visibleSpot is a stored spot while it still holds, under the same stamp as the position.
func visibleSpot(st store.CharacterState, sceneID string, joined map[string]int) string {
	if !positionHolds(st, sceneID, joined) {
		return ""
	}
	return st.Spot
}

func positionHolds(st store.CharacterState, sceneID string, joined map[string]int) bool {
	if (st.Position == "" && st.Spot == "") || st.PositionScene != sceneID {
		return false
	}
	j, ok := joined[st.CharacterID]
	return !ok || st.PositionIdx >= j
}

// addSpots appends new names to a place's spots, skipping ones it has, up to
// prompt.MaxSpots, and reports the spots it had before (nil when nothing was added).
func addSpots(ctx context.Context, st *store.Store, loc *store.Location, names ...string) ([]string, error) {
	if loc == nil {
		return nil, nil
	}
	before := loc.Spots
	next := append([]string{}, before...)
	for _, n := range names {
		if n == "" || len(next) >= prompt.MaxSpots || slices.ContainsFunc(next, func(k string) bool { return prompt.SpotKey(k) == prompt.SpotKey(n) }) {
			continue
		}
		next = append(next, n)
	}
	if len(next) == len(before) {
		return nil, nil
	}
	if err := st.SetSpots(ctx, loc.ID, next); err != nil {
		return nil, err
	}
	loc.Spots = next
	if before == nil {
		before = []string{}
	}
	return before, nil
}

func stateOf(states map[string]store.CharacterState, id string) store.CharacterState {
	st, ok := states[id]
	if !ok {
		return store.CharacterState{CharacterID: id, Inventory: []string{}}
	}
	return st
}

// SetTrackerOptions saves which trackers update after each reply. Options are app-wide.
func (s *ChatService) SetTrackerOptions(ctx context.Context, worldID string, o TrackerOptions) (TrackerView, error) {
	if err := saveTrackerOptions(ctx, s.st, o); err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	return s.Trackers(ctx, worldID)
}

// StateInput is a hand edit of one character's trackers.
type StateInput struct {
	// Garments, when any are given, are what they wear and make the outfit; otherwise Outfit
	// is taken as a phrase and split into garments when they are next read.
	Garments  []store.Garment `json:"garments"`
	Outfit    string          `json:"outfit"`
	Inventory []string        `json:"inventory"`
	Mood      string          `json:"mood"`
	Relation  string          `json:"relation"`
	Closeness int             `json:"closeness"`
	Position  string          `json:"position"`
	Spot      string          `json:"spot"`
}

// SaveState sets a character's trackers by hand. Hand edits are not tracker passes: they are
// never undone by one.
func (s *ChatService) SaveState(ctx context.Context, worldID, characterID string, in StateInput) (TrackerView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return TrackerView{}, err
	}
	c, err := s.st.Character(ctx, characterID)
	if err != nil || c.WorldID != worldID {
		return TrackerView{}, apperr.New(apperr.CodeNotFound, "character not in world")
	}
	clip := func(v string, n int) string {
		v = strings.Join(strings.Fields(v), " ")
		if r := []rune(v); len(r) > n {
			v = string(r[:n])
		}
		return v
	}
	inv := []string{}
	for _, it := range in.Inventory {
		if it = clip(it, prompt.MaxItem); it != "" && len(inv) < prompt.MaxInventory {
			inv = append(inv, it)
		}
	}
	st := store.CharacterState{
		CharacterID: characterID,
		Outfit:      clip(in.Outfit, prompt.MaxOutfit),
		Inventory:   inv,
		Mood:        clip(in.Mood, prompt.MaxMood),
		Relation:    clip(in.Relation, prompt.MaxRelation),
		Closeness:   min(max(in.Closeness, -prompt.MaxCloseness), prompt.MaxCloseness),
	}
	if c.IsPlayer {
		st.Relation, st.Closeness = "", 0
	}
	// The position keeps its presence unless the edit changed it; a new one holds from now.
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return TrackerView{}, err
	}
	cur := stateOf(sc.states, characterID)
	st.Position, st.PositionScene, st.PositionIdx, st.Spot = cur.Position, cur.PositionScene, cur.PositionIdx, cur.Spot
	pos, spot := clip(in.Position, prompt.MaxPosition), clip(in.Spot, prompt.MaxSpot)
	if sc.location == nil {
		spot = ""
	} else {
		// A spot typed as the place names it takes the place's own spelling.
		for _, k := range sc.location.Spots {
			if prompt.SpotKey(k) == prompt.SpotKey(spot) {
				spot = k
			}
		}
	}
	if gs := cleanGarments(in.Garments); len(gs) > 0 {
		st = withGarments(st, gs, sc.sceneID)
	}
	if err := s.st.Atomic(ctx, func(tx *store.Store) error {
		next, err := tx.NextIdx(ctx, worldID)
		if err != nil {
			return err
		}
		if pos != visiblePosition(cur, sc.sceneID, sc.joined) || spot != visibleSpot(cur, sc.sceneID, sc.joined) {
			st.Position, st.PositionScene, st.PositionIdx, st.Spot = pos, sc.sceneID, next, spot
			if _, err := addSpots(ctx, tx, sc.location, spot); err != nil {
				return err
			}
		}
		st.EditedFrom = editedFrom(cur, st, sc.sceneID, next)
		return tx.SetEditedState(ctx, st)
	}); err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	return s.Trackers(ctx, worldID)
}

// UndoTrackers undoes the latest tracker pass.
func (s *ChatService) UndoTrackers(ctx context.Context, worldID string) (TrackerView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return TrackerView{}, err
	}
	ups, err := s.st.TrackerUpdates(ctx, worldID, 1)
	if err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	if len(ups) == 0 {
		return TrackerView{}, apperr.New(apperr.CodeNothingToRetry, "no tracker pass to undo")
	}
	if err := s.st.Atomic(ctx, func(tx *store.Store) error {
		return (&ChatService{st: tx}).undoPass(ctx, worldID, ups[0])
	}); err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	s.queue.report(EventTrackers, TrackersUpdated{WorldID: worldID})
	return s.Trackers(ctx, worldID)
}

// UpdateTrackers runs one undoable pass now, even when automatic updates are off.
// The panel reports how many more lines are waiting.
func (s *ChatService) UpdateTrackers(ctx context.Context, worldID string) (TrackerView, error) {
	opts := loadTrackerOptions(ctx, s.st)
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		return s.track(ctx, worldID, opts.kinds())
	})
	if err != nil {
		return TrackerView{}, err
	}
	return s.Trackers(ctx, worldID)
}

// revisionChanges are published only once the replacement and its undo have committed.
type revisionChanges struct {
	places, trackers bool
}

// revise changes a message and invalidates what depended on it as one operation.
// The callback only writes the replacement. No model work belongs in this transaction.
func (s *ChatService) revise(ctx context.Context, m store.Message, write func(*store.Store) error) error {
	var changes revisionChanges
	err := s.st.Atomic(ctx, func(tx *store.Store) error {
		local := ChatService{st: tx}
		if err := local.retrack(ctx, m, &changes); err != nil {
			return err
		}
		return write(tx)
	})
	if err != nil {
		return codedStorageErr(err)
	}
	if changes.places {
		s.queue.report(EventMap, MapUpdated{WorldID: m.WorldID})
	}
	if changes.trackers {
		s.queue.report(EventTrackers, TrackersUpdated{WorldID: m.WorldID})
	}
	return nil
}

// retrack undoes the latest pass when it read m, because m is about to change (a new swipe,
// a continuation, an edit or a deletion). The next pass reads it again. Memory windows holding
// m are marked for extraction again in the same breath.
func (s *ChatService) retrack(ctx context.Context, m store.Message, changes *revisionChanges) error {
	worldID := m.WorldID
	if err := s.st.MarkWindowsDirty(ctx, worldID, m.Idx); err != nil {
		return err
	}
	// Changing the transcript also moves on from any roll a reply was waiting on, and takes
	// off the map the places this message brought onto it.
	if err := s.st.ClearPendingRoll(ctx, worldID); err != nil {
		return err
	}
	if err := s.ungrow(ctx, worldID, m, changes); err != nil {
		return err
	}
	ups, err := s.st.TrackerUpdates(ctx, worldID, 1)
	if err != nil || len(ups) == 0 {
		return err
	}
	if ups[0].MessageID != m.ID {
		var snap trackerSnapshot
		if err := json.Unmarshal([]byte(ups[0].Before), &snap); err != nil {
			return err
		}
		if !slices.Contains(snap.ReadIDs, m.ID) {
			return nil
		}
	}
	changes.trackers = true
	return s.undoPass(ctx, worldID, ups[0])
}

// undoPass restores what a pass overwrote and forgets it.
func (s *ChatService) undoPass(ctx context.Context, worldID string, u store.TrackerUpdate) error {
	var d prompt.TrackerDelta
	var snap trackerSnapshot
	_ = json.Unmarshal([]byte(u.Delta), &d)
	if err := json.Unmarshal([]byte(u.Before), &snap); err != nil {
		return err
	}
	// A later journey can advance the cursor without a tracker pass.
	// Compare corrections against the last line the pass actually read.
	last, err := s.st.Message(ctx, u.MessageID)
	if err != nil && err != store.ErrNotFound {
		return err
	}
	if err == store.ErrNotFound {
		last.Idx = snap.TrackedIdx + 1
	}
	if err := s.undoThreads(ctx, worldID, snap, last.Idx); err != nil {
		return err
	}
	states, err := s.st.States(ctx, worldID)
	if err != nil {
		return err
	}
	for _, st := range snap.States {
		cur := states[st.CharacterID]
		st = keepEdits(st, cur, cur.EditedFrom, last.Idx)
		if err := s.st.SetState(ctx, st); err != nil && err != store.ErrNotFound {
			return err
		}
	}
	if d.Minutes > 0 {
		setFrom, err := s.st.ClockSetFrom(ctx, worldID)
		if err != nil {
			return err
		}
		if last.Idx >= setFrom {
			if err := s.st.AdvanceClock(ctx, worldID, -d.Minutes); err != nil {
				return err
			}
		}
	}
	open, err := s.st.OpenScene(ctx, worldID)
	if err != nil {
		return err
	}
	if open.ID == snap.SceneID {
		for _, id := range snap.Arrived {
			if err := leaveScene(ctx, s.st, worldID, open, id); err != nil && err != store.ErrNotFound {
				return err
			}
		}
		for _, id := range snap.Left {
			if err := joinScene(ctx, s.st, worldID, open, id); err != nil && err != store.ErrNotFound {
				return err
			}
		}
	}
	if snap.LocationID != "" {
		// If a manual correction named a spot after this pass, its position
		// and the place's list of spots need to stay in agreement.
		for _, spot := range editedSpots(states, snap.SceneID, last.Idx) {
			if !slices.Contains(snap.LocationSpots, spot) && len(snap.LocationSpots) < prompt.MaxSpots {
				snap.LocationSpots = append(snap.LocationSpots, spot)
			}
		}
		if err := s.st.SetSpots(ctx, snap.LocationID, snap.LocationSpots); err != nil && err != store.ErrNotFound {
			return err
		}
	}
	if snap.MsgSpots != nil {
		if err := s.st.SetMessageSpots(ctx, snap.MsgID, *snap.MsgSpots); err != nil {
			return err
		}
	}
	for id, mood := range snap.MsgMoods {
		if err := s.st.SetMessageMood(ctx, id, mood); err != nil {
			return err
		}
	}
	if err := s.st.SetTrackedIdx(ctx, worldID, snap.TrackedIdx); err != nil {
		return err
	}
	return s.st.DeleteTrackerUpdate(ctx, u.ID)
}

// track is one manual tracker pass.
func (s *ChatService) track(ctx context.Context, worldID string, kinds prompt.TrackerKinds) error {
	_, err := s.trackNext(ctx, worldID, kinds)
	return err
}

// trackNext reads a bounded prefix from the cursor, even when the backlog
// extends beyond the loaded chat. Only a committed pass can request another.
func (s *ChatService) trackNext(ctx context.Context, worldID string, kinds prompt.TrackerKinds) (bool, error) {
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return false, err
	}
	read, err := s.st.TrackedIdx(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	pending, err := s.st.StoryAfter(ctx, worldID, read, prompt.TrackerNewLines+1)
	if err != nil {
		return false, codedStorageErr(err)
	}
	if len(pending) == 0 {
		if last := lastIdx(sc.msgs); last > read {
			return false, codedStorageErr(s.st.SetTrackedIdx(ctx, worldID, last))
		}
		return false, nil
	}
	var ths []store.Thread
	if kinds.Threads {
		ths, err = s.st.Threads(ctx, worldID)
		if err != nil {
			return false, codedStorageErr(err)
		}
	}
	first := pending[0]
	cut := editBoundary(sc.states, ths, first.Idx, pending[len(pending)-1].Idx)
	setFrom, err := s.st.ClockSetFrom(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	if first.Idx < setFrom {
		cut = min(cut, setFrom)
		kinds.Time = false
	}
	n := 1
	for n < len(pending) && n < prompt.TrackerNewLines && pending[n].SceneID == first.SceneID && pending[n].Idx < cut {
		n++
	}
	sc.msgs = pending[:n]
	more := n < len(pending)
	prev, err := s.st.MessagesBefore(ctx, worldID, first.Idx, trackerBefore)
	if err != nil {
		return false, codedStorageErr(err)
	}
	var before []store.Message
	for i, m := range prev {
		if m.SceneID != first.SceneID {
			continue
		}
		if m.Role == store.RoleSystem && i == len(prev)-1 {
			kinds.Time = false // Travel and scene openings already advanced the clock.
		}
		if remembered(m) {
			before = append(before, m)
		}
	}

	// A catch-up pass recovers durable changes for those present during the
	// batch. Only a pass reaching the live end may move today's cast.
	closed := first.SceneID != sc.sceneID
	if more || closed {
		ids, err := s.st.WitnessesInRange(ctx, worldID, first.Idx, sc.msgs[n-1].Idx)
		if err != nil {
			return false, codedStorageErr(err)
		}
		sc.present = nil
		for _, c := range sc.cast {
			if !c.IsPlayer && slices.Contains(ids, c.ID) {
				sc.present = append(sc.present, c)
			}
		}
		if closed {
			sc.sceneID = first.SceneID
			kinds.Time = false
		}
		// A movement applied now would change presence at today's counter.
		// Don't stamp old spots onto the current map either.
		kinds.Presence, kinds.Positions = false, false
		sc.location = nil
	}
	now := sc.clock.String()
	if first.Idx < setFrom || closed {
		// Avoid showing a later manual clock or calendar to an old scene.
		now = ""
		if first.Clock >= 0 {
			now = world.At(first.Clock, "").String()
		}
	}
	if err := s.trackBatch(ctx, sc, read, before, kinds, ths, now); err != nil {
		return false, err
	}
	return more, nil
}

func (s *ChatService) trackBatch(ctx context.Context, sc scene, read int, before []store.Message, kinds prompt.TrackerKinds, ths []store.Thread, now string) error {
	worldID := sc.world.ID
	fresh := sc.msgs
	lastRead := fresh[len(fresh)-1]

	byName := map[string]store.Character{}
	people := append([]store.Character{sc.player}, sc.present...)
	in := prompt.TrackerInput{
		PlayerName: sc.player.Name,
		Now:        now,
		Before:     toLines(before),
		New:        toLines(fresh),
		Kinds:      kinds,
	}
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return codedStorageErr(err)
	}
	if sc.location != nil {
		in.Place, in.Spots = sc.location.Name, prompt.PlaceSpots(sc.location.Name, sc.location.Spots)
		if kinds.Positions {
			in.OtherPlaces = aroundPlace(locs, sc.location.ID)
		}
	}
	// Hide later corrections in the historical request. Applying the pass
	// still needs the actual state.
	for _, c := range people {
		byName[c.Name] = c
		st := stateOf(sc.states, c.ID)
		before := keepEdits(st, store.CharacterState{}, st.EditedFrom, lastRead.Idx)
		in.Present = append(in.Present, trackedState(c, sc, before))
	}
	for _, c := range sc.cast {
		if !c.IsPlayer && !isPresent(sc.present, c.ID) {
			byName[c.Name] = c
			in.Absent = append(in.Absent, c.Name)
		}
	}
	conns, err := s.st.Connections(ctx, worldID)
	if err != nil {
		return codedStorageErr(err)
	}
	in.NextDoor = nextDoor(sc, locs, conns)
	var threads threadInfo
	if kinds.Threads {
		if threads, err = s.threadPassInput(ctx, worldID, sc.open.LocationID, locs, ths, lastRead.Idx, &in); err != nil {
			return codedStorageErr(err)
		}
	}

	client := s.settings.llmClient()
	if client == nil {
		return apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	// Only KoboldCpp enforces the grammar; anywhere else the prompt must state the shape.
	if info, _ := s.settings.serverInfo(ctx); !info.Kobold {
		in.Shape = true
	}
	s.queue.stage(worldID, StageTracking)
	msgs, grammar := prompt.BuildTracker(in)
	t := 0.2
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Tracker,
		Messages:  msgs,
		MaxTokens: prompt.TrackerMaxTokens,
		Samplers:  llm.Samplers{Temperature: &t},
		Grammar:   grammar,
	})
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		// Pre-empted: the user has moved on, and what was read may be about to change.
		return apperr.New(apperr.CodeLLMAborted, "tracker pass stopped")
	}
	d, err := prompt.ParseTracker(res.Text, in)
	s.capture(capture.Record{Purpose: capture.Tracker, WorldID: worldID, MsgIdx: lastRead.Idx,
		Messages: msgs, Grammar: grammar}, in, res.Text, d, err)
	noted(ctx, func(n *ActivityEntry) { n.Capture, n.MsgIdx = capture.Tracker, lastRead.Idx })
	if err != nil {
		return apperr.New(apperr.CodeLLMBadResponse, "%v", err)
	}
	d.Characters = respectEdits(d.Characters, byName, sc.states, lastRead.Idx)
	if len(threads.later) > 0 {
		d.Threads.Opened = slices.DeleteFunc(d.Threads.Opened, func(t prompt.NewThread) bool {
			return prompt.SimilarThread(t.Text, threads.later)
		})
	}
	snap := trackerSnapshot{TrackedIdx: read, SceneID: sc.sceneID, States: []store.CharacterState{}}
	for _, m := range fresh {
		snap.ReadIDs = append(snap.ReadIDs, m.ID)
	}
	// A foreground turn may pre-empt this pass even during its writes. The
	// changes, read cursor and undo record must all survive or all roll back.
	if err := s.st.Atomic(ctx, func(tx *store.Store) error {
		// The clock panel can set an absolute time during the model call.
		// Check again inside the same transaction that records the delta.
		if d.Minutes > 0 {
			setFrom, err := tx.ClockSetFrom(ctx, worldID)
			if err != nil {
				return err
			}
			if lastRead.Idx < setFrom {
				d.Minutes = 0
			}
		}
		local := ChatService{st: tx}
		return local.applyPass(ctx, sc, d, byName, threads, snap, lastRead)
	}); err != nil {
		return codedStorageErr(err)
	}
	s.queue.report(EventTrackers, TrackersUpdated{WorldID: worldID})
	noted(ctx, func(n *ActivityEntry) {
		n.Code, n.N = "trackersNone", 0
		if !d.Empty() {
			n.Code = "trackersChanged"
			n.N = len(d.Characters) + len(d.Arrived) + len(d.Left) + d.Threads.Count()
			n.M = d.Minutes
			if n.N == 0 && len(d.NewSpots) == 0 {
				n.Code = "trackersTime"
			}
		}
	})
	return nil
}

// applyPass writes a pass's changes and records what they overwrote.
func (s *ChatService) applyPass(ctx context.Context, sc scene, d prompt.TrackerDelta, byName map[string]store.Character, threads threadInfo, snap trackerSnapshot, last store.Message) error {
	// spotNow is where each person stands after the pass, by id, starting from what holds.
	spotNow := map[string]string{}
	for _, c := range append([]store.Character{sc.player}, sc.present...) {
		spotNow[c.ID] = visibleSpot(stateOf(sc.states, c.ID), sc.sceneID, sc.joined)
	}
	// A position holds from the counter now: an arrival below joins at this same counter.
	counter, err := s.st.NextIdx(ctx, sc.world.ID)
	if err != nil {
		return err
	}
	// moodNow is everyone's mood after the pass, by id, for the faces of the messages it read.
	moodNow := map[string]string{}
	for _, st := range sc.states {
		moodNow[st.CharacterID] = st.Mood
	}
	for _, cd := range d.Characters {
		c, ok := byName[cd.Name]
		if !ok {
			continue
		}
		cur := stateOf(sc.states, c.ID)
		snap.States = append(snap.States, cur)
		next := cur
		next.Inventory = prompt.ApplyItems(cur.Inventory, cd.Gained, cd.Lost)
		if cd.Position != nil || cd.Spot != nil {
			// A new stamp would bring back a stale half, so start from what still holds.
			next.Position, next.Spot = visiblePosition(cur, sc.sceneID, sc.joined), visibleSpot(cur, sc.sceneID, sc.joined)
			if cd.Position != nil {
				next.Position = *cd.Position
			}
			if cd.Spot != nil {
				next.Spot = *cd.Spot
			}
			next.PositionScene, next.PositionIdx = sc.sceneID, counter
		}
		spotNow[c.ID] = visibleSpot(next, sc.sceneID, sc.joined)
		switch {
		case len(cd.Clothes) > 0:
			next = withGarments(next, prompt.ApplyClothes(promptGarments(cur), cd.Clothes, sc.sceneID), sc.sceneID)
		case cd.Outfit != nil:
			// A whole outfit, from an older answer: everything in it worn.
			next = withGarments(next, prompt.SplitOutfit(*cd.Outfit), sc.sceneID)
		}
		if cd.Mood != nil {
			next.Mood = *cd.Mood
		}
		moodNow[c.ID] = next.Mood
		if cd.Relation != nil {
			next.Relation = *cd.Relation
		}
		next.Closeness = min(max(cur.Closeness+cd.Closeness, -prompt.MaxCloseness), prompt.MaxCloseness)
		if err := s.st.SetState(ctx, next); err != nil {
			return err
		}
	}
	if d.Minutes > 0 {
		if err := s.st.AdvanceClock(ctx, sc.world.ID, d.Minutes); err != nil {
			return err
		}
	}
	for _, name := range d.Arrived {
		if c, ok := byName[name]; ok {
			if err := joinScene(ctx, s.st, sc.world.ID, sc.open, c.ID); err != nil {
				return err
			}
			snap.Arrived = append(snap.Arrived, c.ID)
		}
	}
	for _, name := range d.Left {
		if c, ok := byName[name]; ok {
			if err := leaveScene(ctx, s.st, sc.world.ID, sc.open, c.ID); err != nil {
				return err
			}
			snap.Left = append(snap.Left, c.ID)
		}
	}
	if err := s.applyThreads(ctx, sc.world.ID, d.Threads, threads, last.Idx, &snap); err != nil {
		return err
	}
	if err := s.applySpots(ctx, sc, d, byName, spotNow, last, &snap); err != nil {
		return err
	}
	if err := s.applyMoods(ctx, sc, moodNow, snap.TrackedIdx, last.Idx, &snap); err != nil {
		return err
	}
	if err := s.st.SetTrackedIdx(ctx, sc.world.ID, last.Idx); err != nil {
		return err
	}
	delta, _ := json.Marshal(d)
	before, _ := json.Marshal(snap)
	_, err = s.st.AddTrackerUpdate(ctx, sc.world.ID, last.ID, string(delta), string(before))
	return err
}

// applySpots adds the parts of the place the pass found, and records on the message it read
// where everyone stood after it, for memory's earshot. Both are undone with the pass.
func (s *ChatService) applySpots(ctx context.Context, sc scene, d prompt.TrackerDelta, byName map[string]store.Character,
	spotNow map[string]string, last store.Message, snap *trackerSnapshot) error {
	if sc.location == nil {
		return nil
	}
	before, err := addSpots(ctx, s.st, sc.location, d.NewSpots...)
	if err != nil {
		return err
	}
	if before != nil {
		snap.LocationID, snap.LocationSpots = sc.location.ID, before
	}
	for _, name := range d.Left {
		if c, ok := byName[name]; ok {
			delete(spotNow, c.ID)
		}
	}
	at := map[string]string{}
	for _, c := range sc.cast {
		if spot := spotNow[c.ID]; spot != "" && sc.states[c.ID].EditedFrom.Position <= last.Idx {
			at[c.Name] = spot
		}
	}
	prev, err := s.st.MessageSpots(ctx, last.ID)
	if err != nil {
		return err
	}
	raw := ""
	if len(at) > 0 {
		b, _ := json.Marshal(at)
		raw = string(b)
	}
	if raw == prev {
		return nil
	}
	snap.MsgID, snap.MsgSpots = last.ID, &prev
	return s.st.SetMessageSpots(ctx, last.ID, raw)
}

// applyMoods records on each message the pass read the mood its speaker is in after it, so
// the message keeps the face it was said with. Undone with the pass.
func (s *ChatService) applyMoods(ctx context.Context, sc scene, moodNow map[string]string, read, last int, snap *trackerSnapshot) error {
	for _, m := range sc.msgs {
		if m.Idx <= read || m.Idx > last || m.SpeakerID == "" || sc.states[m.SpeakerID].EditedFrom.Mood > last {
			continue
		}
		mood := moodNow[m.SpeakerID]
		if mood == m.Mood {
			continue
		}
		if snap.MsgMoods == nil {
			snap.MsgMoods = map[string]string{}
		}
		snap.MsgMoods[m.ID] = m.Mood
		if err := s.st.SetMessageMood(ctx, m.ID, mood); err != nil {
			return err
		}
	}
	return nil
}

// storyTracker leaves appearance and position visible. The inventory may
// contain concealed objects, and free-text moods and relationships can give
// away private information. Only the owner and narrator get those fields.
// The state update pass still reads trackedChar directly.
func storyTracker(c store.Character, sc scene, actor string) prompt.TrackedChar {
	t := trackedChar(c, sc)
	if actor != "" && actor != c.ID {
		t.Inventory = nil
		t.Mood, t.Relation, t.Closeness = "", "", 0
	}
	return t
}

// trackedChar is a character's state as the prompt package sees it.
func trackedChar(c store.Character, sc scene) prompt.TrackedChar {
	return trackedState(c, sc, stateOf(sc.states, c.ID))
}

func trackedState(c store.Character, sc scene, st store.CharacterState) prompt.TrackedChar {
	return prompt.TrackedChar{
		Name:      c.Name,
		IsPlayer:  c.IsPlayer,
		Outfit:    visibleOutfit(st, sc.sceneID),
		Garments:  visibleGarments(st, sc.sceneID),
		Inventory: st.Inventory,
		Mood:      st.Mood,
		Relation:  st.Relation,
		Closeness: st.Closeness,
		Position:  visiblePosition(st, sc.sceneID, sc.joined),
		Spot:      visibleSpot(st, sc.sceneID, sc.joined),
	}
}

// Who counts as next door: a few people, within a call. The rooms of a flat are two minutes apart
// through its door; a city holds its places the same way, and its whole cast is not in earshot.
const (
	nextDoorMinutes = 2
	maxNextDoor     = 4
)

// nextDoor names, for each absent character close by in another part of whatever outermost place
// the scene is in, the place they are at, the nearest first.
func nextDoor(sc scene, locs []store.Location, conns []store.Connection) []prompt.PersonAt {
	here := sc.open.LocationID
	if here == "" {
		return nil
	}
	tree := store.PlaceTree(locs)
	away := world.Distances(here, edgesOf(conns))
	var near []store.Character
	for _, c := range sc.cast {
		m, reached := away[c.LocationID]
		if !c.IsPlayer && reached && m <= nextDoorMinutes && c.LocationID != here && !isPresent(sc.present, c.ID) && tree.Together(c.LocationID, here) {
			near = append(near, c)
		}
	}
	slices.SortStableFunc(near, func(a, b store.Character) int { return away[a.LocationID] - away[b.LocationID] })
	var out []prompt.PersonAt
	for _, c := range near[:min(len(near), maxNextDoor)] {
		for _, l := range locs {
			if l.ID == c.LocationID {
				out = append(out, prompt.PersonAt{Name: c.Name, Place: l.Name})
			}
		}
	}
	return out
}
