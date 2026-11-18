-- Characters from lorebooks: a background pass reads each entry once and says whether it
-- describes one person who could walk into a scene. person is '' until read, then 'yes' or
-- 'no', or 'dismissed' (the user does not want them offered); editing the content resets it,
-- unless dismissed. person_place is where the entry says they are found, as it words it.
ALTER TABLE lore_entries ADD COLUMN person TEXT NOT NULL DEFAULT '';
ALTER TABLE lore_entries ADD COLUMN person_name TEXT NOT NULL DEFAULT '';
ALTER TABLE lore_entries ADD COLUMN person_place TEXT NOT NULL DEFAULT '';

-- The lore entry a character was made from (or found in), '' when none. While they are in the
-- scene, the entry is left out of the prompt: their card already says it.
ALTER TABLE characters ADD COLUMN lore_entry_id TEXT NOT NULL DEFAULT '';
