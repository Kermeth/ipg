-- A place under a roof: the stage lights it with lamps at night instead of moonlight.
-- Presentation only; the prompts never see it.
ALTER TABLE locations ADD COLUMN indoors INTEGER NOT NULL DEFAULT 0;
