-- Migration 017: relationships a character has before the story begins (a sister, an old
-- rival, the player's maid), as a JSON list of {"with": name or "{{user}}", "bond": text,
-- "closeness": -5..5}. Names, not ids, so a bond can point at someone not imported yet.
ALTER TABLE characters ADD COLUMN bonds TEXT NOT NULL DEFAULT '[]';
