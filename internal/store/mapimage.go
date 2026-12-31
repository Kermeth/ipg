package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Every map can have a picture: the world's own and that of any place with places inside. The
// functions here take the id of either, a world or a location, and mapOwner says which table
// it is in.
func mapOwner(id string) string {
	if strings.HasPrefix(id, prefixLocation) {
		return "locations"
	}
	return "worlds"
}

// MapImageInfo is where a map's picture lies, in map units, without the picture.
// Version changes whenever the picture does, so caches know to drop theirs.
type MapImageInfo struct {
	Has     bool    `json:"has"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	Version int     `json:"version"`
}

// SetMapImage keeps a picture under a map, covering the rectangle x, y, w, h in map
// units, and returns the new version.
func (s *Store) SetMapImage(ctx context.Context, id, mime string, data []byte, x, y, w, h float64) (int, error) {
	if err := s.affectOne(ctx, "setting map image",
		`UPDATE `+mapOwner(id)+` SET map_image = ?, map_image_mime = ?, map_image_x = ?, map_image_y = ?,
		     map_image_w = ?, map_image_h = ?, map_image_version = map_image_version + 1 WHERE id = ?`,
		data, mime, x, y, w, h, id); err != nil {
		return 0, err
	}
	info, err := s.MapImageInfo(ctx, id)
	return info.Version, err
}

// ClearMapImage takes the picture off a map, still bumping the version.
func (s *Store) ClearMapImage(ctx context.Context, id string) error {
	return s.affectOne(ctx, "clearing map image",
		`UPDATE `+mapOwner(id)+` SET map_image = NULL, map_image_mime = '', map_image_version = map_image_version + 1 WHERE id = ?`,
		id)
}

// MapImageInfo reports whether a map has a picture and where it lies.
func (s *Store) MapImageInfo(ctx context.Context, id string) (MapImageInfo, error) {
	var i MapImageInfo
	err := s.db.QueryRowContext(ctx,
		`SELECT map_image IS NOT NULL, map_image_x, map_image_y, map_image_w, map_image_h, map_image_version
		 FROM `+mapOwner(id)+` WHERE id = ?`, id).Scan(&i.Has, &i.X, &i.Y, &i.W, &i.H, &i.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return MapImageInfo{}, ErrNotFound
	}
	if err != nil {
		return MapImageInfo{}, fmt.Errorf("loading map image info: %w", err)
	}
	return i, nil
}

// MapImage returns a map's picture, or empty values when it has none.
func (s *Store) MapImage(ctx context.Context, id string) (string, []byte, error) {
	var mime string
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT map_image_mime, map_image FROM `+mapOwner(id)+` WHERE id = ?`, id).Scan(&mime, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil {
		return "", nil, fmt.Errorf("loading map image: %w", err)
	}
	return mime, data, nil
}

// PlaceMapImages lists the pictures under the maps of a world's places, by place id.
func (s *Store) PlaceMapImages(ctx context.Context, worldID string) (map[string]MapImageInfo, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, map_image_x, map_image_y, map_image_w, map_image_h, map_image_version
		 FROM locations WHERE world_id = ? AND map_image IS NOT NULL`, worldID)
	if err != nil {
		return nil, fmt.Errorf("listing map images: %w", err)
	}
	defer rows.Close()
	out := map[string]MapImageInfo{}
	for rows.Next() {
		var pid string
		i := MapImageInfo{Has: true}
		if err := rows.Scan(&pid, &i.X, &i.Y, &i.W, &i.H, &i.Version); err != nil {
			return nil, err
		}
		out[pid] = i
	}
	return out, rows.Err()
}
