-- A picture of each place, drawn behind the stage while a scene is there. The version is bumped
-- on every write, so the screen's cache never serves a replaced picture.
ALTER TABLE locations ADD COLUMN backdrop BLOB;
ALTER TABLE locations ADD COLUMN backdrop_mime TEXT NOT NULL DEFAULT '';
ALTER TABLE locations ADD COLUMN backdrop_version INTEGER NOT NULL DEFAULT 0;
