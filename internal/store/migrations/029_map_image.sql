-- A picture drawn under the world's map (M15): the map picture a map was imported from, kept
-- with the rectangle it covers in map units so places stay on their marks.
ALTER TABLE worlds ADD COLUMN map_image BLOB;
ALTER TABLE worlds ADD COLUMN map_image_mime TEXT NOT NULL DEFAULT '';
ALTER TABLE worlds ADD COLUMN map_image_x REAL NOT NULL DEFAULT 0;
ALTER TABLE worlds ADD COLUMN map_image_y REAL NOT NULL DEFAULT 0;
ALTER TABLE worlds ADD COLUMN map_image_w REAL NOT NULL DEFAULT 0;
ALTER TABLE worlds ADD COLUMN map_image_h REAL NOT NULL DEFAULT 0;
ALTER TABLE worlds ADD COLUMN map_image_version INTEGER NOT NULL DEFAULT 0;
