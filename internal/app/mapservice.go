package app

import (
	"context"

	"ipg/internal/apperr"
	"ipg/internal/store"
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
	return v, nil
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

// DeleteLocation removes a place. Whoever was there goes offstage.
func (s *MapService) DeleteLocation(ctx context.Context, worldID, id string) (MapView, error) {
	if err := s.refuseWhileBusy(); err != nil {
		return MapView{}, err
	}
	if err := s.locationIn(ctx, worldID, id); err != nil {
		return MapView{}, err
	}
	if err := s.st.DeleteLocation(ctx, id); err != nil {
		return MapView{}, codedStorageErr(err)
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

func (s *MapService) refuseWhileBusy() error {
	if s.queue.q.Busy() {
		return apperr.New(apperr.CodeBusy, "a generation is running")
	}
	return nil
}

// locationIn checks a location exists in the world.
func (s *MapService) locationIn(ctx context.Context, worldID, id string) error {
	l, err := s.st.Location(ctx, id)
	if err != nil || l.WorldID != worldID {
		return apperr.New(apperr.CodeNotFound, "location not in world")
	}
	return nil
}
