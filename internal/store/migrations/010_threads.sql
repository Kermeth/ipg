-- Migration 010: open threads. Story hooks the player knows about (rumours, promises,
-- mysteries, threats), kept by the app so they are not lost when the history scrolls away.

-- status: 'seed' (a rumour the off-screen world planted that has not reached the player yet),
-- 'open', 'resolved' or 'faded'. origin: 'story' (the tracker pass), 'hand' or 'seed'. The
-- indexes are message indexes (-1 for none): touched_idx orders threads by how recently the
-- story moved them.
CREATE TABLE threads (
    id          TEXT PRIMARY KEY,
    world_id    TEXT NOT NULL REFERENCES worlds(id) ON DELETE CASCADE,
    text        TEXT NOT NULL,
    note        TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'open',
    origin      TEXT NOT NULL DEFAULT 'story',
    location_id TEXT REFERENCES locations(id) ON DELETE SET NULL,
    opened_idx  INTEGER NOT NULL DEFAULT -1,
    touched_idx INTEGER NOT NULL DEFAULT -1,
    closed_idx  INTEGER NOT NULL DEFAULT -1,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);
CREATE INDEX idx_threads_world ON threads(world_id, status, touched_idx);
