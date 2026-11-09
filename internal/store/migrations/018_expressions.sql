-- Migration 018: portraits per expression, and the mood each message was written in.
-- character_expressions holds one image per (character, label); label is an expression name
-- such as SillyTavern's ("joy", "anger"), lower case. version is bumped on every write so the
-- frontend's cache, keyed by it, never serves a replaced image.
-- messages.mood is the speaker's tracked mood once the tracker pass had read that message
-- ('' when no pass recorded it), so an old message keeps the face it was said with.
CREATE TABLE character_expressions (
    character_id TEXT NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    label        TEXT NOT NULL,
    image        BLOB NOT NULL,
    mime         TEXT NOT NULL,
    version      INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (character_id, label)
);
ALTER TABLE messages ADD COLUMN mood TEXT NOT NULL DEFAULT '';
