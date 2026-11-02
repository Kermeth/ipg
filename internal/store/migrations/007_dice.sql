-- Migration 007: dice. Characters get strengths and weaknesses (short free-text tags that add
-- or take one from a roll), and a roll the player has been asked to make waits as a row.

ALTER TABLE characters ADD COLUMN strengths  TEXT NOT NULL DEFAULT '[]'; -- JSON array of strings
ALTER TABLE characters ADD COLUMN weaknesses TEXT NOT NULL DEFAULT '[]';

-- At most one per world: the reply that asked for it stopped there. It survives a restart, and
-- nothing waits on it: the queue is free while the player decides.
CREATE TABLE pending_rolls (
    world_id   TEXT PRIMARY KEY REFERENCES worlds(id) ON DELETE CASCADE,
    message_id TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    speaker_id TEXT NOT NULL DEFAULT '', -- who was writing the reply ('' for the narrator)
    action     TEXT NOT NULL,
    difficulty TEXT NOT NULL,
    tags       TEXT NOT NULL DEFAULT '[]',
    created_at INTEGER NOT NULL
);
