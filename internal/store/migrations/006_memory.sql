-- Migration 006: memory. Events extracted from windows of chat, who witnessed each, keyword
-- search over them, their embeddings, and the people and places the story mentioned without a
-- card or a map entry.

-- The last message index extraction has read. Messages after it are unread.
ALTER TABLE worlds ADD COLUMN extracted_idx INTEGER NOT NULL DEFAULT -1;

-- A stretch of messages (within one scene) that was extracted together. A message edited,
-- swiped or deleted inside it marks the window dirty, and its events are extracted again.
CREATE TABLE memory_windows (
    id         TEXT PRIMARY KEY,
    world_id   TEXT NOT NULL REFERENCES worlds(id) ON DELETE CASCADE,
    scene_id   TEXT NOT NULL,
    from_idx   INTEGER NOT NULL,
    to_idx     INTEGER NOT NULL,
    dirty      INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL
);
CREATE INDEX idx_memory_windows_world ON memory_windows(world_id, from_idx);

-- An event: one thing that happened, in a sentence or two. window_id is NULL for events
-- written by hand (origin 'manual') or by the meanwhile pass (origin 'meanwhile').
CREATE TABLE events (
    id          TEXT PRIMARY KEY,
    world_id    TEXT NOT NULL REFERENCES worlds(id) ON DELETE CASCADE,
    window_id   TEXT REFERENCES memory_windows(id) ON DELETE CASCADE,
    scene_id    TEXT NOT NULL DEFAULT '',
    location_id TEXT NOT NULL DEFAULT '',
    from_idx    INTEGER NOT NULL,
    to_idx      INTEGER NOT NULL,
    clock       INTEGER NOT NULL DEFAULT -1, -- story time of the window's last message
    kind        TEXT NOT NULL DEFAULT 'other',
    importance  INTEGER NOT NULL DEFAULT 5,  -- 1 .. 10
    text        TEXT NOT NULL,
    characters  TEXT NOT NULL DEFAULT '[]',  -- JSON: names involved, carded or not
    keywords    TEXT NOT NULL DEFAULT '[]',  -- JSON
    persist     INTEGER NOT NULL DEFAULT 0,  -- stays relevant long-term
    pinned      INTEGER NOT NULL DEFAULT 0,  -- always recalled by its witnesses
    origin      TEXT NOT NULL DEFAULT 'chat',
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);
CREATE INDEX idx_events_world ON events(world_id, to_idx);
CREATE INDEX idx_events_window ON events(window_id);

-- Who perceived an event. A character recalls only events they witnessed.
CREATE TABLE event_witnesses (
    event_id     TEXT NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    character_id TEXT NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    PRIMARY KEY (event_id, character_id)
);
CREATE INDEX idx_event_witnesses_character ON event_witnesses(character_id);

-- Keyword search over events. Rows are written by the store alongside each event; the
-- trigger keeps deletions (including cascades from a window or a world) in step.
CREATE VIRTUAL TABLE events_fts USING fts5(
    event_id UNINDEXED,
    text,
    keywords,
    tokenize = 'unicode61 remove_diacritics 2'
);
CREATE TRIGGER events_fts_delete AFTER DELETE ON events BEGIN
    DELETE FROM events_fts WHERE event_id = old.id;
END;

-- One embedding per event, for the model that made it. A different model means "missing".
CREATE TABLE event_vectors (
    event_id TEXT PRIMARY KEY REFERENCES events(id) ON DELETE CASCADE,
    model    TEXT NOT NULL,
    dims     INTEGER NOT NULL,
    vec      BLOB NOT NULL -- little-endian float32
);

-- People and places the story mentioned that are not in the cast or on the map.
CREATE TABLE memory_suggestions (
    id         TEXT PRIMARY KEY,
    world_id   TEXT NOT NULL REFERENCES worlds(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL,           -- person | place
    name       TEXT NOT NULL,
    note       TEXT NOT NULL DEFAULT '',
    message_id TEXT NOT NULL DEFAULT '', -- the last message of the window that mentioned them
    status     TEXT NOT NULL DEFAULT 'open', -- open | dismissed | added
    created_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX idx_memory_suggestions_name ON memory_suggestions(world_id, kind, lower(name));
