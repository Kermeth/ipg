-- Migration 005: trackers. The app owns this state; the model only reports what changed.

-- What a character wears, carries and feels, and how they regard the player. One row per
-- character, created on first write.
CREATE TABLE character_state (
    character_id TEXT PRIMARY KEY REFERENCES characters(id) ON DELETE CASCADE,
    outfit       TEXT NOT NULL DEFAULT '',
    inventory    TEXT NOT NULL DEFAULT '[]', -- JSON array of strings
    mood         TEXT NOT NULL DEFAULT '',
    relation     TEXT NOT NULL DEFAULT '',
    closeness    INTEGER NOT NULL DEFAULT 0, -- -10 .. 10, toward the player
    updated_at   INTEGER NOT NULL
);

-- The last message index the tracker pass has read. Messages after it are unread.
ALTER TABLE worlds ADD COLUMN tracked_idx INTEGER NOT NULL DEFAULT -1;

-- One row per tracker pass: what it applied and what it overwrote, so the latest can be
-- undone when the reply it read is regenerated, swiped, edited or deleted. message_id is the
-- last message read; it has no foreign key because the row must outlive that message long
-- enough to be undone.
CREATE TABLE tracker_updates (
    id         TEXT PRIMARY KEY,
    world_id   TEXT NOT NULL REFERENCES worlds(id) ON DELETE CASCADE,
    message_id TEXT NOT NULL,
    delta      TEXT NOT NULL, -- JSON prompt.TrackerDelta, as applied
    before     TEXT NOT NULL, -- JSON snapshot to restore
    created_at INTEGER NOT NULL
);
CREATE INDEX idx_tracker_updates_world ON tracker_updates(world_id, created_at);
