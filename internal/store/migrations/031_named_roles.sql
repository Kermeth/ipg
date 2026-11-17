-- Named roles: somebody the story knows by what they do ("the innkeeper"), suggested per
-- place and counted in scenes, and a character's role, which makes "the innkeeper" at their
-- place them.
ALTER TABLE characters ADD COLUMN role TEXT NOT NULL DEFAULT '';

ALTER TABLE memory_suggestions ADD COLUMN role TEXT NOT NULL DEFAULT '';
ALTER TABLE memory_suggestions ADD COLUMN location_id TEXT NOT NULL DEFAULT '';

-- A role-only suggestion has no name: it is one per role and place. A named one stays one
-- per name, wherever it was mentioned.
DROP INDEX idx_memory_suggestions_name;
CREATE UNIQUE INDEX idx_memory_suggestions_name ON memory_suggestions(world_id, kind, lower(name),
    CASE WHEN name = '' THEN lower(role) ELSE '' END,
    CASE WHEN name = '' THEN location_id ELSE '' END);

-- The scenes a suggested person came up in: recurring means more than one.
CREATE TABLE suggestion_scenes (
    suggestion_id TEXT NOT NULL REFERENCES memory_suggestions(id) ON DELETE CASCADE,
    scene_id      TEXT NOT NULL REFERENCES scenes(id) ON DELETE CASCADE,
    PRIMARY KEY (suggestion_id, scene_id)
);
