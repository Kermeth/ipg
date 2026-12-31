package app

import (
	"context"
	"slices"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/llm"
	"ipg/internal/lore"
	"ipg/internal/memory"
	"ipg/internal/store"
)

// Lore: each enabled book scans its own depth of the latest messages for keys, and entries
// marked semantic also activate when the turn's query is close enough in meaning. Each book
// spends at most its own budget; the results fill the world-info markers.

// loreResult is what the lorebooks add to one prompt, and why.
type loreResult struct {
	before, after string
	hits          []LoreHit
}

// LoreHit is an activated entry, with its book.
type LoreHit struct {
	lore.Hit
	Book string `json:"book"`
}

// loreBlocks activates a world's lore against the latest messages.
// skip holds entries whose text the prompt already carries (sceneLoreSkip): the place the
// scene is in, whose text is its description, and the present characters made from lore,
// whose cards say it.
func (s *ChatService) loreBlocks(ctx context.Context, worldID string, history []store.Message, embed func() ([]float32, string), skip ...string) loreResult {
	var res loreResult
	books, err := s.st.Lorebooks(ctx, worldID)
	if err != nil || len(books) == 0 {
		return res
	}
	entries, err := s.st.WorldLore(ctx, worldID)
	if err != nil || len(entries) == 0 {
		return res
	}
	byBook := map[string][]store.LoreEntry{}
	semantic := false
	for _, e := range entries {
		if e.Enabled && !slices.Contains(skip, e.ID) {
			byBook[e.LorebookID] = append(byBook[e.LorebookID], e)
			semantic = semantic || e.Semantic
		}
	}
	var vecs map[string][]float32
	var qv []float32
	if semantic {
		if v, model := embed(); v != nil {
			qv = v
			vecs, _ = s.st.LoreVectors(ctx, worldID, model)
		}
	}
	var before, after []string
	for _, b := range books {
		list := byBook[b.ID]
		if !b.Enabled || len(list) == 0 {
			continue
		}
		scan := scanText(history, b.ScanDepth)
		meaning := map[string]bool{}
		conv := make([]lore.Entry, len(list))
		for i, e := range list {
			conv[i] = toLoreEntry(e)
			if e.Semantic && qv != nil {
				if v, ok := vecs[e.ID]; ok && memory.Cosine(qv, v) >= b.Threshold {
					meaning[e.ID] = true
				}
			}
		}
		r := lore.Activate(conv, scan, meaning, b.Budget, llm.Estimate)
		if r.Before != "" {
			before = append(before, r.Before)
		}
		if r.After != "" {
			after = append(after, r.After)
		}
		for _, h := range r.Hits {
			res.hits = append(res.hits, LoreHit{Hit: h, Book: b.Name})
		}
	}
	res.before, res.after = strings.Join(before, "\n\n"), strings.Join(after, "\n\n")
	return res
}

// scanText is the text a book scans: its depth of the latest messages, speaker names included
// so a key can match who is talking.
func scanText(history []store.Message, depth int) string {
	depth = max(depth, 1)
	var parts []string
	for i := len(history) - 1; i >= 0 && len(parts) < depth; i-- {
		m := history[i]
		if m.Hidden {
			continue
		}
		parts = append(parts, m.SpeakerName+": "+m.Content)
	}
	return strings.Join(parts, "\n")
}

func toLoreEntry(e store.LoreEntry) lore.Entry {
	return lore.Entry{
		ID: e.ID, Title: e.Title, Keys: e.Keys, SecondaryKeys: e.SecondaryKeys, Logic: e.Logic,
		Content: e.Content, Constant: e.Constant, Position: e.Position, Order: e.Order,
		CaseSensitive: e.CaseSensitive, WholeWords: e.WholeWords,
	}
}

// embedLore embeds semantic entries that have no vector from the current model.
func (s *ChatService) embedLore(ctx context.Context, worldID string) {
	client := s.settings.llmClient()
	if client == nil {
		return
	}
	info, _ := s.settings.serverInfo(ctx)
	if !info.Embeddings {
		return
	}
	_, _ = s.embedLoreEntries(ctx, client, worldID, embedKey(info.EmbedModel), embedBatchesPerRun, nil)
}

// LoreService edits a world's lorebooks.
type LoreService struct {
	chat *ChatService
}

// NewLoreService builds the service over the chat service.
func NewLoreService(chat *ChatService) *LoreService { return &LoreService{chat: chat} }

// LorebookView is a book with how many entries it has.
type LorebookView struct {
	store.Lorebook
	Entries int `json:"entries"`
}

// LoreView is the Lore screen's list of books.
type LoreView struct {
	Books []LorebookView `json:"books"`
	// Embeddings says whether semantic entries can activate.
	Embeddings bool `json:"embeddings"`
}

// List returns a world's books.
func (s *LoreService) List(ctx context.Context, worldID string) (LoreView, error) {
	st := s.chat.st
	if _, err := st.World(ctx, worldID); err != nil {
		return LoreView{}, codedStorageErr(err)
	}
	books, err := st.Lorebooks(ctx, worldID)
	if err != nil {
		return LoreView{}, codedStorageErr(err)
	}
	v := LoreView{Books: make([]LorebookView, 0, len(books))}
	for _, b := range books {
		es, err := st.LoreEntries(ctx, b.ID)
		if err != nil {
			return LoreView{}, codedStorageErr(err)
		}
		v.Books = append(v.Books, LorebookView{Lorebook: b, Entries: len(es)})
	}
	if info, _ := s.chat.settings.knownServerInfo(ctx); info.Embeddings {
		v.Embeddings = true
	}
	return v, nil
}

// defaultBook is a new book's settings. The 0.55 threshold was measured with
// Qwen3-Embedding-0.6B: a clearly related sentence scored 0.64 against an entry, a passing
// mention of its subject 0.40, an unrelated one 0.27.
func defaultBook(worldID, name string) store.Lorebook {
	return store.Lorebook{WorldID: worldID, Name: name, Enabled: true, ScanDepth: 4, Budget: 600, Threshold: 0.55}
}

// CreateBook adds an empty book.
func (s *LoreService) CreateBook(ctx context.Context, worldID, name string) (LoreView, error) {
	if blank(name) {
		return LoreView{}, apperr.New(apperr.CodeInvalidInput, "name is empty")
	}
	if _, err := s.chat.st.CreateLorebook(ctx, defaultBook(worldID, name)); err != nil {
		return LoreView{}, codedStorageErr(err)
	}
	return s.List(ctx, worldID)
}

// UpdateBook saves a book's name and settings.
func (s *LoreService) UpdateBook(ctx context.Context, worldID string, b store.Lorebook) (LoreView, error) {
	if err := s.bookIn(ctx, worldID, b.ID); err != nil {
		return LoreView{}, err
	}
	if blank(b.Name) {
		return LoreView{}, apperr.New(apperr.CodeInvalidInput, "name is empty")
	}
	b.ScanDepth = min(max(b.ScanDepth, 1), 50)
	b.Budget = min(max(b.Budget, 0), 4000)
	b.Threshold = min(max(b.Threshold, 0.1), 0.99)
	if err := s.chat.st.UpdateLorebook(ctx, b); err != nil {
		return LoreView{}, codedStorageErr(err)
	}
	return s.List(ctx, worldID)
}

// DeleteBook removes a book and its entries.
func (s *LoreService) DeleteBook(ctx context.Context, worldID, id string) (LoreView, error) {
	if err := s.bookIn(ctx, worldID, id); err != nil {
		return LoreView{}, err
	}
	if err := s.chat.st.DeleteLorebook(ctx, id); err != nil {
		return LoreView{}, codedStorageErr(err)
	}
	return s.List(ctx, worldID)
}

// Entries lists a book's entries.
func (s *LoreService) Entries(ctx context.Context, worldID, bookID string) ([]store.LoreEntry, error) {
	if err := s.bookIn(ctx, worldID, bookID); err != nil {
		return nil, err
	}
	es, err := s.chat.st.LoreEntries(ctx, bookID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	return es, nil
}

// SaveEntry creates an entry (empty id) or rewrites one, and returns the book's entries. A
// semantic entry is embedded straight away when the server can.
func (s *LoreService) SaveEntry(ctx context.Context, worldID string, e store.LoreEntry) ([]store.LoreEntry, error) {
	st := s.chat.st
	if e.ID != "" {
		old, err := st.LoreEntry(ctx, e.ID)
		if err != nil {
			return nil, codedStorageErr(err)
		}
		e.LorebookID = old.LorebookID
	}
	if err := s.bookIn(ctx, worldID, e.LorebookID); err != nil {
		return nil, err
	}
	e.Content = strings.TrimSpace(e.Content)
	if e.Content == "" {
		return nil, apperr.New(apperr.CodeInvalidInput, "entry content is empty")
	}
	e.Title = strings.TrimSpace(e.Title)
	e.Keys, e.SecondaryKeys = trimList(e.Keys), trimList(e.SecondaryKeys)
	switch e.Logic {
	case lore.AndAny, lore.AndAll, lore.NotAny, lore.NotAll:
	default:
		e.Logic = lore.AndAny
	}
	if e.Position != lore.After {
		e.Position = lore.Before
	}
	if _, err := st.SaveLoreEntry(ctx, e); err != nil {
		return nil, codedStorageErr(err)
	}
	if e.Semantic {
		s.chat.embedLore(ctx, worldID)
	}
	return s.Entries(ctx, worldID, e.LorebookID)
}

// DeleteEntry removes an entry and returns its book's entries.
func (s *LoreService) DeleteEntry(ctx context.Context, worldID, id string) ([]store.LoreEntry, error) {
	e, err := s.chat.st.LoreEntry(ctx, id)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	if err := s.bookIn(ctx, worldID, e.LorebookID); err != nil {
		return nil, err
	}
	if err := s.chat.st.DeleteLoreEntry(ctx, id); err != nil {
		return nil, codedStorageErr(err)
	}
	return s.Entries(ctx, worldID, e.LorebookID)
}

// LoreImport is the result of importing a book.
type LoreImport struct {
	View     LoreView       `json:"view"`
	BookID   string         `json:"bookId"`
	Warnings []lore.Warning `json:"warnings"`
}

// Import reads SillyTavern World Info JSON (or a bare character_book) into a new book.
func (s *LoreService) Import(ctx context.Context, worldID, text, fileName string) (LoreImport, error) {
	name := strings.TrimSuffix(strings.TrimSpace(fileName), ".json")
	if name == "" {
		name = "Imported lore"
	}
	return s.importBook(ctx, worldID, []byte(text), name)
}

// ImportCharacterBook turns a character card's embedded lorebook into a book of the world.
func (s *LoreService) ImportCharacterBook(ctx context.Context, worldID, characterID string) (LoreImport, error) {
	c, err := s.chat.st.Character(ctx, characterID)
	if err != nil || c.WorldID != worldID {
		return LoreImport{}, apperr.New(apperr.CodeNotFound, "character not in world")
	}
	raw, err := s.chat.st.CharacterBook(ctx, characterID)
	if err != nil {
		return LoreImport{}, codedStorageErr(err)
	}
	return s.importBook(ctx, worldID, []byte(raw), c.Name)
}

func (s *LoreService) importBook(ctx context.Context, worldID string, data []byte, name string) (LoreImport, error) {
	in, err := lore.Parse(data, name)
	if err != nil {
		return LoreImport{}, apperr.New(apperr.CodeNotALorebook, "%v", err)
	}
	b := defaultBook(worldID, in.Name)
	if in.ScanDepth > 0 {
		b.ScanDepth = min(in.ScanDepth, 50)
	}
	if in.Budget > 0 {
		b.Budget = min(in.Budget, 4000)
	}
	st := s.chat.st
	b, err = st.CreateLorebook(ctx, b)
	if err != nil {
		return LoreImport{}, codedStorageErr(err)
	}
	semantic := false
	for _, e := range in.Entries {
		if _, err := st.SaveLoreEntry(ctx, store.LoreEntry{
			LorebookID: b.ID, Title: e.Title, Keys: e.Keys, SecondaryKeys: e.SecondaryKeys, Logic: e.Logic,
			Content: e.Content, Constant: e.Constant, Enabled: e.Enabled, Position: e.Position, Order: e.Order,
			CaseSensitive: e.CaseSensitive, WholeWords: e.WholeWords, Semantic: e.Semantic,
		}); err != nil {
			return LoreImport{}, codedStorageErr(err)
		}
		semantic = semantic || e.Semantic
	}
	if semantic {
		s.chat.embedLore(ctx, worldID)
	}
	// The background run reads the new entries for places and people while idle.
	s.chat.scheduleBackground(worldID)
	v, err := s.List(ctx, worldID)
	if err != nil {
		return LoreImport{}, err
	}
	return LoreImport{View: v, BookID: b.ID, Warnings: in.Warnings}, nil
}

// LoreTest shows what lore the next reply would get, and why.
type LoreTest struct {
	Hits   []LoreHit `json:"hits"`
	Before string    `json:"before"`
	After  string    `json:"after"`
}

// Test activates lore against text, or against the latest messages when text is blank, as a
// reply would.
func (s *LoreService) Test(ctx context.Context, worldID, text string) (LoreTest, error) {
	sc, err := s.chat.load(ctx, worldID)
	if err != nil {
		return LoreTest{}, err
	}
	history := sc.msgs
	query := queryText(history)
	if !blank(text) {
		history = []store.Message{{Content: text}}
		query = text
	}
	r := s.chat.loreBlocks(ctx, worldID, history, s.chat.lazyEmbed(ctx, query), s.chat.sceneLoreSkip(ctx, sc)...)
	if r.hits == nil {
		r.hits = []LoreHit{}
	}
	return LoreTest{Hits: r.hits, Before: r.before, After: r.after}, nil
}

func (s *LoreService) bookIn(ctx context.Context, worldID, id string) error {
	b, err := s.chat.st.Lorebook(ctx, id)
	if err != nil || b.WorldID != worldID {
		return apperr.New(apperr.CodeNotFound, "lorebook not in world")
	}
	return nil
}

func trimList(in []string) []string {
	out := []string{}
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// PlaceStatus says how far the place pass has read a world's lore, and how many of the places
// it found are not on the map yet.
type PlaceStatus struct {
	Read    int `json:"read"`
	Places  int `json:"places"`
	Total   int `json:"total"`
	Undrawn int `json:"undrawn"`
}

// ReadPlaces reads every lore entry not yet read as a place, then draws every place known
// from the lore on the map, whether the story has reached it or not (a place the user deleted
// stays deleted). The user waits; Stop aborts it.
func (s *LoreService) ReadPlaces(ctx context.Context, worldID string) (PlaceStatus, error) {
	return s.readAndDraw(ctx, worldID, func(ctx context.Context, worldID string) (int, error) {
		return s.chat.readPlaces(ctx, worldID, 40)
	})
}

func (s *LoreService) readAndDraw(ctx context.Context, worldID string, read func(context.Context, string) (int, error)) (PlaceStatus, error) {
	c := s.chat
	err := c.queue.run(ctx, worldID, func(ctx context.Context) error {
		if _, err := read(ctx, worldID); err != nil {
			return err
		}
		_, err := c.drawPlaces(ctx, worldID)
		return err
	})
	if err != nil {
		return PlaceStatus{}, err
	}
	return placeStatus(ctx, c.st, worldID)
}

// ReadPlacesAgain reads every entry as a place once more, for lore read before the app knew of
// places inside places. An entry keeps its old reading until the new one is in, so a model that
// cannot answer costs nothing. Nothing already on the map moves, and nothing taken off it returns.
func (s *LoreService) ReadPlacesAgain(ctx context.Context, worldID string) (PlaceStatus, error) {
	return s.readAndDraw(ctx, worldID, s.chat.rereadPlaces)
}

func placeStatus(ctx context.Context, st *store.Store, worldID string) (PlaceStatus, error) {
	read, places, total, undrawn, err := st.PlaceCounts(ctx, worldID)
	if err != nil {
		return PlaceStatus{}, codedStorageErr(err)
	}
	return PlaceStatus{Read: read, Places: places, Total: total, Undrawn: undrawn}, nil
}
