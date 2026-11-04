-- Migration 011: the place pass became stricter (an entry about a god, a people or a topic is
-- no longer read as the place it mentions), so every entry it read is read again. Entries whose
-- place is on the map, or was deleted from it, keep what was read.
UPDATE lore_entries SET place = '', place_name = '', place_dir = '', place_near = '[]'
WHERE map_state = ''
  AND id NOT IN (SELECT lore_entry_id FROM locations WHERE lore_entry_id <> '');
