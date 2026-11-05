-- Migration 016: the named parts of a place ("bar", "hearth", "back room") and who is in which.
-- locations.spots is a JSON list of names, grown by the tracker pass and edited by hand.
-- character_state.spot shares the position's stamp (position_scene, position_idx).
-- messages.spots is where everyone present stood once the tracker pass had read up to that
-- message, as a JSON object of name -> spot ('' when no pass recorded it), so memory can tell
-- who was out of earshot during a window.
ALTER TABLE locations ADD COLUMN spots TEXT NOT NULL DEFAULT '[]';
ALTER TABLE character_state ADD COLUMN spot TEXT NOT NULL DEFAULT '';
ALTER TABLE messages ADD COLUMN spots TEXT NOT NULL DEFAULT '';
