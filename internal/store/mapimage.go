package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// MapImageInfo is where a world's map picture lies, in map units, without the picture.
// Version changes whenever the picture does, so caches know to drop theirs.
type MapImageInfo struct {
	Has     bool    `json:"has"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	Version int     `json:"version"`
}

// SetMapImage keeps a picture under a world's map, covering the rectangle x, y, w, h in map
// units, and returns the new version.
func (s *Store) SetMapImage(ctx context.Context, worldID, mime string, data []byte, x, y, w, h float64) (int, error) {
	if err := s.affectOne(ctx, "setting map image",
		`UPDATE worlds SET map_image = ?, map_image_mime = ?, map_image_x = ?, map_image_y = ?,
		     map_image_w = ?, map_image_h = ?, map_image_version = map_image_version + 1 WHERE id = ?`,
		data, mime, x, y, w, h, worldID); err != nil {
		return 0, err
	}
	info, err := s.MapImageInfo(ctx, worldID)
	return info.Version, err
}

// ClearMapImage takes the picture off a world's map, still bumping the version.
func (s *Store) ClearMapImage(ctx context.Context, worldID string) error {
	return s.affectOne(ctx, "clearing map image",
		`UPDATE worlds SET map_image = NULL, map_image_mime = '', map_image_version = map_image_version + 1 WHERE id = ?`,
		worldID)
}

// MapImageInfo reports whether a world's map has a picture and where it lies.
func (s *Store) MapImageInfo(ctx context.Context, worldID string) (MapImageInfo, error) {
	var i MapImageInfo
	err := s.db.QueryRowContext(ctx,
		`SELECT map_image IS NOT NULL, map_image_x, map_image_y, map_image_w, map_image_h, map_image_version
		 FROM worlds WHERE id = ?`, worldID).Scan(&i.Has, &i.X, &i.Y, &i.W, &i.H, &i.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return MapImageInfo{}, ErrNotFound
	}
	if err != nil {
		return MapImageInfo{}, fmt.Errorf("loading map image info: %w", err)
	}
	return i, nil
}

// MapImage returns a world's map picture, or empty values when it has none.
func (s *Store) MapImage(ctx context.Context, worldID string) (string, []byte, error) {
	var mime string
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT map_image_mime, map_image FROM worlds WHERE id = ?`, worldID).Scan(&mime, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil {
		return "", nil, fmt.Errorf("loading map image: %w", err)
	}
	return mime, data, nil
}
