package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/draw"
	"image/jpeg"
	"slices"
	"strings"
	"sync"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/mapread"
	"ipg/internal/portrait"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Building a world's map from a picture of one (M15). A vision model reads the place names
// off the picture one section at a time (prompt.BuildMapTile); internal/mapread merges the
// readings and proposes ways from geometry. Nothing is stored until the user applies the
// reviewed result; the last import can be undone.

// MapImportService reads a map picture and applies the reviewed result to a world's map.
type MapImportService struct {
	chat *ChatService

	mu sync.Mutex
	// reads holds each world's read in progress or finished, kept so a stopped or failed read
	// resumes where it was and the review survives leaving the screen. In memory only: the
	// picture and the readings are the user's to apply, never stored before.
	reads map[string]*mapSession
}

// NewMapImportService builds the service over the chat service's queue and model.
func NewMapImportService(chat *ChatService) *MapImportService {
	return &MapImportService{chat: chat, reads: map[string]*mapSession{}}
}

// mapSession is one picture being read for a world.
type mapSession struct {
	hash     [32]byte
	img      image.Image
	w, h     int
	grid     int // how many of tiles are the grid; the rest are quarters of rejected ones
	tiles    []mapread.Tile
	done     map[int]bool // grid sections read (or given up on)
	readings []mapread.TileReading
	rejected int
}

// MapReading is a read in progress or done: the places found so far with their flags, the
// ways proposed between them, and how far the read got.
type MapReading struct {
	Width  int                 `json:"width"`
	Height int                 `json:"height"`
	Places []mapread.Candidate `json:"places"`
	Ways   []mapread.Way       `json:"ways"`
	// Done and Total count the picture's sections; Done < Total is a stopped read, which
	// ReadMap with the same picture resumes.
	Done  int `json:"done"`
	Total int `json:"total"`
	// Rejected counts sections whose answer looked invented and were read again in quarters.
	Rejected int `json:"rejected"`
}

// EventMapReadProgress reports progress while a map picture is read.
const EventMapReadProgress = "mapread.progress"

// MapReadProgress is the payload of EventMapReadProgress.
type MapReadProgress struct {
	WorldID string `json:"worldId"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	// Names counts the readings so far, before merging.
	Names int `json:"names"`
}

// StageReadingMap is the stage shown while a map picture is read.
const StageReadingMap = "readingmap"

// ReadMap reads the place names off a map picture (a data URL), section by section, and
// returns the merged places and proposed ways. It needs a model that can see
// (ERR_NO_VISION, nothing sent). The user waits; Stop keeps the sections read, and calling
// it again with the same picture resumes. A failed section call ends the read with its error,
// also resumable.
func (s *MapImportService) ReadMap(ctx context.Context, worldID, dataURL string) (MapReading, error) {
	c := s.chat
	if _, err := c.st.World(ctx, worldID); err != nil {
		return MapReading{}, codedStorageErr(err)
	}
	if c.settings.llmClient() == nil {
		return MapReading{}, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	if !c.settings.vision(ctx) {
		return MapReading{}, apperr.New(apperr.CodeNoVision, "the server reads no images")
	}
	if len(dataURL) > maxDataURL {
		return MapReading{}, apperr.New(apperr.CodeImageUnreadable, "data url is %d bytes", len(dataURL))
	}
	raw, err := decodeDataURL(dataURL)
	if err != nil {
		return MapReading{}, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	sess, err := s.session(worldID, raw)
	if err != nil {
		return MapReading{}, err
	}
	err = c.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := c.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		c.queue.stage(worldID, StageReadingMap)
		s.report(worldID, sess)
		for i := 0; i < sess.grid; i++ {
			if s.isDone(sess, i) {
				continue
			}
			if err := s.readSection(ctx, client, worldID, sess, i); err != nil {
				return err
			}
			s.report(worldID, sess)
		}
		return nil
	})
	if err != nil && apperr.CodeOf(err) != apperr.CodeLLMAborted {
		return MapReading{}, err
	}
	return s.reading(sess), nil
}

// CurrentMapRead returns the world's read in progress or finished, if there is one, so the
// review can be opened again. ok is false when there is none.
func (s *MapImportService) CurrentMapRead(ctx context.Context, worldID string) (MapReading, bool) {
	s.mu.Lock()
	sess := s.reads[worldID]
	s.mu.Unlock()
	if sess == nil {
		return MapReading{}, false
	}
	return s.reading(sess), true
}

// DiscardMapRead forgets the world's read and its picture.
func (s *MapImportService) DiscardMapRead(ctx context.Context, worldID string) {
	s.mu.Lock()
	delete(s.reads, worldID)
	s.mu.Unlock()
}

// session returns the world's read of this picture, starting a new one (and forgetting any
// other picture's) when the picture differs.
func (s *MapImportService) session(worldID string, raw []byte) (*mapSession, error) {
	hash := sha256.Sum256(raw)
	s.mu.Lock()
	sess := s.reads[worldID]
	s.mu.Unlock()
	if sess != nil && sess.hash == hash {
		return sess, nil
	}
	img, err := portrait.DecodeMap(raw)
	if err != nil {
		return nil, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	b := img.Bounds()
	tiles := mapread.Tiles(b.Dx(), b.Dy(), mapread.DefaultSide, mapread.DefaultOverlap)
	sess = &mapSession{hash: hash, img: img, w: b.Dx(), h: b.Dy(), grid: len(tiles), tiles: tiles, done: map[int]bool{}}
	s.mu.Lock()
	s.reads[worldID] = sess
	s.mu.Unlock()
	return sess, nil
}

func (s *MapImportService) isDone(sess *mapSession, i int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return sess.done[i]
}

// readSection reads one grid section; an answer that looks invented is read again in
// quarters, and a quarter that looks invented again is left empty.
func (s *MapImportService) readSection(ctx context.Context, client *llm.Client, worldID string, sess *mapSession, i int) error {
	tl := sess.tiles[i]
	rs, err := s.readTile(ctx, client, worldID, sess, tl)
	if err != nil {
		return err
	}
	var got []mapread.TileReading
	var extra []mapread.Tile
	rejected := 0
	if bad, _ := mapread.Suspicious(rs); bad {
		rejected = 1
		for _, q := range mapread.Quarter(tl, sess.w, sess.h) {
			qs, err := s.readTile(ctx, client, worldID, sess, q)
			if err != nil {
				return err
			}
			if bad, _ := mapread.Suspicious(qs); bad {
				continue
			}
			s.mu.Lock()
			q.Index = len(sess.tiles) + len(extra)
			s.mu.Unlock()
			extra = append(extra, q)
			for _, r := range qs {
				got = append(got, mapread.TileReading{Tile: q.Index, Reading: r})
			}
		}
	} else {
		for _, r := range rs {
			got = append(got, mapread.TileReading{Tile: tl.Index, Reading: r})
		}
	}
	s.mu.Lock()
	sess.tiles = append(sess.tiles, extra...)
	sess.readings = append(sess.readings, got...)
	sess.rejected += rejected
	sess.done[i] = true
	s.mu.Unlock()
	return nil
}

// readTile sends one section of the picture and reads the answer.
func (s *MapImportService) readTile(ctx context.Context, client *llm.Client, worldID string, sess *mapSession, tl mapread.Tile) ([]mapread.Reading, error) {
	b := sess.img.Bounds()
	r := image.Rect(b.Min.X+tl.X0, b.Min.Y+tl.Y0, b.Min.X+tl.X1, b.Min.Y+tl.Y1)
	section := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(section, section.Bounds(), sess.img, r.Min, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, section, &jpeg.Options{Quality: 90}); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, err)
	}
	in := prompt.MapTileInput{Tile: tl.Index, X0: tl.X0, Y0: tl.Y0, X1: tl.X1, Y1: tl.Y1}
	msgs, grammar := prompt.BuildMapTile(in, "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(buf.Bytes()))
	t := 0.1
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.MapRead,
		Messages: msgs, MaxTokens: prompt.MapTileMaxTokens,
		Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
	})
	if ctx.Err() != nil {
		return nil, apperr.New(apperr.CodeLLMAborted, "stopped")
	}
	if err != nil {
		return nil, err
	}
	rs, err := prompt.ParseMapTile(res.Text, in)
	s.chat.capture(capture.Record{Purpose: capture.MapRead, WorldID: worldID, MsgIdx: -1,
		Messages: llm.WithoutImages(msgs), Grammar: grammar}, in, res.Text, rs, err)
	if err != nil {
		// An answer that is no list at all reads as nothing, like an empty section.
		return nil, nil
	}
	return rs, nil
}

// report sends the read's progress.
func (s *MapImportService) report(worldID string, sess *mapSession) {
	s.mu.Lock()
	done, names := len(sess.done), len(sess.readings)
	s.mu.Unlock()
	s.chat.queue.report(EventMapReadProgress, MapReadProgress{WorldID: worldID, Done: done, Total: sess.grid, Names: names})
}

// reading merges what a session has read so far.
func (s *MapImportService) reading(sess *mapSession) MapReading {
	s.mu.Lock()
	tiles := append([]mapread.Tile(nil), sess.tiles...)
	readings := append([]mapread.TileReading(nil), sess.readings...)
	done, rejected := len(sess.done), sess.rejected
	s.mu.Unlock()
	places := mapread.Merge(tiles, readings)
	pts := make([]mapread.Point, len(places))
	for i, p := range places {
		pts[i] = p.Point
	}
	if places == nil {
		places = []mapread.Candidate{}
	}
	ways := mapread.Ways(pts)
	if ways == nil {
		ways = []mapread.Way{}
	}
	return MapReading{Width: sess.w, Height: sess.h, Places: places, Ways: ways, Done: done, Total: sess.grid, Rejected: rejected}
}

// ---------------------------------------------------------------- applying

// MapImport is the reviewed result to apply: places in the picture's pixels, ways between
// them by index, with their minutes.
type MapImport struct {
	Places []ImportPlace `json:"places"`
	Ways   []ImportWay   `json:"ways"`
	// Scale is map units per picture pixel; 0 is 1 (a label on the map is about the size it
	// is on a typical map picture).
	Scale float64 `json:"scale"`
	// MoveExisting moves a place already on the map to where the picture has it; otherwise it
	// stays where it is and only its ways are added.
	MoveExisting bool `json:"moveExisting"`
	// Background keeps the picture under the map, covering it at the same scale, so every
	// place sits on its mark.
	Background bool `json:"background"`
}

// ImportPlace is one place to put on the map.
type ImportPlace struct {
	Name string  `json:"name"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	// LoreEntryID is the lore entry the review matched it with (MatchLore), or "" to match by
	// name alone.
	LoreEntryID string `json:"loreEntryId"`
}

// ImportWay is one way to add: A and B index Places.
type ImportWay struct {
	A       int `json:"a"`
	B       int `json:"b"`
	Minutes int `json:"minutes"`
}

// mapImportUndo is what the last import or invention did, for UndoMapImport.
type mapImportUndo struct {
	Created     []string              `json:"created"`
	Connections [][2]string           `json:"connections"`
	Moved       []store.LocationPoint `json:"moved"`
	// Background is the map picture version the import set, 0 when it set none; undo takes
	// the picture off only while it is still that one.
	Background int `json:"background,omitempty"`
}

func mapImportKey(worldID string) string { return "mapimport.last." + worldID }

// ApplyMapImport puts the reviewed places and ways on the world's map. A name already on the
// map is that place (moved to the picture's position only with MoveExisting); a name that is
// a place in the world's lore (its place name or one of its keys) becomes that entry's place,
// with the entry's text as its description. Nothing it adds belongs to a message, so no
// regeneration takes it away. The last import is recorded for UndoMapImport, and the world's
// read is forgotten.
func (s *MapImportService) ApplyMapImport(ctx context.Context, worldID string, in MapImport) (MapView, error) {
	c := s.chat
	if err := c.queue.clear(); err != nil {
		return MapView{}, err
	}
	if _, err := c.st.World(ctx, worldID); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	scale := in.Scale
	if scale <= 0 {
		scale = 1
	}
	locs, err := c.st.Locations(ctx, worldID)
	if err != nil {
		return MapView{}, codedStorageErr(err)
	}
	// The picture is the world's own map: a room somewhere of the same name is another place.
	onMap := map[string]store.Location{}
	for _, l := range locs {
		if l.ParentID != "" {
			continue
		}
		onMap[mapread.Key(l.Name)] = l
	}
	entries, err := c.st.PlaceEntries(ctx, worldID)
	if err != nil {
		return MapView{}, codedStorageErr(err)
	}
	lore := map[string]store.PlaceEntry{}
	for _, e := range entries {
		for _, k := range append([]string{e.PlaceName, e.Title}, e.Keys...) {
			if key := mapread.Key(k); key != "" {
				if _, taken := lore[key]; !taken {
					lore[key] = e
				}
			}
		}
	}
	world, err := c.st.WorldLore(ctx, worldID)
	if err != nil {
		return MapView{}, codedStorageErr(err)
	}
	entryByID := map[string]store.LoreEntry{}
	for _, e := range world {
		entryByID[e.ID] = e
	}
	linked := map[string]bool{} // lore entries already on the map
	for _, l := range locs {
		if l.LoreEntryID != "" {
			linked[l.LoreEntryID] = true
		}
	}

	var undo mapImportUndo
	ids := make([]string, len(in.Places))
	var moved []store.LocationPoint
	for i, p := range in.Places {
		name := strings.TrimSpace(p.Name)
		key := mapread.Key(name)
		if key == "" {
			continue
		}
		x, y := p.X*scale, p.Y*scale
		if l, ok := onMap[key]; ok {
			ids[i] = l.ID
			if in.MoveExisting {
				undo.Moved = append(undo.Moved, store.LocationPoint{ID: l.ID, X: l.X, Y: l.Y})
				moved = append(moved, store.LocationPoint{ID: l.ID, X: x, Y: y})
			}
			continue
		}
		var loc store.Location
		if e, ok := entryByID[p.LoreEntryID]; ok && !linked[e.ID] {
			loc, err = c.st.CreateLocationFrom(ctx, worldID, name, e.Content, x, y, e.ID, "")
			if err == nil {
				linked[e.ID] = true
				_ = c.st.SetMapState(ctx, e.ID, "added")
			}
		} else if e, ok := lore[key]; ok && !linked[e.ID] && e.MapState != "removed" {
			loc, err = c.st.CreateLocationFrom(ctx, worldID, name, e.Content, x, y, e.ID, "")
			if err == nil {
				linked[e.ID] = true
				_ = c.st.SetMapState(ctx, e.ID, "added")
			}
		} else {
			loc, err = c.st.CreateLocation(ctx, worldID, name, "", x, y)
		}
		if err != nil {
			saveMapUndo(ctx, c.st, worldID, undo)
			return MapView{}, codedStorageErr(err)
		}
		ids[i] = loc.ID
		onMap[key] = loc
		undo.Created = append(undo.Created, loc.ID)
	}
	if len(moved) > 0 {
		if err := c.st.MoveLocations(ctx, worldID, moved); err != nil {
			saveMapUndo(ctx, c.st, worldID, undo)
			return MapView{}, codedStorageErr(err)
		}
	}
	had := map[[2]string]bool{}
	if conns, err := c.st.Connections(ctx, worldID); err == nil {
		for _, cn := range conns {
			had[[2]string{cn.A, cn.B}] = true
		}
	}
	for _, w := range in.Ways {
		if w.A < 0 || w.B < 0 || w.A >= len(ids) || w.B >= len(ids) || ids[w.A] == "" || ids[w.B] == "" || ids[w.A] == ids[w.B] {
			continue
		}
		a, b := ids[w.A], ids[w.B]
		if a > b {
			a, b = b, a
		}
		if had[[2]string{a, b}] {
			continue // a way the map already had keeps its time
		}
		if err := c.st.Connect(ctx, worldID, a, b, max(w.Minutes, 0)); err != nil {
			saveMapUndo(ctx, c.st, worldID, undo)
			return MapView{}, codedStorageErr(err)
		}
		had[[2]string{a, b}] = true
		undo.Connections = append(undo.Connections, [2]string{a, b})
	}
	if in.Background {
		s.mu.Lock()
		sess := s.reads[worldID]
		s.mu.Unlock()
		if sess != nil {
			data, _, _, err := portrait.NormalizeMapImage(sess.img)
			if err == nil {
				v, err := c.st.SetMapImage(ctx, worldID, portrait.MIME, data, 0, 0, float64(sess.w)*scale, float64(sess.h)*scale)
				if err != nil {
					saveMapUndo(ctx, c.st, worldID, undo)
					return MapView{}, codedStorageErr(err)
				}
				undo.Background = v
			}
		}
	}
	saveMapUndo(ctx, c.st, worldID, undo)
	s.DiscardMapRead(ctx, worldID)
	c.queue.report(EventMap, MapUpdated{WorldID: worldID})
	return s.mapView(ctx, worldID)
}

// UndoMapImport takes back the last import, or the last places invented (AddInventedPlaces): the
// places it created (except one somebody is at or in, or that has been given another place to
// hold, which stays with its ways), the ways it added, and the moves it made.
func (s *MapImportService) UndoMapImport(ctx context.Context, worldID string) (MapView, error) {
	c := s.chat
	if err := c.queue.clear(); err != nil {
		return MapView{}, err
	}
	raw, err := c.st.Setting(ctx, mapImportKey(worldID), "")
	if err != nil {
		return MapView{}, codedStorageErr(err)
	}
	var undo mapImportUndo
	if raw == "" || json.Unmarshal([]byte(raw), &undo) != nil {
		return MapView{}, apperr.New(apperr.CodeNothingToRetry, "no import to undo")
	}
	locs, err := c.st.Locations(ctx, worldID)
	if err != nil {
		return MapView{}, codedStorageErr(err)
	}
	tree := store.PlaceTree(locs)
	occupied := map[string]bool{}
	keep := func(id string) {
		for _, x := range tree.Chain(id) {
			occupied[x] = true
		}
	}
	for _, l := range locs {
		if l.ParentID != "" && !slices.Contains(undo.Created, l.ID) {
			keep(l.ParentID)
		}
	}
	chars, err := c.st.Characters(ctx, worldID)
	if err != nil {
		return MapView{}, codedStorageErr(err)
	}
	for _, ch := range chars {
		if ch.LocationID != "" {
			keep(ch.LocationID)
		}
	}
	if sc, err := c.st.OpenScene(ctx, worldID); err == nil && sc.LocationID != "" {
		keep(sc.LocationID)
	}
	removed := map[string]bool{}
	for _, id := range slices.Backward(undo.Created) { // rooms before the place holding them
		if occupied[id] {
			continue
		}
		l, err := c.st.Location(ctx, id)
		if err != nil {
			continue // deleted by hand since
		}
		if err := c.st.DeleteLocation(ctx, id); err != nil {
			return MapView{}, codedStorageErr(err)
		}
		if l.LoreEntryID != "" {
			_ = c.st.SetMapState(ctx, l.LoreEntryID, "")
		}
		removed[id] = true
	}
	for _, cn := range undo.Connections {
		if removed[cn[0]] || removed[cn[1]] {
			continue // gone with its place
		}
		if occupied[cn[0]] && occupied[cn[1]] {
			continue
		}
		_ = c.st.Disconnect(ctx, cn[0], cn[1])
	}
	if len(undo.Moved) > 0 {
		var back []store.LocationPoint
		for _, p := range undo.Moved {
			if _, err := c.st.Location(ctx, p.ID); err == nil {
				back = append(back, p)
			}
		}
		if err := c.st.MoveLocations(ctx, worldID, back); err != nil {
			return MapView{}, codedStorageErr(err)
		}
	}
	if undo.Background > 0 {
		if info, err := c.st.MapImageInfo(ctx, worldID); err == nil && info.Has && info.Version == undo.Background {
			if err := c.st.ClearMapImage(ctx, worldID); err != nil {
				return MapView{}, codedStorageErr(err)
			}
		}
	}
	if err := c.st.SetSetting(ctx, mapImportKey(worldID), ""); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	c.queue.report(EventMap, MapUpdated{WorldID: worldID})
	return s.mapView(ctx, worldID)
}

// saveMapUndo records what an import did, even one cut short by an error. An import that
// changed nothing clears the record: undo always means the latest import.
func saveMapUndo(ctx context.Context, st *store.Store, worldID string, undo mapImportUndo) {
	value := ""
	if len(undo.Created) > 0 || len(undo.Connections) > 0 || len(undo.Moved) > 0 || undo.Background > 0 {
		raw, _ := json.Marshal(undo)
		value = string(raw)
	}
	_ = st.SetSetting(ctx, mapImportKey(worldID), value)
}

// mapView is the map screen's view after an import or its undo.
func (s *MapImportService) mapView(ctx context.Context, worldID string) (MapView, error) {
	return NewMapService(s.chat.st, s.chat.queue).View(ctx, worldID)
}

// ---------------------------------------------------------------- sea crossings

// EventMapSeaProgress reports progress while ways are checked for crossing water.
const EventMapSeaProgress = "mapsea.progress"

// MapSeaProgress is the payload of EventMapSeaProgress.
type MapSeaProgress struct {
	WorldID string `json:"worldId"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
}

// StageCheckingSea is the stage shown while ways are checked for crossing water.
const StageCheckingSea = "mapsea"

// SuggestFerries asks the model which of the review's ways cross water: each section of the
// picture is drawn with its ways as numbered lines (mapread.DrawWays) and the model names the
// lines that need a boat. points are the places in picture pixels as the review has them now
// (moved or not); ways index points. It returns the indexes of the ways that may cross water:
// a suggestion for the review (measured, about half of what it flags is land), never applied.
// It needs the world's read (its picture) and a model that can see. Stop keeps what was found.
func (s *MapImportService) SuggestFerries(ctx context.Context, worldID string, points []mapread.Point, ways [][2]int) ([]int, error) {
	c := s.chat
	s.mu.Lock()
	sess := s.reads[worldID]
	s.mu.Unlock()
	if sess == nil {
		return nil, apperr.New(apperr.CodeNotFound, "no map picture read for this world")
	}
	if c.settings.llmClient() == nil {
		return nil, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	if !c.settings.vision(ctx) {
		return nil, apperr.New(apperr.CodeNoVision, "the server reads no images")
	}
	s.mu.Lock()
	grid := append([]mapread.Tile(nil), sess.tiles[:sess.grid]...)
	s.mu.Unlock()
	owned := mapread.AssignWays(grid, points, ways)
	total := 0
	for _, ws := range owned {
		if len(ws) > 0 {
			total++
		}
	}
	found := []int{}
	err := c.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := c.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		c.queue.stage(worldID, StageCheckingSea)
		done := 0
		c.queue.report(EventMapSeaProgress, MapSeaProgress{WorldID: worldID, Done: 0, Total: total})
		for ti, ws := range owned {
			if len(ws) == 0 {
				continue
			}
			drawn := make([][2]int, len(ws))
			for i, wi := range ws {
				drawn[i] = ways[wi]
			}
			img := mapread.DrawWays(sess.img, mapread.OverlayRect(grid[ti], sess.w, sess.h), points, drawn)
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
				return apperr.Wrap(apperr.CodeInternal, err)
			}
			in := prompt.MapSeaInput{Tile: grid[ti].Index, Lines: len(ws)}
			msgs, grammar := prompt.BuildMapSea(in, "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(buf.Bytes()))
			t := 0.1
			res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.MapSea, Messages: msgs, MaxTokens: prompt.MapSeaMaxTokens,
				Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar})
			if ctx.Err() != nil {
				return apperr.New(apperr.CodeLLMAborted, "stopped")
			}
			if err != nil {
				return err
			}
			lines, perr := prompt.ParseMapSea(res.Text, in)
			c.capture(capture.Record{Purpose: capture.MapSea, WorldID: worldID, MsgIdx: -1,
				Messages: llm.WithoutImages(msgs), Grammar: grammar}, in, res.Text, lines, perr)
			for _, n := range lines {
				found = append(found, ws[n-1])
			}
			done++
			c.queue.report(EventMapSeaProgress, MapSeaProgress{WorldID: worldID, Done: done, Total: total})
		}
		return nil
	})
	if err != nil && apperr.CodeOf(err) != apperr.CodeLLMAborted {
		return nil, err
	}
	return found, nil
}
