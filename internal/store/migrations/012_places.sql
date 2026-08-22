-- Migration 012 — somewhere to be.
--
-- Twenty-three tables and not one of them held a room. The Narrator was told what everyone
-- wants and never where anybody is, so it re-established the setting from whatever the last
-- few turns happened to mention — which is the largest continuity leak in the app: a scene
-- that began in a tavern is on a road by its fourth beat, and nothing in the data model has
-- an opinion about that. openScene papered over the same hole for people, with "may still be
-- nearby, if it makes sense that they are".
--
-- `slug` is language-neutral and unique per campaign, for the reason tag slugs are: it is what
-- deduplicates "the Drowned Crow" against "The Drowned Crow" when two passes name the same
-- tavern, and what a proposal is checked against before it becomes a second row for one place.
-- The NAME keeps its article and its capitals, because that is what the sign outside says.
--
-- `parent_id` is a place inside a place — a cellar in a tavern, a tavern in a district. Self
-- referencing and nullable; nothing walks it recursively yet, and a cycle would only cost the
-- walker that eventually does.
--
-- `ephemeral` mirrors 006, so a place the story invented and nothing kept can be forgotten by
-- a query of the same shape as ForgettableWalkOns. Places authored in the World tab are not
-- ephemeral and are never swept.
CREATE TABLE IF NOT EXISTS places (
    id           TEXT PRIMARY KEY,
    campaign_id  TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    slug         TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    parent_id    TEXT REFERENCES places(id) ON DELETE SET NULL,
    ephemeral    INTEGER NOT NULL DEFAULT 0,
    created_turn INTEGER NOT NULL DEFAULT 0
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_places_slug ON places(campaign_id, slug);
CREATE INDEX IF NOT EXISTS idx_places_ephemeral ON places(campaign_id, ephemeral);

-- How you get from one place to another, in PROSE and never as a number.
--
-- "Two days along the coast road" and "through the cellar hatch" are both the answer to the
-- same question, and neither is a distance. A number here would invite arithmetic — travel
-- time, encounter rolls per league — which is a whole subsystem nobody asked for, and which a
-- local model would get wrong across a transcript.
--
-- A MISSING link does not mean unreachable. It means "reachable, tell me how": travel is a
-- player action and the player may go anywhere they know about. Links exist to give the
-- Narrator something true to say about the journey, not to gate it.
CREATE TABLE IF NOT EXISTS place_links (
    from_id TEXT NOT NULL REFERENCES places(id) ON DELETE CASCADE,
    to_id   TEXT NOT NULL REFERENCES places(id) ON DELETE CASCADE,
    travel  TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (from_id, to_id)
);

-- Where the scene is. Nullable, and every scene recorded before this migration keeps NULL,
-- which reads as "nowhere named" everywhere: the Narrator simply gets no "Where you are"
-- section, exactly as it did for all of M0-M11.
ALTER TABLE scenes ADD COLUMN place_id TEXT REFERENCES places(id) ON DELETE SET NULL;
