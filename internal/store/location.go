package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Location is a place on a world's map.
type Location struct {
	ID      string `json:"id"`
	WorldID string `json:"worldId"`
	// ParentID is the place whose map this one is drawn on, or "" for the world's own.
	ParentID    string  `json:"parentId"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
	// LoreEntryID links a place made from a lore entry; OriginMsg is the message that brought
	// it onto the map (both empty for places made by hand).
	LoreEntryID string `json:"loreEntryId"`
	OriginMsg   string `json:"originMsg"`
	// Spots are the named parts of the place ("bar", "hearth"), in the order they were found.
	Spots []string `json:"spots"`
	// HasBackdrop says the place has a picture for the stage; BackdropVersion is bumped on
	// every write, and the screen caches the picture by it.
	HasBackdrop bool `json:"hasBackdrop"`
	// Indoors says the place is under a roof, lit by lamps at night on the stage.
	Indoors         bool  `json:"indoors"`
	BackdropVersion int   `json:"backdropVersion"`
	CreatedAt       int64 `json:"createdAt"`
	UpdatedAt       int64 `json:"updatedAt"`
}

// Connection is an undirected way between two locations, stored with A < B.
type Connection struct {
	A       string `json:"a"`
	B       string `json:"b"`
	Minutes int    `json:"minutes"`
}

const locationColumns = `id, world_id, parent_id, name, description, x, y, lore_entry_id, origin_msg, spots, created_at, updated_at`

// locationSelect is what a location is read with: its columns, and whether it has a backdrop
// (the picture itself is read only when asked for).
const locationSelect = locationColumns + `, backdrop IS NOT NULL, backdrop_version, indoors`

func scanLocation(row interface{ Scan(...any) error }) (Location, error) {
	var l Location
	var spots string
	var parent sql.NullString
	err := row.Scan(&l.ID, &l.WorldID, &parent, &l.Name, &l.Description, &l.X, &l.Y, &l.LoreEntryID, &l.OriginMsg, &spots, &l.CreatedAt, &l.UpdatedAt, &l.HasBackdrop, &l.BackdropVersion, &l.Indoors)
	l.ParentID = parent.String
	if json.Unmarshal([]byte(spots), &l.Spots) != nil || l.Spots == nil {
		l.Spots = []string{}
	}
	return l, err
}

// SetSpots replaces a place's named parts.
func (s *Store) SetSpots(ctx context.Context, id string, spots []string) error {
	if spots == nil {
		spots = []string{}
	}
	b, _ := json.Marshal(spots)
	return s.affectOne(ctx, "setting spots", `UPDATE locations SET spots = ?, updated_at = ? WHERE id = ?`,
		string(b), time.Now().Unix(), id)
}

// SetIndoors says whether a place is under a roof.
func (s *Store) SetIndoors(ctx context.Context, id string, indoors bool) error {
	return s.affectOne(ctx, "setting indoors", `UPDATE locations SET indoors = ?, updated_at = ? WHERE id = ?`,
		indoors, time.Now().Unix(), id)
}

// CreateLocation adds a place to a world's map.
func (s *Store) CreateLocation(ctx context.Context, worldID, name, description string, x, y float64) (Location, error) {
	return s.CreateLocationFrom(ctx, worldID, name, description, x, y, "", "")
}

// CreateLocationFrom adds a place made from a lore entry, remembering the entry and the message
// that brought it onto the map.
func (s *Store) CreateLocationFrom(ctx context.Context, worldID, name, description string, x, y float64, loreEntryID, originMsg string) (Location, error) {
	return s.CreateLocationIn(ctx, worldID, "", name, description, x, y, loreEntryID, originMsg)
}

// CreateLocationIn adds a place to the map of another place of the world, or to the world's own
// with parentID "".
func (s *Store) CreateLocationIn(ctx context.Context, worldID, parentID, name, description string, x, y float64, loreEntryID, originMsg string) (Location, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Location{}, fmt.Errorf("location name is empty")
	}
	if parentID != "" {
		if p, err := s.Location(ctx, parentID); err != nil {
			return Location{}, err
		} else if p.WorldID != worldID {
			return Location{}, ErrNotFound
		}
	}
	id, err := newID(prefixLocation)
	if err != nil {
		return Location{}, err
	}
	now := time.Now().Unix()
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO locations (`+locationColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '[]', ?, ?)`,
		id, worldID, nullable(parentID), name, strings.TrimSpace(description), x, y, loreEntryID, originMsg, now, now); err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return Location{}, ErrNotFound
		}
		return Location{}, fmt.Errorf("creating location: %w", err)
	}
	return s.Location(ctx, id)
}

// Location reads one location, or ErrNotFound.
func (s *Store) Location(ctx context.Context, id string) (Location, error) {
	l, err := scanLocation(s.db.QueryRowContext(ctx, `SELECT `+locationSelect+` FROM locations WHERE id = ?`, id))
	if isNoRows(err) {
		return Location{}, ErrNotFound
	}
	if err != nil {
		return Location{}, fmt.Errorf("reading location: %w", err)
	}
	return l, nil
}

// Locations lists a world's places by name.
func (s *Store) Locations(ctx context.Context, worldID string) ([]Location, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+locationSelect+` FROM locations WHERE world_id = ? ORDER BY name COLLATE NOCASE`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing locations: %w", err)
	}
	defer rows.Close()
	out := []Location{}
	for rows.Next() {
		l, err := scanLocation(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning location: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// UpdateLocation renames a location or rewrites its description.
func (s *Store) UpdateLocation(ctx context.Context, id, name, description string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("location name is empty")
	}
	return s.affectOne(ctx, "updating location",
		`UPDATE locations SET name = ?, description = ?, updated_at = ? WHERE id = ?`,
		name, strings.TrimSpace(description), time.Now().Unix(), id)
}

// MoveLocation changes where the map draws a location.
func (s *Store) MoveLocation(ctx context.Context, id string, x, y float64) error {
	return s.affectOne(ctx, "moving location", `UPDATE locations SET x = ?, y = ? WHERE id = ?`, x, y, id)
}

// LocationPoint is where the map draws one location.
type LocationPoint struct {
	ID string  `json:"id"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
}

// MoveLocations moves several of a world's locations at once, all or none. Ids from another
// world, or gone, are skipped.
func (s *Store) MoveLocations(ctx context.Context, worldID string, points []LocationPoint) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, p := range points {
		if _, err := tx.ExecContext(ctx, `UPDATE locations SET x = ?, y = ? WHERE id = ? AND world_id = ?`,
			p.X, p.Y, p.ID, worldID); err != nil {
			return fmt.Errorf("moving locations: %w", err)
		}
	}
	return tx.Commit()
}

// Connect joins two locations of one world, or changes how long the way takes.
func (s *Store) Connect(ctx context.Context, worldID, a, b string, minutes int) error {
	if a == b {
		return fmt.Errorf("a location cannot connect to itself")
	}
	if a > b {
		a, b = b, a
	}
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM locations WHERE world_id = ? AND id IN (?, ?)`, worldID, a, b).Scan(&n); err != nil {
		return err
	}
	if n != 2 {
		return ErrNotFound
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO connections (world_id, a, b, minutes) VALUES (?, ?, ?, ?)
		 ON CONFLICT (a, b) DO UPDATE SET minutes = excluded.minutes`,
		worldID, a, b, max(minutes, 0))
	if err != nil {
		return fmt.Errorf("connecting locations: %w", err)
	}
	return nil
}

// Disconnect removes the way between two locations.
func (s *Store) Disconnect(ctx context.Context, a, b string) error {
	if a > b {
		a, b = b, a
	}
	return s.affectOne(ctx, "disconnecting locations", `DELETE FROM connections WHERE a = ? AND b = ?`, a, b)
}

// Connections lists a world's ways.
func (s *Store) Connections(ctx context.Context, worldID string) ([]Connection, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT a, b, minutes FROM connections WHERE world_id = ? ORDER BY a, b`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing connections: %w", err)
	}
	defer rows.Close()
	out := []Connection{}
	for rows.Next() {
		var c Connection
		if err := rows.Scan(&c.A, &c.B, &c.Minutes); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SetCharacterLocation puts a character at a location, or offstage with "".
func (s *Store) SetCharacterLocation(ctx context.Context, characterID, locationID string) error {
	return s.affectOne(ctx, "placing character",
		`UPDATE characters SET location_id = ? WHERE id = ?`, nullable(locationID), characterID)
}

// affectOne runs a write that must touch exactly one row, mapping zero rows to ErrNotFound.
func (s *Store) affectOne(ctx context.Context, what, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// LinkLocationLore ties a place made by hand to the lore entry about it.
func (s *Store) LinkLocationLore(ctx context.Context, locationID, loreEntryID string) error {
	return s.affectOne(ctx, "linking location", `UPDATE locations SET lore_entry_id = ? WHERE id = ?`, loreEntryID, locationID)
}

// LocationsFrom lists the places a message brought onto the map.
func (s *Store) LocationsFrom(ctx context.Context, worldID, messageID string) ([]Location, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+locationSelect+` FROM locations WHERE world_id = ? AND origin_msg = ?`, worldID, messageID)
	if err != nil {
		return nil, fmt.Errorf("listing locations from message: %w", err)
	}
	defer rows.Close()
	out := []Location{}
	for rows.Next() {
		l, err := scanLocation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// SetBackdrop stores a place's backdrop and returns its new version.
func (s *Store) SetBackdrop(ctx context.Context, locationID, mime string, data []byte) (int, error) {
	if len(data) == 0 {
		return 0, fmt.Errorf("backdrop is empty")
	}
	return s.writeBackdrop(ctx, locationID, mime, data)
}

// ClearBackdrop removes a place's backdrop, still bumping the version so caches drop it.
func (s *Store) ClearBackdrop(ctx context.Context, locationID string) error {
	_, err := s.writeBackdrop(ctx, locationID, "", nil)
	return err
}

func (s *Store) writeBackdrop(ctx context.Context, locationID, mime string, data []byte) (int, error) {
	var blob any
	if data != nil {
		blob = data
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE locations SET backdrop = ?, backdrop_mime = ?, backdrop_version = backdrop_version + 1
		 WHERE id = ?`, blob, mime, locationID)
	if err != nil {
		return 0, fmt.Errorf("storing backdrop: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, ErrNotFound
	}
	var version int
	if err := s.db.QueryRowContext(ctx,
		`SELECT backdrop_version FROM locations WHERE id = ?`, locationID).Scan(&version); err != nil {
		return 0, fmt.Errorf("reading backdrop version: %w", err)
	}
	return version, nil
}

// Backdrop returns a place's backdrop, or empty values when it has none.
func (s *Store) Backdrop(ctx context.Context, locationID string) (string, []byte, error) {
	var mime string
	var data []byte
	err := s.db.QueryRowContext(ctx,
		`SELECT backdrop_mime, backdrop FROM locations WHERE id = ?`, locationID).Scan(&mime, &data)
	if isNoRows(err) {
		return "", nil, ErrNotFound
	}
	if err != nil {
		return "", nil, fmt.Errorf("reading backdrop: %w", err)
	}
	return mime, data, nil
}
