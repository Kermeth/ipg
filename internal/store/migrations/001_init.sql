-- Migration 001: settings and worlds.
--
-- Connection PRAGMAs live in store.go, not here: they cannot run inside the transaction
-- each migration is applied in. Later milestones add their tables as new migrations; never
-- edit this file once a database has run it.

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- A world is the container for a map, a cast, a lorebook, a preset and its memory.
CREATE TABLE worlds (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    -- With a message index and a roll ordinal this determines every roll in the world, so a
    -- world replays identically and no generator state is ever persisted.
    seed        INTEGER NOT NULL,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);
