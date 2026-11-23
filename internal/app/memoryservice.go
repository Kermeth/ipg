package app

import (
	"context"
	"slices"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// MemoryService is the Memory screen: every event with who witnessed it, hand edits, the
// options, a debug query that shows exactly how recall ranks for any speaker, and the people
// and places the story mentioned that are not in the cast or on the map. The work itself
// lives on ChatService, which owns the queue and the turn.
type MemoryService struct {
	chat *ChatService
}

// NewMemoryService builds the service over the chat service.
func NewMemoryService(chat *ChatService) *MemoryService { return &MemoryService{chat: chat} }

// EventView is an event with names for its ids.
type EventView struct {
	store.Event
	WitnessNames []string `json:"witnessNames"`
	LocationName string   `json:"locationName"`
	// When is the story time it happened, or "".
	When string `json:"when"`
}

// MemoryStatus says how far memory has got.
type MemoryStatus struct {
	Events int `json:"events"`
	// Unread counts messages extraction has not read yet.
	Unread int `json:"unread"`
	// Embeddings is true when the server has an embeddings model; without one, recall runs on
	// keyword search alone.
	Embeddings bool   `json:"embeddings"`
	EmbedModel string `json:"embedModel"`
	Embedded   int    `json:"embedded"`
	// LoreEmbedded of LoreSemantic lore entries that match by meaning have an embedding.
	LoreEmbedded int  `json:"loreEmbedded"`
	LoreSemantic int  `json:"loreSemantic"`
	Running      bool `json:"running"`
}

// MemoryView is everything the Memory screen draws.
type MemoryView struct {
	Options MemoryOptions `json:"options"`
	Status  MemoryStatus  `json:"status"`
	// Events, newest first.
	Events      []EventView        `json:"events"`
	Suggestions []store.Suggestion `json:"suggestions"`
	Characters  []CastEntry        `json:"characters"`
}

// View returns the Memory screen's state.
func (s *MemoryService) View(ctx context.Context, worldID string) (MemoryView, error) {
	c := s.chat
	sc, err := c.load(ctx, worldID)
	if err != nil {
		return MemoryView{}, err
	}
	v := MemoryView{Options: loadMemoryOptions(ctx, c.st)}
	if v.Characters, err = castOf(ctx, c.st, worldID, sc.sceneID); err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	evs, err := c.st.Events(ctx, worldID)
	if err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	locs, err := c.st.Locations(ctx, worldID)
	if err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	names, places := map[string]string{}, map[string]string{}
	for _, ch := range sc.cast {
		names[ch.ID] = ch.Name
	}
	for _, l := range locs {
		places[l.ID] = l.Name
	}
	v.Events = make([]EventView, 0, len(evs))
	for i := len(evs) - 1; i >= 0; i-- {
		v.Events = append(v.Events, eventView(evs[i], names, places, sc.world))
	}
	gs, err := c.st.Suggestions(ctx, worldID)
	if err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	v.Suggestions = slices.DeleteFunc(gs, func(g store.Suggestion) bool { return !worthShowing(g) })

	cursor, err := c.st.ExtractedIdx(ctx, worldID)
	if err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	v.Status.Events = len(evs)
	if v.Status.Unread, err = c.st.CountStoryAfter(ctx, worldID, cursor); err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	for _, w := range sc.windows {
		if w.Dirty {
			v.Status.Unread += w.ToIdx - w.FromIdx + 1
		}
	}
	v.Status.Running = c.queue.backgroundFor(worldID)
	if info, _ := c.settings.knownServerInfo(ctx); info.Embeddings {
		v.Status.Embeddings = true
		v.Status.EmbedModel = embedKey(info.EmbedModel)
		v.Status.Embedded, _, _ = c.st.VectorCount(ctx, worldID, v.Status.EmbedModel)
		v.Status.LoreEmbedded, v.Status.LoreSemantic, _ = c.st.LoreVectorCount(ctx, worldID, v.Status.EmbedModel)
	}
	return v, nil
}

func eventView(e store.Event, names, places map[string]string, w store.World) EventView {
	v := EventView{Event: e, WitnessNames: []string{}, LocationName: places[e.LocationID]}
	for _, id := range e.Witnesses {
		if n, ok := names[id]; ok {
			v.WitnessNames = append(v.WitnessNames, n)
		}
	}
	if e.Clock >= 0 {
		v.When = world.At(e.Clock, w.CalendarStart).Short()
	}
	return v
}

// SaveOptions saves the memory options.
func (s *MemoryService) SaveOptions(ctx context.Context, worldID string, o MemoryOptions) (MemoryView, error) {
	if err := saveMemoryOptions(ctx, s.chat.st, o); err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// EventInput is an event written or edited by hand.
type EventInput struct {
	Text       string   `json:"text"`
	Kind       string   `json:"kind"`
	Importance int      `json:"importance"`
	Persist    bool     `json:"persist"`
	Pinned     bool     `json:"pinned"`
	Witnesses  []string `json:"witnesses"`
}

func (in EventInput) normalise() (EventInput, error) {
	in.Text = strings.Join(strings.Fields(in.Text), " ")
	if in.Text == "" {
		return in, apperr.New(apperr.CodeInvalidInput, "event text is empty")
	}
	if r := []rune(in.Text); len(r) > prompt.MaxEventText*2 {
		in.Text = string(r[:prompt.MaxEventText*2])
	}
	if !slices.Contains(prompt.EventKinds, in.Kind) {
		in.Kind = "other"
	}
	in.Importance = min(max(in.Importance, 1), 10)
	return in, nil
}

// UpdateEvent edits an event by hand.
func (s *MemoryService) UpdateEvent(ctx context.Context, worldID, id string, in EventInput) (MemoryView, error) {
	if err := s.eventIn(ctx, worldID, id); err != nil {
		return MemoryView{}, err
	}
	in, err := in.normalise()
	if err != nil {
		return MemoryView{}, err
	}
	if err := s.chat.st.UpdateEvent(ctx, id, store.EventEdit{
		Text: in.Text, Kind: in.Kind, Importance: in.Importance, Persist: in.Persist, Pinned: in.Pinned, Witnesses: in.Witnesses,
	}); err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	if err := s.touchedEvent(ctx, worldID, id, false); err != nil {
		return MemoryView{}, err
	}
	s.chat.mem.invalidate(worldID)
	return s.View(ctx, worldID)
}

// touchedEvent keeps scene summaries true to hand edits: a summary edited by hand becomes the
// user's and is never replaced, one deleted is not written again in the background, and an
// edited or deleted event of a scene drops that scene's summary, to be written again.
func (s *MemoryService) touchedEvent(ctx context.Context, worldID, id string, deleted bool) error {
	sceneID, origin, err := s.chat.st.EventOrigin(ctx, id)
	if err != nil {
		return codedStorageErr(err)
	}
	switch {
	case store.IsSummary(origin) && deleted:
		return codedStorageErr(s.chat.setSkipped(ctx, worldID, sceneID, true))
	case origin == store.OriginSummary:
		return codedStorageErr(s.chat.st.SetEventOrigin(ctx, id, store.OriginSummaryEdited))
	case origin == store.OriginReflection && !deleted:
		// A reflection edited by hand is the user's: its pass no longer deletes it.
		return codedStorageErr(s.chat.st.DisownReflection(ctx, id))
	case origin == store.OriginChat && sceneID != "":
		return codedStorageErr(s.chat.st.DeleteSceneSummary(ctx, worldID, sceneID))
	}
	return nil
}

// AddEvent writes an event by hand, dated now. With no witnesses it is witnessed by the player
// and everyone present.
func (s *MemoryService) AddEvent(ctx context.Context, worldID string, in EventInput) (MemoryView, error) {
	in, err := in.normalise()
	if err != nil {
		return MemoryView{}, err
	}
	sc, err := s.chat.load(ctx, worldID)
	if err != nil {
		return MemoryView{}, err
	}
	if len(in.Witnesses) == 0 {
		in.Witnesses = []string{sc.player.ID}
		for _, c := range sc.present {
			in.Witnesses = append(in.Witnesses, c.ID)
		}
	}
	at := 0
	if n := len(sc.msgs); n > 0 {
		at = sc.msgs[n-1].Idx
	}
	e := store.NewEvent{
		SceneID: sc.sceneID, FromIdx: at, ToIdx: at, Clock: sc.world.Clock, Kind: in.Kind,
		Importance: in.Importance, Text: in.Text, Persist: in.Persist, Pinned: in.Pinned,
		Origin: store.OriginManual, Witnesses: in.Witnesses,
	}
	if sc.location != nil {
		e.LocationID = sc.location.ID
	}
	if _, err := s.chat.st.AddEvent(ctx, worldID, e); err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// DeleteEvent forgets an event.
func (s *MemoryService) DeleteEvent(ctx context.Context, worldID, id string) (MemoryView, error) {
	if err := s.eventIn(ctx, worldID, id); err != nil {
		return MemoryView{}, err
	}
	if err := s.touchedEvent(ctx, worldID, id, true); err != nil {
		return MemoryView{}, err
	}
	if err := s.chat.st.DeleteEvent(ctx, id); err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	s.chat.mem.invalidate(worldID)
	return s.View(ctx, worldID)
}

// maxExtractNow bounds one "remember now": about two hundred messages.
const maxExtractNow = 25

// ExtractNow remembers everything not yet remembered, the open scene's last few messages
// included, then embeds what needs it. The user waits; Stop aborts it.
func (s *MemoryService) ExtractNow(ctx context.Context, worldID string) (MemoryView, error) {
	c := s.chat
	err := c.queue.run(ctx, worldID, func(ctx context.Context) error {
		for range maxExtractNow {
			did, err := c.extractNext(ctx, worldID, true)
			if err != nil {
				return err
			}
			if !did {
				break
			}
		}
		_ = c.embedMissing(ctx, worldID)
		return nil
	})
	if err != nil {
		return MemoryView{}, err
	}
	return s.View(ctx, worldID)
}

// maxSummariseNow bounds one "Summarise scenes now".
const maxSummariseNow = 50

// SummariseNow writes the summary of every ended scene that needs one, retrying scenes whose
// answer was unusable before or whose summary was deleted. The user waits; Stop aborts it.
// Scenes not fully remembered yet are left for later.
func (s *MemoryService) SummariseNow(ctx context.Context, worldID string) (MemoryView, error) {
	c := s.chat
	err := c.queue.run(ctx, worldID, func(ctx context.Context) error {
		tried := map[string]bool{}
		for range maxSummariseNow {
			did, err := c.summariseNext(ctx, worldID, true, tried)
			if err != nil || !did {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return MemoryView{}, err
	}
	return s.View(ctx, worldID)
}

// DebugQuery shows how recall would rank for a speaker.
type DebugQuery struct {
	// Query is what was searched: the given text, or the latest lines of the chat.
	Query string `json:"query"`
	FTS   string `json:"fts"`
	// Dense is true when embeddings took part.
	Dense bool `json:"dense"`
	// Hits are the ranked events with their scores and where each went.
	Hits   []DebugHit `json:"hits"`
	Recall string     `json:"recall"`
	Recent string     `json:"recent"`
}

// DebugHit is one ranked event.
type DebugHit struct {
	RecallHit
	Event EventView `json:"event"`
}

// Debug runs recall as the next reply would for speakerID (a character, or NarratorID), over
// query or, when it is blank, the latest lines of the chat. Ghosting is applied as in a turn.
func (s *MemoryService) Debug(ctx context.Context, worldID, speakerID, query string) (DebugQuery, error) {
	c := s.chat
	sc, err := c.load(ctx, worldID)
	if err != nil {
		return DebugQuery{}, err
	}
	sp := speaker{}
	if speakerID != NarratorID && speakerID != "" {
		ch, ok := sc.find(speakerID)
		if !ok {
			return DebugQuery{}, apperr.New(apperr.CodeNotFound, "no such character")
		}
		if !ch.IsPlayer {
			sp = speaker{char: &ch}
		}
	}
	mode := genReply
	if sp.char == nil && speakerID == sc.player.ID {
		mode = genImpersonate
	}
	o := loadMemoryOptions(ctx, c.st)
	if strings.TrimSpace(query) == "" {
		query = queryTextN(sc.msgs, o.lines())
	}
	res := c.memoryFor(ctx, sc, scopeFor(sc, sp, mode), sc.msgs, query, c.lazyEmbed(ctx, query), o).res

	evs, err := c.st.Events(ctx, worldID)
	if err != nil {
		return DebugQuery{}, codedStorageErr(err)
	}
	byID := map[string]store.Event{}
	for _, e := range evs {
		byID[e.ID] = e
	}
	names := map[string]string{}
	for _, ch := range sc.cast {
		names[ch.ID] = ch.Name
	}
	out := DebugQuery{Query: res.query, FTS: res.fts, Dense: res.dense, Recall: res.recall, Recent: res.recent, Hits: []DebugHit{}}
	for _, h := range res.hits {
		if e, ok := byID[h.ID]; ok {
			out.Hits = append(out.Hits, DebugHit{RecallHit: h, Event: eventView(e, names, map[string]string{}, sc.world)})
		}
	}
	return out, nil
}

// DismissSuggestion hides a suggestion for good.
func (s *MemoryService) DismissSuggestion(ctx context.Context, worldID, id string) (MemoryView, error) {
	return s.resolve(ctx, worldID, id, "dismissed")
}

// SuggestionAdded marks a person suggestion done once the user has added them to the cast.
func (s *MemoryService) SuggestionAdded(ctx context.Context, worldID, id string) (MemoryView, error) {
	return s.resolve(ctx, worldID, id, "added")
}

// AddSuggestedLore writes a suggested band or creature into the world's lore: an entry
// titled with its name, keyed on it in both numbers, with the note as its text, in the book
// named book (the screen's words for "from the story"), made when the world has none.
func (s *MemoryService) AddSuggestedLore(ctx context.Context, worldID, id, book string) (MemoryView, error) {
	g, w, err := s.chat.st.Suggestion(ctx, id)
	if err != nil || w != worldID || (g.Kind != prompt.MentionGroup && g.Kind != prompt.MentionCreature) {
		return MemoryView{}, apperr.New(apperr.CodeNotFound, "suggestion not in world")
	}
	book = strings.Join(strings.Fields(book), " ")
	if book == "" {
		return MemoryView{}, apperr.New(apperr.CodeInvalidInput, "book name is empty")
	}
	books, err := s.chat.st.Lorebooks(ctx, worldID)
	if err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	var into store.Lorebook
	for _, b := range books {
		if strings.EqualFold(b.Name, book) {
			into = b
		}
	}
	if into.ID == "" {
		if into, err = s.chat.st.CreateLorebook(ctx, defaultBook(worldID, book)); err != nil {
			return MemoryView{}, codedStorageErr(err)
		}
	}
	title := strings.TrimSpace(g.Name)
	if r := []rune(title); len(r) > 0 {
		title = strings.ToUpper(string(r[0])) + string(r[1:])
	}
	content := strings.TrimSpace(g.Note)
	if content == "" {
		content = title + "."
	}
	if _, err := s.chat.st.SaveLoreEntry(ctx, store.LoreEntry{
		LorebookID: into.ID, Title: title, Keys: prompt.LoreKeys(g.Name), Content: content, Enabled: true,
		Position: "before", Logic: "and_any", WholeWords: true,
	}); err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	return s.resolve(ctx, worldID, id, "added")
}

// AddSuggestedPlace puts a suggested place on the map, unconnected, with its note as the
// description.
func (s *MemoryService) AddSuggestedPlace(ctx context.Context, worldID, id string) (MemoryView, error) {
	g, w, err := s.chat.st.Suggestion(ctx, id)
	if err != nil || w != worldID || g.Kind != "place" {
		return MemoryView{}, apperr.New(apperr.CodeNotFound, "suggestion not in world")
	}
	locs, err := s.chat.st.Locations(ctx, worldID)
	if err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	n := len(locs)
	x, y := 500+float64((n*47)%260)-130, 320+float64((n*83)%200)-100
	if _, err := s.chat.st.CreateLocation(ctx, worldID, g.Name, g.Note, x, y); err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	return s.resolve(ctx, worldID, id, "added")
}

func (s *MemoryService) resolve(ctx context.Context, worldID, id, status string) (MemoryView, error) {
	_, w, err := s.chat.st.Suggestion(ctx, id)
	if err != nil || w != worldID {
		return MemoryView{}, apperr.New(apperr.CodeNotFound, "suggestion not in world")
	}
	if err := s.chat.st.SetSuggestionStatus(ctx, id, status); err != nil {
		return MemoryView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

func (s *MemoryService) eventIn(ctx context.Context, worldID, id string) error {
	w, err := s.chat.st.EventWorld(ctx, id)
	if err != nil || w != worldID {
		return apperr.New(apperr.CodeNotFound, "event not in world")
	}
	return nil
}

// EventEmbedProgress reports progress while "embed now" runs.
const EventEmbedProgress = "embed.progress"

// EmbedProgress is the payload of EventEmbedProgress.
type EmbedProgress struct {
	WorldID string `json:"worldId"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
}

// StageEmbedding is the stage shown while "embed now" runs.
const StageEmbedding = "embedding"

// Embed embeds every memory and semantic lore entry that has no embedding from the server's
// model, reporting progress as it goes; with all set it first drops every embedding the world
// has, so everything is made again. The user waits; Stop keeps what was done.
func (s *MemoryService) Embed(ctx context.Context, worldID string, all bool) (MemoryView, error) {
	c := s.chat
	err := c.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := c.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		info, _ := c.settings.serverInfo(ctx)
		if !info.Embeddings {
			return apperr.New(apperr.CodeNoEmbeddings, "the server has no embeddings model")
		}
		model := embedKey(info.EmbedModel)
		if all {
			if err := c.st.DeleteWorldVectors(ctx, worldID); err != nil {
				return codedStorageErr(err)
			}
			c.mem.invalidate(worldID)
		}
		evDone, evTotal, err := c.st.VectorCount(ctx, worldID, model)
		if err != nil {
			return codedStorageErr(err)
		}
		loDone, loTotal, err := c.st.LoreVectorCount(ctx, worldID, model)
		if err != nil {
			return codedStorageErr(err)
		}
		total := (evTotal - evDone) + (loTotal - loDone)
		c.queue.stage(worldID, StageEmbedding)
		report := func(done int) {
			c.queue.report(EventEmbedProgress, EmbedProgress{WorldID: worldID, Done: done, Total: total})
		}
		report(0)
		events, err := c.embedEvents(ctx, client, worldID, model, 0, report)
		c.mem.invalidate(worldID)
		if err != nil {
			return err
		}
		_, err = c.embedLoreEntries(ctx, client, worldID, model, 0, func(n int) { report(events + n) })
		return err
	})
	if err != nil && apperr.CodeOf(err) != apperr.CodeLLMAborted {
		return MemoryView{}, err
	}
	return s.View(ctx, worldID)
}
