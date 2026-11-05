package app

import (
	"context"
	"encoding/json"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Trackers are app state the model reads but never writes directly. After each reply a small
// structured call (the tracker pass) reports what changed; Go validates and applies it, and
// records what it overwrote so the latest pass can be undone when the reply it read changes.
// The pass runs in the background: anything the user does stops it.

const trackerOptionsKey = "trackers.options"

// trackerBefore is how many already-read lines the pass sees ahead of the new ones.
const trackerBefore = 2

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
}

// trackerSnapshot is what a pass overwrote. Time and presence are undone from the delta.
type trackerSnapshot struct {
	TrackedIdx int                    `json:"trackedIdx"`
	SceneID    string                 `json:"sceneId"`
	States     []store.CharacterState `json:"states"`
	Arrived    []string               `json:"arrived"` // character ids
	Left       []string               `json:"left"`
	// Threads are the threads the pass changed, as they were; OpenedThreads the ones it opened.
	Threads       []store.Thread `json:"threads,omitempty"`
	OpenedThreads []string       `json:"openedThreads,omitempty"`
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
		// The panel shows (and edits) only a position that still holds.
		tc.State.Position = c.Position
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
	return v, nil
}

// visiblePosition is a stored position while it still holds: set in this scene, after the
// character last joined it. Leaving and coming back later, or travelling, hides an old one
// without anything being written, so undoing presence needs no position bookkeeping.
func visiblePosition(st store.CharacterState, sceneID string, joined map[string]int) string {
	if st.Position == "" || st.PositionScene != sceneID {
		return ""
	}
	if j, ok := joined[st.CharacterID]; ok && st.PositionIdx < j {
		return ""
	}
	return st.Position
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
	Outfit    string   `json:"outfit"`
	Inventory []string `json:"inventory"`
	Mood      string   `json:"mood"`
	Relation  string   `json:"relation"`
	Closeness int      `json:"closeness"`
	Position  string   `json:"position"`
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
	st.Position, st.PositionScene, st.PositionIdx = cur.Position, cur.PositionScene, cur.PositionIdx
	if pos := clip(in.Position, prompt.MaxPosition); pos != visiblePosition(cur, sc.sceneID, sc.joined) {
		next, err := s.st.NextIdx(ctx, worldID)
		if err != nil {
			return TrackerView{}, codedStorageErr(err)
		}
		st.Position, st.PositionScene, st.PositionIdx = pos, sc.sceneID, next
	}
	if err := s.st.SetState(ctx, st); err != nil {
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
	if err := s.undoPass(ctx, worldID, ups[0]); err != nil {
		return TrackerView{}, codedStorageErr(err)
	}
	return s.Trackers(ctx, worldID)
}

// UpdateTrackers runs the tracker pass now, over whatever it has not read, while the user
// waits. Unlike the automatic pass it runs even when automatic updates are off.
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

// retrack undoes the latest pass when it read m, because m is about to change (a new swipe,
// a continuation, an edit or a deletion). The next pass reads it again. Memory windows holding
// m are marked for extraction again in the same breath.
func (s *ChatService) retrack(ctx context.Context, worldID string, m store.Message) error {
	if err := s.st.MarkWindowsDirty(ctx, worldID, m.Idx); err != nil {
		return err
	}
	// Changing the transcript also moves on from any roll a reply was waiting on, and takes
	// off the map the places this message brought onto it.
	if err := s.st.ClearPendingRoll(ctx, worldID); err != nil {
		return err
	}
	if err := s.ungrow(ctx, worldID, m); err != nil {
		return err
	}
	ups, err := s.st.TrackerUpdates(ctx, worldID, 1)
	if err != nil || len(ups) == 0 || ups[0].MessageID != m.ID {
		return err
	}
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
	if err := s.undoThreads(ctx, snap); err != nil {
		return err
	}
	for _, st := range snap.States {
		if err := s.st.SetState(ctx, st); err != nil && err != store.ErrNotFound {
			return err
		}
	}
	if d.Minutes > 0 {
		if err := s.st.AdvanceClock(ctx, worldID, -d.Minutes); err != nil {
			return err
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
	if err := s.st.SetTrackedIdx(ctx, worldID, snap.TrackedIdx); err != nil {
		return err
	}
	if err := s.st.DeleteTrackerUpdate(ctx, u.ID); err != nil {
		return err
	}
	s.queue.report(EventTrackers, TrackersUpdated{WorldID: worldID})
	return nil
}

// track is one tracker pass over the messages not yet read.
func (s *ChatService) track(ctx context.Context, worldID string, kinds prompt.TrackerKinds) error {
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return err
	}
	read, err := s.st.TrackedIdx(ctx, worldID)
	if err != nil {
		return codedStorageErr(err)
	}
	var fresh, before []store.Message
	var lastRead *store.Message
	for i := range sc.msgs {
		m := sc.msgs[i]
		if m.Idx <= read {
			if m.Role != store.RoleSystem && !m.Hidden {
				before = append(before, m)
			}
			continue
		}
		lastRead = &sc.msgs[i]
		if m.Role != store.RoleSystem && !m.Hidden {
			fresh = append(fresh, m)
		}
	}
	if lastRead == nil {
		return nil
	}
	if len(fresh) == 0 {
		// Only journeys since the last pass: they moved time and people themselves.
		return codedStorageErr(s.st.SetTrackedIdx(ctx, worldID, lastRead.Idx))
	}
	if len(fresh) > prompt.TrackerNewLines {
		fresh = fresh[len(fresh)-prompt.TrackerNewLines:]
	}
	if len(before) > trackerBefore {
		before = before[len(before)-trackerBefore:]
	}

	byName := map[string]store.Character{}
	people := append([]store.Character{sc.player}, sc.present...)
	in := prompt.TrackerInput{
		PlayerName: sc.player.Name,
		Now:        sc.clock.String(),
		Before:     toLines(before),
		New:        toLines(fresh),
		Kinds:      kinds,
	}
	for _, c := range people {
		byName[c.Name] = c
		in.Present = append(in.Present, trackedChar(c, sc))
	}
	for _, c := range sc.cast {
		if !c.IsPlayer && !isPresent(sc.present, c.ID) {
			byName[c.Name] = c
			in.Absent = append(in.Absent, c.Name)
		}
	}
	var threads threadInfo
	if kinds.Threads {
		if threads, err = s.threadPassInput(ctx, worldID, &in); err != nil {
			return codedStorageErr(err)
		}
	}

	client := s.settings.llmClient()
	if client == nil {
		return apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	s.queue.stage(worldID, StageTracking)
	msgs, grammar := prompt.BuildTracker(in)
	t := 0.2
	res, err := client.Chat(ctx, llm.ChatRequest{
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
	if err != nil {
		return apperr.New(apperr.CodeLLMBadResponse, "%v", err)
	}
	if err := s.applyPass(ctx, sc, d, byName, threads, read, *lastRead); err != nil {
		return codedStorageErr(err)
	}
	s.queue.report(EventTrackers, TrackersUpdated{WorldID: worldID})
	noted(ctx, func(n *ActivityEntry) {
		n.Code, n.N = "trackersNone", 0
		if !d.Empty() {
			n.Code = "trackersChanged"
			n.N = len(d.Characters) + len(d.Arrived) + len(d.Left) + d.Threads.Count()
			n.M = d.Minutes
		}
	})
	return nil
}

// applyPass writes a pass's changes and records what they overwrote.
func (s *ChatService) applyPass(ctx context.Context, sc scene, d prompt.TrackerDelta, byName map[string]store.Character, threads threadInfo, read int, last store.Message) error {
	snap := trackerSnapshot{TrackedIdx: read, SceneID: sc.sceneID, States: []store.CharacterState{}}
	// A position holds from the counter now: an arrival below joins at this same counter.
	counter, err := s.st.NextIdx(ctx, sc.world.ID)
	if err != nil {
		return err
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
		if cd.Position != nil {
			next.Position, next.PositionScene, next.PositionIdx = *cd.Position, sc.sceneID, counter
		}
		if cd.Outfit != nil {
			next.Outfit = *cd.Outfit
		}
		if cd.Mood != nil {
			next.Mood = *cd.Mood
		}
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
	if err := s.st.SetTrackedIdx(ctx, sc.world.ID, last.Idx); err != nil {
		return err
	}
	delta, _ := json.Marshal(d)
	before, _ := json.Marshal(snap)
	_, err = s.st.AddTrackerUpdate(ctx, sc.world.ID, last.ID, string(delta), string(before))
	return err
}

// trackedChar is a character's state as the prompt package sees it.
func trackedChar(c store.Character, sc scene) prompt.TrackedChar {
	st := stateOf(sc.states, c.ID)
	return prompt.TrackedChar{
		Name:      c.Name,
		IsPlayer:  c.IsPlayer,
		Outfit:    st.Outfit,
		Inventory: st.Inventory,
		Mood:      st.Mood,
		Relation:  st.Relation,
		Closeness: st.Closeness,
		Position:  visiblePosition(st, sc.sceneID, sc.joined),
	}
}
