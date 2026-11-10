-- A colour the user picked for a character: their name in the transcript, on the stage and in
-- the rail. Empty: the screen takes one from their portrait. Hex only (#rrggbb), checked on the
-- way in and again on the way out, because it reaches a style attribute.
ALTER TABLE characters ADD COLUMN colour TEXT NOT NULL DEFAULT '';
