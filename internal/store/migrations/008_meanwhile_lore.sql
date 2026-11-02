-- Migration 008: the meanwhile pass and lorebooks.

-- The scene the meanwhile pass last ran for, and the story time it ran at. A scene change
-- makes the open scene differ, which is what schedules the next pass.
ALTER TABLE worlds ADD COLUMN meanwhile_scene TEXT NOT NULL DEFAULT '';
ALTER TABLE worlds ADD COLUMN meanwhile_clock INTEGER NOT NULL DEFAULT -1;

-- A lorebook (SillyTavern World Info): entries that enter the prompt when the story mentions
-- them. Books belong to a world.
CREATE TABLE lorebooks (
    id         TEXT PRIMARY KEY,
    world_id   TEXT NOT NULL REFERENCES worlds(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    enabled    INTEGER NOT NULL DEFAULT 1,
    scan_depth INTEGER NOT NULL DEFAULT 4,   -- how many latest messages are scanned for keys
    budget     INTEGER NOT NULL DEFAULT 600, -- tokens this book may add to one prompt
    threshold  REAL NOT NULL DEFAULT 0.6,    -- similarity that activates a semantic entry
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX idx_lorebooks_world ON lorebooks(world_id);

CREATE TABLE lore_entries (
    id             TEXT PRIMARY KEY,
    lorebook_id    TEXT NOT NULL REFERENCES lorebooks(id) ON DELETE CASCADE,
    title          TEXT NOT NULL DEFAULT '',
    keys           TEXT NOT NULL DEFAULT '[]', -- JSON; "/regex/flags" keys are regular expressions
    secondary_keys TEXT NOT NULL DEFAULT '[]',
    logic          TEXT NOT NULL DEFAULT 'and_any', -- and_any | and_all | not_any | not_all
    content        TEXT NOT NULL,
    constant       INTEGER NOT NULL DEFAULT 0,  -- always in the prompt
    enabled        INTEGER NOT NULL DEFAULT 1,
    position       TEXT NOT NULL DEFAULT 'before', -- before | after (the world-info markers)
    sort_order     INTEGER NOT NULL DEFAULT 100,
    case_sensitive INTEGER NOT NULL DEFAULT 0,
    whole_words    INTEGER NOT NULL DEFAULT 1,
    semantic       INTEGER NOT NULL DEFAULT 0,  -- also activates by embedding similarity
    created_at     INTEGER NOT NULL,
    updated_at     INTEGER NOT NULL
);
CREATE INDEX idx_lore_entries_book ON lore_entries(lorebook_id, sort_order);

-- Embeddings of semantic entries, by model, as for events.
CREATE TABLE lore_vectors (
    entry_id TEXT PRIMARY KEY REFERENCES lore_entries(id) ON DELETE CASCADE,
    model    TEXT NOT NULL,
    vec      BLOB NOT NULL
);
