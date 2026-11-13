package app

import (
	"context"
	"slices"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/portrait"
	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/world"
)

// MapService edits a world's map: its locations, the ways between them, and who is where.
// The player moves by travelling (ChatService.Travel), never by being placed.
type MapService struct {
	st    *store.Store
	queue *modelQueue
}

// NewMapService builds the service. The queue is consulted, never used: placing someone
// changes who is present, which a generation in flight is reading.
func NewMapService(st *store.Store, queue *modelQueue) *MapService {
	return &MapService{st: st, queue: queue}
}

// MapView is everything the map screen draws.
type MapView struct {
	Locations   []store.Location   `json:"locations"`
	Connections []store.Connection `json:"connections"`
	Characters  []CastEntry        `json:"characters"`
	// HereID is where the current scene takes place, or "".
	HereID string `json:"hereId"`
	// Grow is whether lore places are added as the story reaches them; Places says how far
	// the lorebooks have been read for places.
	Grow   bool        `json:"grow"`
	Places PlaceStatus `json:"places"`
	// ImportUndo says the last map import (MapImportService) can still be undone.
	ImportUndo bool `json:"importUndo"`
	// Background is the picture drawn under the map, if any (MapBackground fetches it).
	Background store.MapImageInfo `json:"background"`
}

// LocationInput is a new location.
type LocationInput struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
}

// View returns the world's map.
func (s *MapService) View(ctx context.Context, worldID string) (MapView, error) {
	if _, err := s.st.World(ctx, worldID); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	if _, err := ensurePlayer(ctx, s.st, worldID); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	open, err := s.st.OpenScene(ctx, worldID)
	if err != nil {
		return MapView{}, codedStorageErr(err)
	}
	var v MapView
	if v.Locations, err = s.st.Locations(ctx, worldID); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	if v.Connections, err = s.st.Connections(ctx, worldID); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	if v.Characters, err = castOf(ctx, s.st, worldID, open.ID); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	v.HereID = open.LocationID
	v.Grow = loadMapGrow(ctx, s.st)
	if v.Places, err = placeStatus(ctx, s.st, worldID); err != nil {
		return MapView{}, err
	}
	if undo, err := s.st.Setting(ctx, mapImportKey(worldID), ""); err == nil && undo != "" {
		v.ImportUndo = true
	}
	if v.Background, err = s.st.MapImageInfo(ctx, worldID); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	return v, nil
}

// MapBackground returns the picture under a world's map as a data URI, or "" when it has
// none (MapView.Background says where it lies).
func (s *MapService) MapBackground(ctx context.Context, worldID string) (string, error) {
	mime, data, err := s.st.MapImage(ctx, worldID)
	if err != nil {
		return "", codedStorageErr(err)
	}
	return imageDataURL(mime, data), nil
}

// SetMapBackground puts a picture (a data URL) under a world's map at one map unit per
// picture pixel from the origin, which is where a map import puts places read off it: a map
// imported without its picture gets it back with every place on its mark.
func (s *MapService) SetMapBackground(ctx context.Context, worldID, dataURL string) (MapView, error) {
	if _, err := s.st.World(ctx, worldID); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	if len(dataURL) > maxDataURL {
		return MapView{}, apperr.New(apperr.CodeImageUnreadable, "data url is %d bytes", len(dataURL))
	}
	raw, err := decodeDataURL(dataURL)
	if err != nil {
		return MapView{}, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	img, err := portrait.DecodeMap(raw)
	if err != nil {
		return MapView{}, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	data, _, _, err := portrait.NormalizeMapImage(img)
	if err != nil {
		return MapView{}, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	b := img.Bounds()
	if _, err := s.st.SetMapImage(ctx, worldID, portrait.MIME, data, 0, 0, float64(b.Dx()), float64(b.Dy())); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// ClearMapBackground takes the picture off a world's map; the places stay where they are.
func (s *MapService) ClearMapBackground(ctx context.Context, worldID string) (MapView, error) {
	if err := s.st.ClearMapImage(ctx, worldID); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// CreateLocation adds a place to the map.
func (s *MapService) CreateLocation(ctx context.Context, worldID string, in LocationInput) (MapView, error) {
	if blank(in.Name) {
		return MapView{}, apperr.New(apperr.CodeInvalidInput, "location name is empty")
	}
	if _, err := s.st.CreateLocation(ctx, worldID, in.Name, in.Description, in.X, in.Y); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// UpdateLocation renames a place or rewrites its description.
func (s *MapService) UpdateLocation(ctx context.Context, worldID, id, name, description string) (MapView, error) {
	if blank(name) {
		return MapView{}, apperr.New(apperr.CodeInvalidInput, "location name is empty")
	}
	if err := s.locationIn(ctx, worldID, id); err != nil {
		return MapView{}, err
	}
	if err := s.st.UpdateLocation(ctx, id, name, description); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// SetSpots replaces a place's named parts ("bar", "hearth"), as the user lists them: blanks
// and repeats are dropped, names are clipped, at most prompt.MaxSpots are kept. People whose
// SetIndoors says whether a place is under a roof: the stage lights it with lamps at night
// rather than moonlight. Presentation only.
func (s *MapService) SetIndoors(ctx context.Context, worldID, id string, indoors bool) (MapView, error) {
	if err := s.locationIn(ctx, worldID, id); err != nil {
		return MapView{}, err
	}
	if err := s.st.SetIndoors(ctx, id, indoors); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// spot is no longer listed keep it until the story moves them.
func (s *MapService) SetSpots(ctx context.Context, worldID, id string, spots []string) (MapView, error) {
	if err := s.locationIn(ctx, worldID, id); err != nil {
		return MapView{}, err
	}
	out := []string{}
	for _, sp := range spots {
		sp = strings.Join(strings.Fields(sp), " ")
		if r := []rune(sp); len(r) > prompt.MaxSpot {
			sp = string(r[:prompt.MaxSpot])
		}
		if sp == "" || len(out) >= prompt.MaxSpots || slices.ContainsFunc(out, func(k string) bool { return prompt.SpotKey(k) == prompt.SpotKey(sp) }) {
			continue
		}
		out = append(out, sp)
	}
	if err := s.st.SetSpots(ctx, id, out); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// MoveLocation changes where the map draws a place. It returns nothing: it runs on every drag.
func (s *MapService) MoveLocation(ctx context.Context, worldID, id string, x, y float64) error {
	if err := s.locationIn(ctx, worldID, id); err != nil {
		return err
	}
	if err := s.st.MoveLocation(ctx, id, x, y); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// TidyResult is the map after tidying, and where every place was before, for undo.
type TidyResult struct {
	View   MapView               `json:"view"`
	Before []store.LocationPoint `json:"before"`
}

// Tidy lays the whole map out again (world.Layout): places joined by a way sit at a distance
// that grows with the journey, and no two places or names overlap. It moves places the user
// arranged by hand, so it hands back where they were; MoveLocations with Before undoes it.
func (s *MapService) Tidy(ctx context.Context, worldID string) (TidyResult, error) {
	if _, err := s.st.World(ctx, worldID); err != nil {
		return TidyResult{}, codedStorageErr(err)
	}
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return TidyResult{}, codedStorageErr(err)
	}
	conns, err := s.st.Connections(ctx, worldID)
	if err != nil {
		return TidyResult{}, codedStorageErr(err)
	}
	idx := make(map[string]int, len(locs))
	nodes := make([]world.LayoutNode, len(locs))
	before := make([]store.LocationPoint, len(locs))
	for i, l := range locs {
		idx[l.ID] = i
		nodes[i] = world.LayoutNode{X: l.X, Y: l.Y, Label: world.LabelWidth(l.Name)}
		before[i] = store.LocationPoint{ID: l.ID, X: l.X, Y: l.Y}
	}
	edges := make([]world.LayoutEdge, 0, len(conns))
	for _, c := range conns {
		a, okA := idx[c.A]
		b, okB := idx[c.B]
		if okA && okB {
			edges = append(edges, world.LayoutEdge{A: a, B: b, Minutes: c.Minutes})
		}
	}
	after := world.Layout(nodes, edges)
	points := make([]store.LocationPoint, len(locs))
	for i, l := range locs {
		points[i] = store.LocationPoint{ID: l.ID, X: after[i].X, Y: after[i].Y}
	}
	if err := s.st.MoveLocations(ctx, worldID, points); err != nil {
		return TidyResult{}, codedStorageErr(err)
	}
	v, err := s.View(ctx, worldID)
	if err != nil {
		return TidyResult{}, err
	}
	return TidyResult{View: v, Before: before}, nil
}

// MoveLocations moves several places at once (undoing a tidy).
func (s *MapService) MoveLocations(ctx context.Context, worldID string, points []store.LocationPoint) (MapView, error) {
	if _, err := s.st.World(ctx, worldID); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	if err := s.st.MoveLocations(ctx, worldID, points); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// DeleteLocation removes a place. Whoever was there goes offstage.
func (s *MapService) DeleteLocation(ctx context.Context, worldID, id string) (MapView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return MapView{}, err
	}
	l, err := s.st.Location(ctx, id)
	if err != nil || l.WorldID != worldID {
		return MapView{}, apperr.New(apperr.CodeNotFound, "location not in world")
	}
	if err := s.st.DeleteLocation(ctx, id); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	// A lore place the user deletes stays deleted: the map never grows it back.
	if l.LoreEntryID != "" {
		if err := s.st.SetMapState(ctx, l.LoreEntryID, "removed"); err != nil {
			return MapView{}, codedStorageErr(err)
		}
	}
	return s.View(ctx, worldID)
}

// Connect joins two places, or changes how many minutes the way takes.
func (s *MapService) Connect(ctx context.Context, worldID, a, b string, minutes int) (MapView, error) {
	if a == b || minutes < 0 {
		return MapView{}, apperr.New(apperr.CodeInvalidInput, "bad connection")
	}
	if err := s.st.Connect(ctx, worldID, a, b, minutes); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// Disconnect removes the way between two places.
func (s *MapService) Disconnect(ctx context.Context, worldID, a, b string) (MapView, error) {
	if err := s.locationIn(ctx, worldID, a); err != nil {
		return MapView{}, err
	}
	if err := s.st.Disconnect(ctx, a, b); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

// PlaceCharacter puts a character at a place, or offstage with "". Placing someone where the
// scene is brings them into it; moving someone present elsewhere takes them out.
func (s *MapService) PlaceCharacter(ctx context.Context, worldID, characterID, locationID string) (MapView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return MapView{}, err
	}
	c, err := s.st.Character(ctx, characterID)
	if err != nil || c.WorldID != worldID {
		return MapView{}, apperr.New(apperr.CodeNotFound, "character not in world")
	}
	if c.IsPlayer {
		return MapView{}, apperr.New(apperr.CodeInvalidInput, "the player moves by travelling")
	}
	if locationID != "" {
		if err := s.locationIn(ctx, worldID, locationID); err != nil {
			return MapView{}, err
		}
	}
	open, err := s.st.OpenScene(ctx, worldID)
	if err != nil {
		return MapView{}, codedStorageErr(err)
	}
	present, err := s.st.PresentIDs(ctx, open.ID)
	if err != nil {
		return MapView{}, codedStorageErr(err)
	}
	wasPresent := false
	for _, id := range present {
		wasPresent = wasPresent || id == characterID
	}
	switch {
	case open.LocationID != "" && locationID == open.LocationID:
		err = joinScene(ctx, s.st, worldID, open, characterID)
	case wasPresent && open.LocationID != "":
		if err = s.st.SetPresence(ctx, worldID, open.ID, characterID, false); err == nil {
			err = s.st.SetCharacterLocation(ctx, characterID, locationID)
		}
	default:
		err = s.st.SetCharacterLocation(ctx, characterID, locationID)
	}
	if err != nil {
		return MapView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}

func (s *MapService) refuseWhileBusy() error { return s.queue.clear() }

// locationIn checks a location exists in the world.
func (s *MapService) locationIn(ctx context.Context, worldID, id string) error {
	l, err := s.st.Location(ctx, id)
	if err != nil || l.WorldID != worldID {
		return apperr.New(apperr.CodeNotFound, "location not in world")
	}
	return nil
}

// SetGrow turns growing the map from lore on or off (app-wide).
func (s *MapService) SetGrow(ctx context.Context, worldID string, on bool) (MapView, error) {
	v := "0"
	if on {
		v = "1"
	}
	if err := s.st.SetSetting(ctx, mapGrowKey, v); err != nil {
		return MapView{}, codedStorageErr(err)
	}
	return s.View(ctx, worldID)
}
