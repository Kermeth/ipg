-- Migration 002: characters, scenes, who is present, and the transcript.

-- Every message in a world takes the next index. Rolls derive from (seed, idx, ordinal), so the
-- counter never rewinds: a deleted message leaves a gap rather than freeing its number.
ALTER TABLE worlds ADD COLUMN message_counter INTEGER NOT NULL DEFAULT 0;

-- A character is a SillyTavern card living in one world. The player is a character too
-- (is_player), so the same fields describe them to the model.
CREATE TABLE characters (
    id                  TEXT PRIMARY KEY,
    world_id            TEXT NOT NULL REFERENCES worlds(id) ON DELETE CASCADE,
    name                TEXT NOT NULL,
    description         TEXT NOT NULL DEFAULT '',
    personality         TEXT NOT NULL DEFAULT '',
    scenario            TEXT NOT NULL DEFAULT '',
    first_mes           TEXT NOT NULL DEFAULT '',
    alternate_greetings TEXT NOT NULL DEFAULT '[]', -- JSON array of strings
    mes_example         TEXT NOT NULL DEFAULT '',
    -- Quarantined card fields: used only when honour_card_prompts is set (see internal/cards).
    system_prompt       TEXT NOT NULL DEFAULT '',
    post_history        TEXT NOT NULL DEFAULT '',
    honour_card_prompts INTEGER NOT NULL DEFAULT 0,
    -- The card's embedded lorebook, raw, kept for a reviewed import. Never prompted directly.
    character_book      TEXT NOT NULL DEFAULT '',
    is_player           INTEGER NOT NULL DEFAULT 0,
    portrait            BLOB,
    portrait_mime       TEXT NOT NULL DEFAULT '',
    portrait_version    INTEGER NOT NULL DEFAULT 0,
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL
);
CREATE INDEX idx_characters_world ON characters(world_id);
-- One player per world.
CREATE UNIQUE INDEX idx_characters_one_player ON characters(world_id) WHERE is_player = 1;

-- A scene is a stretch of play at one place with a set of people present. location_id gains
-- meaning with the map; until then every scene is "here".
CREATE TABLE scenes (
    id          TEXT PRIMARY KEY,
    world_id    TEXT NOT NULL REFERENCES worlds(id) ON DELETE CASCADE,
    location_id TEXT,
    started_at  INTEGER NOT NULL,
    ended_at    INTEGER
);
-- One open scene per world.
CREATE UNIQUE INDEX idx_scenes_one_open ON scenes(world_id) WHERE ended_at IS NULL;

-- Who was in a scene, and over which messages. A presence with left_idx NULL is current.
-- This is what memory will derive witnesses from, so it is history, never overwritten.
CREATE TABLE scene_presence (
    scene_id     TEXT NOT NULL REFERENCES scenes(id) ON DELETE CASCADE,
    character_id TEXT NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    joined_idx   INTEGER NOT NULL,
    left_idx     INTEGER,
    PRIMARY KEY (scene_id, character_id, joined_idx)
);

-- The transcript. A message holds every swipe; content mirrors the active one so readers that
-- want the text never parse JSON.
CREATE TABLE messages (
    id           TEXT PRIMARY KEY,
    world_id     TEXT NOT NULL REFERENCES worlds(id) ON DELETE CASCADE,
    scene_id     TEXT NOT NULL REFERENCES scenes(id) ON DELETE CASCADE,
    idx          INTEGER NOT NULL,
    role         TEXT NOT NULL,            -- player | character | narrator | system
    speaker_id   TEXT,                     -- a character id; NULL for narrator and system
    speaker_name TEXT NOT NULL DEFAULT '', -- kept: a transcript outlives renames and deletions
    content      TEXT NOT NULL,
    swipes       TEXT NOT NULL DEFAULT '[]',
    active_swipe INTEGER NOT NULL DEFAULT 0,
    hidden       INTEGER NOT NULL DEFAULT 0,
    created_at   INTEGER NOT NULL
);
CREATE UNIQUE INDEX idx_messages_world_idx ON messages(world_id, idx);
CREATE INDEX idx_messages_scene ON messages(scene_id, idx);
