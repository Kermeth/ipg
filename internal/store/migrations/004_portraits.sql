-- Migration 004 — give characters a face.
--
-- The portrait lives beside the character rather than in a table of its own: `characters`
-- already holds both the player and every NPC, split by `kind`, so one set of columns covers
-- the whole cast.
--
-- The bytes are stored, not a path. A campaign is a single file the player can copy to
-- another machine, and a portrait referenced by path would break the moment the image moved.
-- Images are normalised to a 256px JPEG before they get here (see internal/portrait), so a
-- row costs tens of kilobytes, not megabytes.
--
-- `portrait_version` exists for the frontend, which caches decoded portraits: it changes on
-- every write, so a cache key of id+version can never serve a stale face.
ALTER TABLE characters ADD COLUMN portrait         BLOB;
ALTER TABLE characters ADD COLUMN portrait_mime    TEXT NOT NULL DEFAULT '';
ALTER TABLE characters ADD COLUMN portrait_version INTEGER NOT NULL DEFAULT 0;
