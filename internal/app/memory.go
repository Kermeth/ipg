package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/memory"
	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// Memory works the way VectFox does. In the background, windows of chat are extracted into
// events, each recording who witnessed it, and embedded. Every turn, the speaker's witnessed
// events are searched (embeddings and FTS5, fused by RRF and re-ranked) to fill the recall
// block, their latest events fill the recent block, and raw messages that events cover are
// ghosted out of the history beyond the most recent few.

const memoryOptionsKey = "memory.options"

// Extraction windows.
const (
	windowSize     = 8 // messages (not counting journeys) per window
	extractContext = 2 // already-remembered lines shown ahead of a window
	// windowsPerRun bounds one background run, so a long unread backlog is worked off a few
	// windows per reply rather than in one long job.
	windowsPerRun = 3
	recentMax     = 20
	// pendingRead is how many unread messages extraction reads to find its next window.
	pendingRead = 64
	// backgroundTimeout bounds one background run (tracker pass, extraction, embedding).
	backgroundTimeout = 5 * time.Minute
)

// StageRemembering is the stage shown while events are extracted.
const StageRemembering = "remembering"

// MemoryOptions tune memory. Options are app-wide.
type MemoryOptions struct {
	// Auto extracts in the background after replies.
	Auto bool `json:"auto"`
	// Meanwhile runs the off-screen pass on each scene change (with Auto).
	Meanwhile bool `json:"meanwhile"`
	// KeepRecent is how many latest messages always stay in the prompt verbatim; older ones
	// are left out once events cover them.
	KeepRecent   int `json:"keepRecent"`
	RecallBudget int `json:"recallBudget"`
	RecentBudget int `json:"recentBudget"`
	// ChapterBudget is the part of RecentBudget that the summaries of earlier scenes may take
	// (0 turns scene summaries off).
	ChapterBudget int `json:"chapterBudget"`
	TopK          int `json:"topK"`
	// FreshScenes lets a scene start from memory: earlier scenes leave the history as soon as
	// windows cover them, whatever KeepRecent says, but for BridgeLines story messages of the
	// scene just before.
	FreshScenes bool `json:"freshScenes"`
	BridgeLines int  `json:"bridgeLines"`

	// weights and queryLines override the ranking weights and how many latest lines recall
	// searches with. Never stored or shown: the recall bench sweeps them (0 or nil is the
	// default).
	weights    *memory.Weights
	queryLines int
}

// rankWeights is what recall ranks with.
func (o MemoryOptions) rankWeights() memory.Weights {
	if o.weights != nil {
		return *o.weights
	}
	return memory.DefaultWeights()
}

// lines is how many latest lines recall searches with.
func (o MemoryOptions) lines() int {
	if o.queryLines > 0 {
		return o.queryLines
	}
	return defaultQueryLines
}

func defaultMemoryOptions() MemoryOptions {
	return MemoryOptions{Auto: true, Meanwhile: true, KeepRecent: 30, RecallBudget: 1200, RecentBudget: 700, ChapterBudget: 300, TopK: 8, FreshScenes: true, BridgeLines: 4}
}

func loadMemoryOptions(ctx context.Context, st *store.Store) MemoryOptions {
	o := defaultMemoryOptions()
	if raw, err := st.Setting(ctx, memoryOptionsKey, ""); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &o)
	}
	return o.clamped()
}

func (o MemoryOptions) clamped() MemoryOptions {
	o.KeepRecent = min(max(o.KeepRecent, 4), 200)
	o.RecallBudget = min(max(o.RecallBudget, 0), 4000)
	o.RecentBudget = min(max(o.RecentBudget, 0), 4000)
	o.ChapterBudget = min(max(o.ChapterBudget, 0), 1500)
	o.TopK = min(max(o.TopK, 1), 30)
	o.BridgeLines = min(max(o.BridgeLines, 0), 12)
	return o
}

func saveMemoryOptions(ctx context.Context, st *store.Store, o MemoryOptions) error {
	raw, _ := json.Marshal(o.clamped())
	return st.SetSetting(ctx, memoryOptionsKey, string(raw))
}

// EventMemory says a world's memory changed in the background.
const EventMemory = "memory.updated"

// MemoryUpdated is the payload of EventMemory.
type MemoryUpdated struct {
	WorldID string `json:"worldId"`
}

// memoryEngine holds what memory keeps between calls: each world's embeddings in memory, so a
// turn's dense search is a scan over floats rather than a table read.
type memoryEngine struct {
	mu    sync.Mutex
	cache map[string]vecCache
}

type vecCache struct {
	model string
	vecs  map[string][]float32
}

func newMemoryEngine() *memoryEngine { return &memoryEngine{cache: map[string]vecCache{}} }

func (m *memoryEngine) vectors(ctx context.Context, st *store.Store, worldID, model string) map[string][]float32 {
	m.mu.Lock()
	c, ok := m.cache[worldID]
	m.mu.Unlock()
	if ok && c.model == model {
		return c.vecs
	}
	vecs, err := st.Vectors(ctx, worldID, model)
	if err != nil {
		return nil
	}
	m.mu.Lock()
	m.cache[worldID] = vecCache{model: model, vecs: vecs}
	m.mu.Unlock()
	return vecs
}

func (m *memoryEngine) invalidate(worldID string) {
	m.mu.Lock()
	delete(m.cache, worldID)
	m.mu.Unlock()
}

// embedKey names the embedding model vectors are stored under.
func embedKey(model string) string {
	if model = strings.TrimSpace(model); model != "" {
		return model
	}
	return "default"
}

// scheduleBackground starts the after-reply work: the tracker pass, then extraction and
// embedding. All of it gives way to anything the user does.
func (s *ChatService) scheduleBackground(worldID string) {
	ctx := context.Background()
	topts, mopts := loadTrackerOptions(ctx, s.st), loadMemoryOptions(ctx, s.st)
	grow := loadMapGrow(ctx, s.st)
	describe := len(undescribed(ctx, s.st, worldID)) > 0
	if !topts.Auto && !mopts.Auto && !grow && !describe {
		return
	}
	s.queue.runBackground(worldID, backgroundTimeout, func(ctx context.Context) error {
		grown := func(ctx context.Context) error {
			_, err := s.growMap(ctx, worldID)
			return err
		}
		if topts.Auto {
			for range trackerBatchesPerRun {
				var more bool
				if !s.step(ctx, worldID, KindTrackers, func(ctx context.Context) error {
					var err error
					more, err = s.trackNext(ctx, worldID, topts.kinds())
					return err
				}) {
					return nil
				}
				if !more {
					break
				}
			}
		}
		if describe && !s.step(ctx, worldID, KindMap, func(ctx context.Context) error { return s.describeNext(ctx, worldID) }) {
			return nil
		}
		if grow && !s.step(ctx, worldID, KindMap, grown) {
			return nil
		}
		if mopts.Auto {
			for range windowsPerRun {
				did := false
				ok := s.step(ctx, worldID, KindMemory, func(ctx context.Context) error {
					var err error
					did, err = s.extractNext(ctx, worldID, false)
					if err != nil {
						did = false
					}
					return err
				})
				if !ok {
					return nil
				}
				if !did {
					break
				}
			}
			if mopts.ChapterBudget > 0 && !s.step(ctx, worldID, KindSummary, func(ctx context.Context) error {
				for range summariesPerRun {
					if did, err := s.summariseNext(ctx, worldID, false, nil); err != nil || !did {
						return err
					}
				}
				return nil
			}) {
				return nil
			}
			if gopts := loadGrowthOptions(ctx, s.st); gopts.On && !s.step(ctx, worldID, KindArc, func(ctx context.Context) error {
				for range arcsPerRun {
					if did, err := s.arcNext(ctx, worldID, false); err != nil || !did {
						return err
					}
				}
				return nil
			}) {
				return nil
			}
			if mopts.Meanwhile && !s.step(ctx, worldID, KindMeanwhile, func(ctx context.Context) error {
				_, err := s.meanwhile(ctx, worldID)
				return err
			}) {
				return nil
			}
		}
		if grow {
			read := 0
			if !s.step(ctx, worldID, KindPlaces, func(ctx context.Context) error {
				var err error
				read, err = s.readPlaces(ctx, worldID, placeBatchesPerRun)
				return err
			}) {
				return nil
			}
			if read > 0 && !s.step(ctx, worldID, KindMap, grown) {
				return nil
			}
			if !s.step(ctx, worldID, KindPeople, func(ctx context.Context) error {
				_, err := s.readPeople(ctx, worldID, peopleBatchesPerRun)
				return err
			}) {
				return nil
			}
		}
		if mopts.Auto {
			s.step(ctx, worldID, KindEmbed, func(ctx context.Context) error {
				if err := s.embedMissing(ctx, worldID); err != nil {
					return err
				}
				s.embedLore(ctx, worldID)
				return nil
			})
		}
		return nil
	})
}

// extractNext extracts one window: a dirty one first, then the next unread one. A window is
// full at windowSize messages; a scene that has ended is extracted whatever is left of it,
// and flush does the same for the open scene. It reports whether it did anything.
func (s *ChatService) extractNext(ctx context.Context, worldID string, flush bool) (bool, error) {
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return false, err
	}
	windows, err := s.st.Windows(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	for _, w := range windows {
		if !w.Dirty {
			continue
		}
		// Read from the store, not the loaded scene: an edited old window may be long before
		// the latest messages a turn loads.
		in, err := s.st.MessagesBetween(ctx, worldID, w.FromIdx, w.ToIdx)
		if err != nil {
			return false, codedStorageErr(err)
		}
		if len(in) == 0 {
			s.mem.invalidate(worldID)
			return true, codedStorageErr(s.st.DeleteWindow(ctx, w.ID))
		}
		return true, s.extractWindow(ctx, sc, w.ID, w.SceneID, in)
	}

	cursor, err := s.st.ExtractedIdx(ctx, worldID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	// Unread messages come from the store: when extraction falls behind they may be older
	// than anything a turn loads, and none may be skipped.
	// Look one row ahead. A run of manual rolls can fill an entire read
	// with fewer than eight story lines. Once another row exists, close
	// that prefix so extraction cannot get stuck rereading it forever.
	pending, err := s.st.MessagesAfter(ctx, worldID, cursor, pendingRead+1)
	if err != nil {
		return false, codedStorageErr(err)
	}
	if len(pending) == 0 {
		return false, nil
	}
	sceneID := pending[0].SceneID
	// A window never spans a change of who is present: its witnesses default to everyone
	// there for any of its messages, so someone arriving late in it would "witness" what was
	// said before they came. A window cut short by a change is complete.
	changes, err := s.st.PresenceChanges(ctx, sceneID)
	if err != nil {
		return false, codedStorageErr(err)
	}
	var win []store.Message
	lines, cut := 0, false
	for _, m := range pending {
		if m.SceneID != sceneID || lines == windowSize {
			break
		}
		if len(win) == pendingRead || len(win) > 0 && changedBetween(changes, win[0].Idx, m.Idx) {
			cut = true
			break
		}
		win = append(win, m)
		if remembered(m) {
			lines++
		}
	}
	ended := sceneID != sc.sceneID || len(win) < len(pending) && pending[len(win)].SceneID != sceneID
	if lines == 0 {
		if ended || flush || cut {
			return true, codedStorageErr(s.st.SkipTo(ctx, worldID, win[len(win)-1].Idx))
		}
		return false, nil
	}
	if lines < windowSize && !ended && !flush && !cut {
		return false, nil
	}
	return true, s.extractWindow(ctx, sc, "", sceneID, win)
}

// changedBetween says whether presence changed after message from and by message to: a
// change at counter c lies before message c.
func changedBetween(changes []int, from, to int) bool {
	for _, c := range changes {
		if c > from && c <= to {
			return true
		}
	}
	return false
}

// whereWas reads which parts of the place each person present stood in during a window, from
// what the tracker passes recorded on its messages (and the record in force when it began).
func (s *ChatService) whereWas(ctx context.Context, sceneID string, from, to int, present []string) ([]prompt.WhereWas, error) {
	recs, err := s.st.SpotsFrom(ctx, sceneID, from, to)
	if err != nil || len(recs) == 0 {
		return nil, err
	}
	var out []prompt.WhereWas
	for _, name := range present {
		w := prompt.WhereWas{Name: name}
		for _, r := range recs {
			if spot := r[name]; spot != "" && (len(w.Spots) == 0 || w.Spots[len(w.Spots)-1] != spot) {
				w.Spots = append(w.Spots, spot)
			}
		}
		if len(w.Spots) > 0 {
			out = append(out, w)
		}
	}
	return out, nil
}

// remembered reports whether a message is story to extract (journeys are context only).
func remembered(m store.Message) bool { return m.Role != store.RoleSystem && !m.Hidden }

// extractWindow runs one extraction and saves its events, replacing windowID's when set.
func (s *ChatService) extractWindow(ctx context.Context, sc scene, windowID, sceneID string, win []store.Message) error {
	worldID := sc.world.ID
	client := s.settings.llmClient()
	if client == nil {
		return apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	from, to, last := win[0].Idx, win[len(win)-1].Idx, win[len(win)-1]

	names := map[string]string{}
	ids := map[string]string{}
	for _, c := range sc.cast {
		names[c.ID] = c.Name
		ids[strings.ToLower(c.Name)] = c.ID
	}
	witnessIDs := []string{sc.player.ID}
	present := []string{sc.player.Name}
	inRange, err := s.st.WitnessesInRange(ctx, worldID, from, to)
	if err != nil {
		return codedStorageErr(err)
	}
	for _, id := range inRange {
		if n, ok := names[id]; ok && id != sc.player.ID {
			witnessIDs = append(witnessIDs, id)
			present = append(present, n)
		}
	}

	var location, locationID string
	if scn, err := s.st.Scene(ctx, sceneID); err == nil && scn.LocationID != "" {
		if l, err := s.st.Location(ctx, scn.LocationID); err == nil {
			location, locationID = l.Name, l.ID
		}
	}
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return codedStorageErr(err)
	}
	in := prompt.ExtractInput{PlayerName: sc.player.Name, Location: location, Present: present, Window: toLines(win)}
	if last.Clock >= 0 {
		in.Now = world.At(last.Clock, sc.world.CalendarStart).String()
	}
	for _, c := range sc.cast {
		in.KnownPeople = append(in.KnownPeople, c.Name)
	}
	in.KnownRoles = knownRoles(sc.cast, place{locationID, location})
	in.Unnamed = s.unnamedAt(ctx, worldID, locationID)
	conns, err := s.st.Connections(ctx, worldID)
	if err != nil {
		return codedStorageErr(err)
	}
	named := map[string]bool{}
	for _, m := range win {
		placesNamedIn(named, locs, m.Content)
	}
	// Plain names here: the lines say "the kitchen", and that is no new place.
	for _, l := range listedPlaces(locs, conns, locationID, named) {
		in.KnownPlaces = append(in.KnownPlaces, l.Name)
	}
	in.KnownPlaces = dedupeFold(in.KnownPlaces)
	var onMap []string
	for _, l := range locs {
		onMap = append(onMap, l.Name)
	}
	earlier, err := s.st.MessagesBefore(ctx, worldID, from, 4*extractContext)
	if err != nil {
		return codedStorageErr(err)
	}
	var before []store.Message
	for _, m := range earlier {
		if remembered(m) {
			before = append(before, m)
		}
	}
	if len(before) > extractContext {
		before = before[len(before)-extractContext:]
	}
	// An extractor can turn a previous private exchange into an event
	// shared by everyone here. Include only the continuous suffix all
	// today's witnesses could have heard. The player sees all story lines.
	for i := len(before) - 1; i >= 0 && len(witnessIDs) > 1; i-- {
		seen, err := s.st.LineWitnesses(ctx, before[i])
		if err != nil {
			return codedStorageErr(err)
		}
		if slices.ContainsFunc(witnessIDs[1:], func(id string) bool { return !seen[id] }) {
			before = before[i+1:]
			break
		}
	}
	in.Context = toLines(before)
	if in.Where, err = s.whereWas(ctx, sceneID, from, to, present); err != nil {
		return codedStorageErr(err)
	}

	// Only KoboldCpp enforces the grammar; anywhere else the prompt must state the shape.
	if info, _ := s.settings.serverInfo(ctx); !info.Kobold {
		in.Shape = true
	}
	s.queue.stage(worldID, StageRemembering)
	msgs, grammar := prompt.BuildExtract(in)
	t := 0.3
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Extract,
		Messages:  msgs,
		MaxTokens: prompt.ExtractMaxTokens,
		Samplers:  llm.Samplers{Temperature: &t},
		Grammar:   grammar,
	})
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return apperr.New(apperr.CodeLLMAborted, "extraction stopped")
	}
	// An answer that cannot be read saves an empty window rather than blocking every later
	// window behind one that will never parse.
	x, perr := prompt.ParseExtract(res.Text, in)
	s.capture(capture.Record{Purpose: capture.Extract, WorldID: worldID, MsgIdx: to,
		Messages: msgs, Grammar: grammar}, in, res.Text, x, perr)
	noted(ctx, func(n *ActivityEntry) { n.Capture, n.MsgIdx = capture.Extract, to })

	events := make([]store.NewEvent, 0, len(x.Events))
	for _, e := range x.Events {
		wit := witnessIDs
		if len(e.Witnesses) > 0 {
			wit = []string{sc.player.ID}
			for _, n := range e.Witnesses {
				if id, ok := ids[strings.ToLower(n)]; ok && id != sc.player.ID {
					wit = append(wit, id)
				}
			}
		}
		events = append(events, store.NewEvent{
			SceneID: sceneID, LocationID: locationID, FromIdx: from, ToIdx: to, Clock: last.Clock,
			Kind: e.Kind, Importance: e.Importance, Text: e.Text, Characters: e.Characters,
			Keywords: e.Keywords, Persist: e.Persist, Origin: store.OriginChat, Witnesses: wit,
		})
	}
	if _, err := s.st.SaveWindow(ctx, worldID, windowID, sceneID, from, to, events); err != nil {
		return codedStorageErr(err)
	}
	s.notePeople(ctx, worldID, x, sc.cast, windowAt{SceneID: sceneID, Place: place{locationID, location}, MsgID: last.ID})
	s.notePlaces(ctx, worldID, x.NewPlaces, onMap, last.ID)
	s.mem.invalidate(worldID)
	s.queue.report(EventMemory, MemoryUpdated{WorldID: worldID})
	noted(ctx, func(n *ActivityEntry) {
		n.Code, n.N, n.From, n.To = "remembered", len(events), from, to
		if windowID != "" {
			n.Code = "rememberedAgain"
		}
		n.M = len(x.NewPeople) + len(x.NewPlaces)
	})
	return nil
}

// embedMissing embeds events that have no vector from the server's current embeddings model.
// Without an embeddings model it does nothing: memory runs on keyword search alone. A failed
// embedding call is reported; the events are tried again next time.
func (s *ChatService) embedMissing(ctx context.Context, worldID string) error {
	client := s.settings.llmClient()
	if client == nil {
		return nil
	}
	info, _ := s.settings.serverInfo(ctx)
	if !info.Embeddings {
		return nil
	}
	model := embedKey(info.EmbedModel)
	done, failed := s.embedEvents(ctx, client, worldID, model, embedBatchesPerRun, nil)
	if done > 0 {
		s.mem.invalidate(worldID)
		s.queue.report(EventMemory, MemoryUpdated{WorldID: worldID})
		noted(ctx, func(n *ActivityEntry) { n.Code, n.N = "embedded", done })
	}
	return failed
}

// ghostFresh is ghost for a scene that starts from memory: the open scene's messages ghost as
// ghost does, and earlier scenes' messages leave as soon as they are covered, whatever keep
// says, except the last bridge story messages of the scene just before the open one.
// Uncovered messages stay until the witness filter runs. This keeps continuity
// at an opening written before the background run remembers the scene that ended.
func ghostFresh(history []store.Message, covered func(int) bool, keep int, openScene string, bridge int) ([]store.Message, int) {
	cut := len(history) - keep
	// The bridge: the last story messages of the latest earlier scene.
	kept := map[int]bool{}
	prev := ""
	for i := len(history) - 1; i >= 0 && bridge > 0; i-- {
		m := history[i]
		if m.SceneID == openScene {
			continue
		}
		if prev == "" {
			prev = m.SceneID
		}
		if m.SceneID != prev {
			break
		}
		if remembered(m) {
			kept[m.Idx] = true
			bridge--
		}
	}
	out := make([]store.Message, 0, len(history))
	dropped := 0
	for i, m := range history {
		earlier := m.SceneID != openScene
		if covered(m.Idx) && (earlier && !kept[m.Idx] || !earlier && i < cut) {
			dropped++
			continue
		}
		out = append(out, m)
	}
	return out, dropped
}

// covered reports, for a world's windows, whether a message index has been remembered by a
// clean window.
func coveredBy(windows []store.Window) func(int) bool {
	return func(idx int) bool {
		for _, w := range windows {
			if !w.Dirty && idx >= w.FromIdx && idx <= w.ToIdx {
				return true
			}
		}
		return false
	}
}

// ghost leaves out of the history the messages events already cover, except the latest keep,
// which always stay verbatim. It returns what is left and how many were left out.
func ghost(history []store.Message, covered func(int) bool, keep int) ([]store.Message, int) {
	cut := len(history) - keep
	out := make([]store.Message, 0, len(history))
	dropped := 0
	for i, m := range history {
		if i < cut && covered(m.Idx) {
			dropped++
			continue
		}
		out = append(out, m)
	}
	return out, dropped
}

// recallScope holds what the speaker may read across the loaded scenes.
type recallScope struct {
	name   string        // "" for the narrator
	events []store.Event // clean, witnessed, oldest first
	seen   map[int]bool  // nil for the player and narrator
	// back is set for a present NPC: what they may have to tell on returning.
	back *reunion
	// owed is the event with its own line in the recent block, or "" (see reunion).
	owed string
}

func (scope recallScope) history(history []store.Message) []store.Message {
	if scope.seen == nil {
		return history
	}
	out := make([]store.Message, 0, len(history))
	for _, m := range history {
		if scope.seen[m.Idx] {
			out = append(out, m)
		}
	}
	return out
}

// candidates omits events the speaker can already read in full. An earlier
// scene can have gaps where they left or a conversation was private.
func (scope recallScope) candidates(history []store.Message, replaced map[string]string) []store.Event {
	end := make(map[int]int, len(history))
	for i := len(history) - 1; i >= 0; i-- {
		idx := history[i].Idx
		end[idx] = max(idx, end[idx+1])
	}
	out := make([]store.Event, 0, len(scope.events))
	for _, e := range scope.events {
		if _, old := replaced[e.ID]; old {
			continue
		}
		if last, ok := end[e.FromIdx]; ok && last >= e.ToIdx &&
			(e.Origin == store.OriginChat || store.IsSummary(e.Origin)) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// RecallHit is one ranked event in a debug query.
type RecallHit struct {
	memory.Scored
	// Section is where it went: recent, pinned, recall, or unused (ranked but over the
	// budget or top K).
	Section string `json:"section"`
}

// recallResult is the two memory blocks and how they were made.
type recallResult struct {
	recall, recent string
	// news closes the prompt of a returning NPC's first reply (see reunion).
	news       string
	query, fts string
	dense      bool
	hits       []RecallHit
}

// memoryPlan is what memory does to one generation: the history left after ghosting and
// the memory blocks that speak for the rest.
type memoryPlan struct {
	history []store.Message
	ghosted int
	res     recallResult
}

// memoryFor ghosts history and recalls for scope over query, as every generation does.
// The recall bench calls it too, so it measures what a turn sends.
func (s *ChatService) memoryFor(ctx context.Context, sc scene, scope recallScope, history []store.Message, query string, embed func() ([]float32, string), o MemoryOptions) memoryPlan {
	var p memoryPlan
	if o.FreshScenes {
		p.history, _ = ghostFresh(history, coveredBy(sc.windows), o.KeepRecent, sc.sceneID, o.BridgeLines)
	} else {
		p.history, _ = ghost(history, coveredBy(sc.windows), o.KeepRecent)
	}
	// Choose the bridge before applying presence, so a missing line never
	// pulls an older one (or even an older scene) into the bridge.
	p.history = scope.history(p.history)
	p.ghosted = len(history) - len(p.history)
	// Read before ghosting: an answer they gave long ago in this scene still counts.
	scope.owed = scope.back.event(scope.events, history)
	p.res = s.recallBlocks(ctx, sc, scope, query, embed, p.history, o)
	return p
}

// recallBlocks searches a scope's memories for what is relevant to query and renders the
// recall and recent blocks.
func (s *ChatService) recallBlocks(ctx context.Context, sc scene, scope recallScope, query string, embed func() ([]float32, string), history []store.Message, o MemoryOptions) recallResult {
	res := recallResult{query: query}
	replaced := revisions(scope.events, query)
	mine := scope.candidates(history, replaced)
	if len(mine) == 0 {
		return res
	}
	now := 0
	if n := len(sc.msgs); n > 0 {
		now = sc.msgs[n-1].Idx
	}
	byID := map[string]store.Event{}
	cands := map[string]memory.Candidate{}
	for _, e := range mine {
		byID[e.ID] = e
	}
	item := func(e store.Event) memory.Item {
		return memory.Item{ID: e.ID, Text: e.Text, Ago: now - e.ToIdx, When: eventWhen(e, sc.world)}
	}

	used := map[string]bool{}

	// Chapters: the summaries of the latest earlier scenes, within their part of the recent
	// budget. Their scenes' events then leave the recent list: the summary stands for them.
	var chapters, events []store.Event
	for _, e := range mine {
		if store.IsSummary(e.Origin) {
			if e.SceneID != sc.sceneID {
				chapters = append(chapters, e)
			}
		} else {
			events = append(events, e)
		}
	}
	summed := map[string]bool{}
	chapterBlock := ""
	if budget := min(o.ChapterBudget, o.RecentBudget); budget > 0 && len(chapters) > 0 {
		places := map[string]string{}
		if locs, err := s.st.Locations(ctx, sc.world.ID); err == nil {
			places = placeNames(locs)
		}
		items := make([]memory.Item, len(chapters))
		for i, e := range chapters {
			it := memory.Item{ID: e.ID, Text: e.Text}
			var when []string
			if e.Clock >= 0 {
				when = append(when, world.At(e.Clock, sc.world.CalendarStart).Short())
			}
			if p := places[e.LocationID]; p != "" {
				when = append(when, p)
			}
			it.When = strings.Join(when, ", ")
			items[i] = it
		}
		heading := "The story so far, scene by scene:"
		if scope.name != "" {
			heading = "What " + scope.name + " saw in earlier scenes, oldest first:"
		}
		var kept int
		chapterBlock, kept = memory.RenderChapters(heading, items, budget, llm.Estimate)
		for _, e := range chapters[len(chapters)-kept:] {
			used[e.ID] = true
			summed[e.SceneID] = true
			res.hits = append(res.hits, RecallHit{Scored: memory.Scored{ID: e.ID}, Section: "chapter"})
		}
	}

	// Recent: the latest witnessed events not covered by a chapter shown, always.
	var recent []store.Event
	for _, e := range events {
		if !summed[e.SceneID] || e.SceneID == "" {
			recent = append(recent, e)
		}
	}
	if len(recent) > recentMax {
		recent = recent[len(recent)-recentMax:]
	}
	items := make([]memory.Item, len(recent))
	for i, e := range recent {
		items[i] = item(e)
	}
	heading := "Recent events, oldest first:"
	if scope.name != "" {
		heading = "What " + scope.name + " saw happen recently, oldest first:"
	}
	left := o.RecentBudget
	if chapterBlock != "" {
		left -= llm.Estimate(chapterBlock) + 1
	}
	// News closes the prompt. Anywhere in this block a model passed over it.
	if i := slices.IndexFunc(mine, func(e store.Event) bool { return scope.owed != "" && e.ID == scope.owed }); i >= 0 {
		line := newsLine(scope.name, sc.player.Name, mine[i].Text)
		if cost := llm.Estimate(line) + 1; cost <= left {
			res.news = line
			left -= cost
			used[scope.owed] = true
			res.hits = append(res.hits, RecallHit{Scored: memory.Scored{ID: scope.owed}, Section: "recent"})
			recent = slices.DeleteFunc(recent, func(e store.Event) bool { return e.ID == scope.owed })
			items = slices.DeleteFunc(items, func(it memory.Item) bool { return it.ID == scope.owed })
		}
	}
	var kept int
	res.recent, kept = memory.RenderRecent(heading, items, left, llm.Estimate)
	for _, e := range recent[len(recent)-kept:] {
		used[e.ID] = true
		res.hits = append(res.hits, RecallHit{Scored: memory.Scored{ID: e.ID}, Section: "recent"})
	}
	if chapterBlock != "" {
		res.recent = strings.TrimSpace(chapterBlock + "\n" + res.recent)
	}

	// Recall: pinned first, then the best of a hybrid search over the rest.
	var picked []store.Event
	for _, e := range mine {
		if e.Pinned && !used[e.ID] {
			picked = append(picked, e)
			used[e.ID] = true
			res.hits = append(res.hits, RecallHit{Scored: memory.Scored{ID: e.ID}, Section: "pinned"})
		}
	}
	place := ""
	if sc.location != nil {
		place = sc.location.Name
	}
	for _, e := range mine {
		if !used[e.ID] {
			here := place != "" && slices.ContainsFunc(e.Keywords, func(tag string) bool {
				return strings.EqualFold(tag, place)
			})
			cands[e.ID] = memory.Candidate{ID: e.ID, Importance: e.Importance, Persist: e.Persist, Here: here, ToIdx: e.ToIdx}
		}
	}
	pool := o.TopK * 4
	res.fts = memory.FTSQueryAt(withRoles(query, sc.cast), 24, place)
	sparse, _ := s.st.SearchEvents(ctx, sc.world.ID, res.fts, pool*4)
	sparse = redirectHits(sparse, replaced)
	// Give the question's best eligible match the contextual slot. Keep
	// the broader search for follow-ups whose subject was named earlier.
	if focus := recallFocus(query); focus != query {
		terms := memory.FTSQuery(withRoles(focus, sc.cast), 24)
		matches, _ := s.st.SearchEvents(ctx, sc.world.ID, terms, pool)
		for _, id := range redirectHits(matches, replaced) {
			if _, ok := cands[id]; ok {
				sparse = slices.DeleteFunc(sparse, func(hit string) bool { return hit == id })
				sparse = append([]string{id}, sparse...)
				break
			}
		}
	}
	var dense []string
	if len(cands) > 0 {
		if qv, model := embed(); qv != nil {
			vecs := s.mem.vectors(ctx, s.st, sc.world.ID, model)
			dense = memory.Nearest(qv, vecs, cands, pool)
			res.dense = len(vecs) > 0
		}
	}
	ranked := memory.Rank(cands, dense, sparse, now, o.rankWeights())
	ranked = includeContext(ranked, mine, cands, sc.player.Name, o.TopK)
	top := 0
	for _, r := range ranked {
		if top < o.TopK {
			picked = append(picked, byID[r.ID])
			top++
			res.hits = append(res.hits, RecallHit{Scored: r, Section: "recall"})
		} else {
			res.hits = append(res.hits, RecallHit{Scored: r, Section: "unused"})
		}
	}
	items = make([]memory.Item, len(picked))
	for i, e := range picked {
		items[i] = item(e)
	}
	heading = "Memories from earlier in the story that matter now:"
	if scope.name != "" {
		heading = scope.name + " remembers (from earlier, relevant to now):"
	}
	var fitted int
	res.recall, fitted = memory.RenderRecall(heading, items, o.RecallBudget, llm.Estimate)
	// Whatever did not fit the budget was not used after all.
	n := 0
	for i := range res.hits {
		if sec := res.hits[i].Section; sec == "pinned" || sec == "recall" {
			if n >= fitted {
				res.hits[i].Section = "unused"
			}
			n++
		}
	}
	return res
}

// lazyEmbed embeds a query once, on first use, and remembers the answer (or that there is
// none), so memory recall and lore's meaning match share one embedding call per turn.
func (s *ChatService) lazyEmbed(ctx context.Context, query string) func() ([]float32, string) {
	var done bool
	var vec []float32
	var model string
	return func() ([]float32, string) {
		if done {
			return vec, model
		}
		done = true
		client := s.settings.llmClient()
		if client == nil || blank(query) {
			return nil, ""
		}
		info, _ := s.settings.serverInfo(ctx)
		if !info.Embeddings {
			return nil, ""
		}
		if emb, err := client.Embed(ctx, []string{query}); err == nil && len(emb.Vectors) == 1 {
			vec, model = emb.Vectors[0], embedKey(info.EmbedModel)
		}
		return vec, model
	}
}

// defaultQueryLines is how many latest lines recall and lore search with.
const defaultQueryLines = 3

// queryText is what recall searches with: the last few lines of the conversation.
func queryText(history []store.Message) string { return queryTextN(history, defaultQueryLines) }

// queryTextN is queryText over the latest n lines.
func queryTextN(history []store.Message, n int) string {
	var parts []string
	for i := len(history) - 1; i >= 0 && len(parts) < n; i-- {
		if remembered(history[i]) {
			parts = append(parts, history[i].Content)
		}
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	q := strings.Join(parts, "\n")
	if r := []rune(q); len(r) > 1500 {
		q = string(r[len(r)-1500:])
	}
	return q
}

// scopeFor is who remembers for a generation: the speaker, the player when writing for them,
// or for the narrator everyone present.
func (s *ChatService) scopeFor(ctx context.Context, sc scene, sp speaker, mode genMode) (recallScope, error) {
	var scope recallScope
	var presenceErr error
	ids := map[string]bool{sc.player.ID: true}
	switch {
	case mode == genImpersonate:
		scope.name = sc.player.Name
	case sp.char != nil:
		scope.name = sp.char.Name
		ids = map[string]bool{sp.char.ID: true}
		// Presence spans the entire loaded tail, including gaps in the open
		// scene. An empty map fails closed if presence cannot be read.
		scope.seen = map[int]bool{}
		scope.back = s.reunionOf(ctx, sc, sp.char.ID)
		if n := len(sc.msgs); n > 0 {
			seen, err := s.st.WitnessedMessages(ctx, sc.world.ID, sp.char.ID, sc.msgs[0].Idx, sc.msgs[n-1].Idx)
			if err != nil {
				presenceErr = err
			} else {
				scope.seen = seen
			}
		}
	default:
		for _, c := range sc.present {
			ids[c.ID] = true
		}
	}
	events, err := s.st.Events(ctx, sc.world.ID)
	if err != nil {
		clear(scope.seen)
		return scope, err
	}
	// Dirty windows describe the old transcript, including during regeneration.
	dirty := map[string]bool{}
	for _, w := range sc.windows {
		if w.Dirty {
			dirty[w.ID] = true
		}
	}
	scope.events = events[:0]
	for _, e := range events {
		// Meeting an NPC again does not establish that the player learned
		// what happened in their absence. They can still tell the story.
		if e.Origin == store.OriginMeanwhile && sp.char == nil && !slices.Contains(e.Witnesses, sc.player.ID) {
			continue
		}
		if slices.ContainsFunc(e.Witnesses, func(id string) bool { return ids[id] }) {
			if !dirty[e.WindowID] {
				scope.events = append(scope.events, e)
			}
		} else if len(scope.seen) > 0 && e.WindowID != "" && e.ToIdx >= sc.msgs[0].Idx {
			// A whisper may have fewer witnesses than its window. We don't
			// know which line it came from. Offer only the witnessed events.
			for i := max(e.FromIdx, sc.msgs[0].Idx); i <= min(e.ToIdx, sc.msgs[len(sc.msgs)-1].Idx); i++ {
				delete(scope.seen, i)
			}
		}
	}
	return scope, presenceErr
}

// embedBatchesPerRun bounds the embedding a background run does; "Embed missing now" has no limit.
const embedBatchesPerRun = 8

// embedBatch is how many texts go in one embeddings call.
const embedBatch = 16

// embedEvents embeds a world's events that have no vector from model.
func (s *ChatService) embedEvents(ctx context.Context, client *llm.Client, worldID, model string, maxBatches int, progress func(int)) (int, error) {
	return embedBatches(ctx, client, maxBatches,
		func() ([][2]string, error) { return s.st.MissingVectors(ctx, worldID, model, embedBatch) },
		func(id string, v []float32) error { return s.st.SetVector(ctx, id, model, v) },
		progress)
}

// embedLoreEntries embeds a world's semantic lore entries that have no vector from model.
func (s *ChatService) embedLoreEntries(ctx context.Context, client *llm.Client, worldID, model string, maxBatches int, progress func(int)) (int, error) {
	return embedBatches(ctx, client, maxBatches,
		func() ([][2]string, error) { return s.st.MissingLoreVectors(ctx, worldID, model, embedBatch) },
		func(id string, v []float32) error { return s.st.SetLoreVector(ctx, id, model, v) },
		progress)
}

// embedBatches embeds what missing lists, a batch at a time, saving each vector. It stops when
// nothing is missing, after maxBatches (0 for no limit), on Stop, or at the first failed call,
// and reports the running count after each batch.
func embedBatches(ctx context.Context, client *llm.Client, maxBatches int, missing func() ([][2]string, error),
	save func(id string, v []float32) error, progress func(int)) (int, error) {
	done := 0
	for batch := 0; maxBatches == 0 || batch < maxBatches; batch++ {
		if ctx.Err() != nil {
			return done, nil
		}
		list, err := missing()
		if err != nil {
			return done, codedStorageErr(err)
		}
		if len(list) == 0 {
			return done, nil
		}
		texts := make([]string, len(list))
		for i, m := range list {
			texts[i] = m[1]
		}
		emb, err := client.Embed(ctx, texts)
		if err != nil {
			return done, err
		}
		if len(emb.Vectors) != len(list) {
			return done, apperr.New(apperr.CodeLLMBadResponse, "embeddings: wrong number of vectors")
		}
		for i, m := range list {
			if err := save(m[0], emb.Vectors[i]); err != nil {
				return done, codedStorageErr(err)
			}
		}
		done += len(list)
		if progress != nil {
			progress(done)
		}
	}
	return done, nil
}

// eventWhen is the story time an event happened at, for recall and the Memory screen, or ""
// when it has none. A card's backstory happened before the story: it is stored at clock 0,
// which read as "Day 1, night", so recall told the model the past happened tonight.
func eventWhen(e store.Event, w store.World) string {
	if e.Clock < 0 || e.Origin == store.OriginCard {
		return ""
	}
	return world.At(e.Clock, w.CalendarStart).Short()
}
