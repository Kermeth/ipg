-- Migration 004: the map (locations, connections, where each character is) and the clock.

-- A location is a place on the world's map. x and y are only where the map screen draws it.
CREATE TABLE locations (
    id          TEXT PRIMARY KEY,
    world_id    TEXT NOT NULL REFERENCES worlds(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    x           REAL NOT NULL DEFAULT 0,
    y           REAL NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);
CREATE INDEX idx_locations_world ON locations(world_id);

-- An undirected way between two locations, stored once with a < b. minutes is how long the
-- journey takes in story time.
CREATE TABLE connections (
    world_id TEXT NOT NULL REFERENCES worlds(id) ON DELETE CASCADE,
    a        TEXT NOT NULL REFERENCES locations(id) ON DELETE CASCADE,
    b        TEXT NOT NULL REFERENCES locations(id) ON DELETE CASCADE,
    minutes  INTEGER NOT NULL DEFAULT 10,
    PRIMARY KEY (a, b),
    CHECK (a < b)
);
CREATE INDEX idx_connections_world ON connections(world_id);

-- Where a character is. NULL is "offstage": somewhere the map does not say.
ALTER TABLE characters ADD COLUMN location_id TEXT REFERENCES locations(id) ON DELETE SET NULL;

-- Story time, in minutes since 00:00 on day 1. A new world starts at 08:00.
ALTER TABLE worlds ADD COLUMN clock INTEGER NOT NULL DEFAULT 480;
-- Optional calendar date of day 1 (YYYY-MM-DD). Empty means days are only numbered.
ALTER TABLE worlds ADD COLUMN calendar_start TEXT NOT NULL DEFAULT '';

-- The story time a message was written at, for memory to date events by. NULL for messages
-- written before the clock existed.
ALTER TABLE messages ADD COLUMN clock INTEGER;
