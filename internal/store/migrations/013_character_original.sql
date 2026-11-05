-- Migration 013: the card text an import tidy replaced, as JSON, so the user can put it
-- back. Empty means the card was never tidied (or was restored).
ALTER TABLE characters ADD COLUMN original TEXT NOT NULL DEFAULT '';
