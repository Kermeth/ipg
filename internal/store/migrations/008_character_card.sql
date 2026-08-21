-- The character card: eight authored fields describing who someone is.
--
-- Real columns rather than a JSON blob, following 003_drop_stats_json.sql. A blob would make
-- every field invisible to SQL and put the schema back inside a string.
--
-- They are deliberately NOT added to the Character struct that the rest of the app passes
-- around. UpdateCharacter is called with a partial struct literal from castservice.go, so a
-- card on Character would be silently blanked every time an NPC was saved from the existing
-- form; and a card on Character would drag every NPC's full text through NPCs() on every turn,
-- where nothing wants it. The card is read and written on its own, by character id.

ALTER TABLE characters ADD COLUMN appearance    TEXT NOT NULL DEFAULT '';
ALTER TABLE characters ADD COLUMN manner        TEXT NOT NULL DEFAULT '';
ALTER TABLE characters ADD COLUMN background    TEXT NOT NULL DEFAULT '';
ALTER TABLE characters ADD COLUMN beliefs       TEXT NOT NULL DEFAULT '';
ALTER TABLE characters ADD COLUMN fears         TEXT NOT NULL DEFAULT '';
ALTER TABLE characters ADD COLUMN relationships TEXT NOT NULL DEFAULT '';
ALTER TABLE characters ADD COLUMN secrets       TEXT NOT NULL DEFAULT '';
ALTER TABLE characters ADD COLUMN speech        TEXT NOT NULL DEFAULT '';
