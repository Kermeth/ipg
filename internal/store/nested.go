package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ipg/internal/world"
)

// ErrPlaceLoop means a place would end up inside itself.
var ErrPlaceLoop = errors.New("a place cannot lie inside itself")

// liftScale shrinks an inner map's layout when its places move up a level.
const liftScale = 0.4

// PlaceTree is which of a world's places holds which.
func PlaceTree(locs []Location) world.Tree {
	t := make(world.Tree, len(locs))
	for _, l := range locs {
		t[l.ID] = l.ParentID
	}
	return t
}

// SetParent moves a place, with everything inside it, onto another place's map (the world's own
// with parentID ""), at x, y there. Its ways stay.
func (s *Store) SetParent(ctx context.Context, id, parentID string, x, y float64) error {
	return s.Atomic(ctx, func(tx *Store) error {
		l, err := tx.Location(ctx, id)
		if err != nil {
			return err
		}
		if parentID != "" {
			locs, err := tx.Locations(ctx, l.WorldID)
			if err != nil {
				return err
			}
			tree := PlaceTree(locs)
			if _, ok := tree[parentID]; !ok {
				return ErrNotFound
			}
			if tree.Holds(id, parentID) {
				return ErrPlaceLoop
			}
		}
		return tx.affectOne(ctx, "moving location inside",
			`UPDATE locations SET parent_id = ?, x = ?, y = ?, updated_at = ? WHERE id = ?`,
			nullable(parentID), x, y, time.Now().Unix(), id)
	})
}

// DeleteLocation removes a location. Its connections go with it, characters there go
// offstage, and scenes that were there forget where they were. Places inside it move up onto
// the map it was on, gathered where it stood, and those with a way out to it get one to the
// place that map belongs to, or on the world's own map to its neighbours, so nothing inside is
// cut off.
func (s *Store) DeleteLocation(ctx context.Context, id string) error {
	return s.Atomic(ctx, func(tx *Store) error {
		gone, err := tx.Location(ctx, id)
		if err != nil {
			return err
		}
		if err := tx.liftContents(ctx, gone); err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `UPDATE scenes SET location_id = NULL WHERE location_id = ?`, id); err != nil {
			return fmt.Errorf("unlinking scenes: %w", err)
		}
		return tx.affectOne(ctx, "deleting location", `DELETE FROM locations WHERE id = ?`, id)
	})
}

// liftContents moves what is inside a place onto the map the place is on.
func (s *Store) liftContents(ctx context.Context, gone Location) error {
	locs, err := s.Locations(ctx, gone.WorldID)
	if err != nil {
		return err
	}
	var inside []Location
	var cx, cy float64
	for _, l := range locs {
		if l.ParentID == gone.ID {
			inside = append(inside, l)
			cx, cy = cx+l.X, cy+l.Y
		}
	}
	if len(inside) == 0 {
		return nil
	}
	cx, cy = cx/float64(len(inside)), cy/float64(len(inside))
	conns, err := s.Connections(ctx, gone.WorldID)
	if err != nil {
		return err
	}
	for _, l := range inside {
		// Their arrangement is kept, drawn smaller: it was a whole map and is now a corner of one.
		if err := s.SetParent(ctx, l.ID, gone.ParentID, gone.X+(l.X-cx)*liftScale, gone.Y+(l.Y-cy)*liftScale); err != nil {
			return err
		}
		out, had := WayBetween(conns, l.ID, gone.ID)
		if _, already := WayBetween(conns, l.ID, gone.ParentID); had && !already && gone.ParentID != "" {
			if err := s.Connect(ctx, gone.WorldID, l.ID, gone.ParentID, out); err != nil {
				return err
			}
		}
	}
	if gone.ParentID == "" {
		return s.bridge(ctx, gone, inside, conns)
	}
	return nil
}

// bridge joins what a place on the world's own map held as the place itself did: the room nearest
// its way out takes its place, with a way to each of its neighbours and each other room that led
// out.
func (s *Store) bridge(ctx context.Context, gone Location, inside []Location, conns []Connection) error {
	door, out := "", 0
	for _, l := range inside {
		if m, ok := WayBetween(conns, l.ID, gone.ID); ok && (door == "" || m < out) {
			door, out = l.ID, m
		}
	}
	if door == "" {
		return nil
	}
	for _, c := range conns {
		other := c.A
		if c.A == gone.ID {
			other = c.B
		} else if c.B != gone.ID {
			continue
		}
		if other == door {
			continue
		}
		if had, ok := WayBetween(conns, door, other); ok && had <= out+c.Minutes {
			continue
		}
		if err := s.Connect(ctx, gone.WorldID, door, other, out+c.Minutes); err != nil {
			return err
		}
	}
	return nil
}

// WayBetween reports how long the direct way between two places takes, if there is one.
func WayBetween(conns []Connection, a, b string) (int, bool) {
	for _, c := range conns {
		if c.A == a && c.B == b || c.A == b && c.B == a {
			return c.Minutes, true
		}
	}
	return 0, false
}
