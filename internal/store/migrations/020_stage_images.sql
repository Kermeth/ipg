-- Migration 020: full-size pictures for the stage. The portrait and expression images so far
-- are 256px squares for avatars; the stage draws people standing, so each expression also keeps
-- its whole sprite (scaled to fit 1024px, transparency kept), and a character their main picture
-- uncropped. NULL where none was kept (images stored before this migration).
ALTER TABLE character_expressions ADD COLUMN sprite BLOB;
ALTER TABLE character_expressions ADD COLUMN sprite_mime TEXT NOT NULL DEFAULT '';
ALTER TABLE characters ADD COLUMN stage_image BLOB;
ALTER TABLE characters ADD COLUMN stage_mime TEXT NOT NULL DEFAULT '';
