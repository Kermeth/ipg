-- Evidence behind a character's view of the player. Older and hand-written
-- views are read on their own terms, without inferring a reason from prose.
ALTER TABLE character_arc ADD COLUMN decision_basis TEXT NOT NULL DEFAULT '';
