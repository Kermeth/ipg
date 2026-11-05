-- Migration 014: backstory a tidied card brought for a character who has since been deleted.
-- Recall is by witness, so nobody could recall these; deleting a character now takes such
-- memories along, and this clears the ones left from before.
DELETE FROM events
WHERE origin = 'card'
  AND NOT EXISTS (SELECT 1 FROM event_witnesses w WHERE w.event_id = events.id);
