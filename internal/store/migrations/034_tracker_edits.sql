-- Field boundaries are message counters. A pass covering earlier text
-- cannot overwrite a correction made later. No story text is duplicated.
ALTER TABLE character_state ADD COLUMN edited_from TEXT NOT NULL DEFAULT '{}';
ALTER TABLE threads ADD COLUMN edited_from INTEGER NOT NULL DEFAULT 0;
