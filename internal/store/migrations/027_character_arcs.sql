-- Character arcs: how characters grow on top of their cards, which are never written to.
--
-- One arc pass per ended scene reads the scene's events and may write, per character, a
-- lasting change, a reflection (an event of origin 'reflection'), opinions of others, an
-- earned knack or scar, and a current want. Its row marks the scene done. Deleting a pass
-- (its scene's memory changed) deletes everything it wrote and, through replaced_by, brings
-- back what it replaced.
CREATE TABLE arc_passes (
    id         TEXT PRIMARY KEY,
    world_id   TEXT NOT NULL REFERENCES worlds(id) ON DELETE CASCADE,
    scene_id   TEXT NOT NULL REFERENCES scenes(id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    UNIQUE (world_id, scene_id)
);

-- The rolls a pass read in its scene, per character: the tally knacks are earned from.
CREATE TABLE arc_rolls (
    pass_id      TEXT NOT NULL REFERENCES arc_passes(id) ON DELETE CASCADE,
    character_id TEXT NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    action       TEXT NOT NULL,
    band         TEXT NOT NULL
);
CREATE INDEX arc_rolls_character ON arc_rolls(character_id);

-- Arc rows: kind change | opinion | knack | scar | want. An opinion is of about_id, with a
-- closeness like a bond's. pass_id NULL is the user's own (written or edited by hand), which
-- nothing replaces or deletes. status is live, or for the player's earned tags offered (until
-- the user accepts) or declined (kept so the same tag is not offered again).
CREATE TABLE character_arc (
    id           TEXT PRIMARY KEY,
    world_id     TEXT NOT NULL REFERENCES worlds(id) ON DELETE CASCADE,
    character_id TEXT NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL,
    text         TEXT NOT NULL,
    about_id     TEXT REFERENCES characters(id) ON DELETE CASCADE,
    closeness    INTEGER NOT NULL DEFAULT 0,
    note         TEXT NOT NULL DEFAULT '',
    pass_id      TEXT REFERENCES arc_passes(id) ON DELETE CASCADE,
    replaced_by  TEXT REFERENCES arc_passes(id) ON DELETE SET NULL,
    status       TEXT NOT NULL DEFAULT 'live',
    pinned       INTEGER NOT NULL DEFAULT 0,
    created_at   INTEGER NOT NULL
);
CREATE INDEX character_arc_world ON character_arc(world_id, character_id);

-- The events an arc row was drawn from.
CREATE TABLE arc_causes (
    arc_id   TEXT NOT NULL REFERENCES character_arc(id) ON DELETE CASCADE,
    event_id TEXT NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    PRIMARY KEY (arc_id, event_id)
);

-- The pass a reflection was written by; NULL for every other event, and for a reflection the
-- user edited (it is theirs then).
ALTER TABLE events ADD COLUMN arc_pass TEXT REFERENCES arc_passes(id) ON DELETE SET NULL;
