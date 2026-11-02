-- Migration 009: the map grows from the lorebooks as the story reaches their places.

-- What the background pass learned about an entry as a place. place is '' until read, then
-- 'yes' or 'no'; editing the content resets it. near is JSON [{name, minutes}].
ALTER TABLE lore_entries ADD COLUMN place TEXT NOT NULL DEFAULT '';
ALTER TABLE lore_entries ADD COLUMN place_name TEXT NOT NULL DEFAULT '';
ALTER TABLE lore_entries ADD COLUMN place_dir TEXT NOT NULL DEFAULT '';
ALTER TABLE lore_entries ADD COLUMN place_near TEXT NOT NULL DEFAULT '[]';
-- '' (not on the map), 'added', or 'removed' (the user deleted it: never add it again).
ALTER TABLE lore_entries ADD COLUMN map_state TEXT NOT NULL DEFAULT '';

-- A location made from a lore entry, and the message that brought it onto the map (empty for
-- places made by hand). Regenerating that message removes the place again.
ALTER TABLE locations ADD COLUMN lore_entry_id TEXT NOT NULL DEFAULT '';
ALTER TABLE locations ADD COLUMN origin_msg TEXT NOT NULL DEFAULT '';
