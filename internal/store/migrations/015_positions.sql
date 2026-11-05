-- Migration 015: where each character is within the scene's place, and how ("on a stool at
-- the bar, beside Odo"). Kept by the tracker pass like the rest of character_state.
-- position_scene and position_idx say which presence it belongs to: it is shown only while
-- the character is still present in that scene since before it was set (the message counter
-- at the time), so leaving, coming back later or travelling hides it without a write.
ALTER TABLE character_state ADD COLUMN position TEXT NOT NULL DEFAULT '';
ALTER TABLE character_state ADD COLUMN position_scene TEXT NOT NULL DEFAULT '';
ALTER TABLE character_state ADD COLUMN position_idx INTEGER NOT NULL DEFAULT -1;
