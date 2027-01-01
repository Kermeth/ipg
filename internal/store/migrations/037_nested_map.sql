-- Migration 037: a place can hold places. parent_id is the place whose map a location is drawn
-- on (NULL: the world's own map), and x, y are positions on that map. The way in and out is an
-- ordinary row of connections.
ALTER TABLE locations ADD COLUMN parent_id TEXT REFERENCES locations(id) ON DELETE SET NULL;
CREATE INDEX idx_locations_parent ON locations(parent_id);

-- The picture under a place's own map, as worlds.map_image is under the world's.
ALTER TABLE locations ADD COLUMN map_image BLOB;
ALTER TABLE locations ADD COLUMN map_image_mime TEXT NOT NULL DEFAULT '';
ALTER TABLE locations ADD COLUMN map_image_x REAL NOT NULL DEFAULT 0;
ALTER TABLE locations ADD COLUMN map_image_y REAL NOT NULL DEFAULT 0;
ALTER TABLE locations ADD COLUMN map_image_w REAL NOT NULL DEFAULT 0;
ALTER TABLE locations ADD COLUMN map_image_h REAL NOT NULL DEFAULT 0;
ALTER TABLE locations ADD COLUMN map_image_version INTEGER NOT NULL DEFAULT 0;

-- The place a lore place lies inside, as its entry says it ('' for none, or not read).
ALTER TABLE lore_entries ADD COLUMN place_inside TEXT NOT NULL DEFAULT '';
