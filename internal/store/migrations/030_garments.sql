-- Garments (M18b): what someone wears, piece by piece, as JSON [{item, state, where}], beside
-- the outfit phrase derived from it. garments_scene is the scene the list was last written in:
-- a garment that came off shows only there.
ALTER TABLE character_state ADD COLUMN garments TEXT NOT NULL DEFAULT '[]';
ALTER TABLE character_state ADD COLUMN garments_scene TEXT NOT NULL DEFAULT '';
