-- Migration 021 — who the player says is NOT in this scene.
--
-- There is no presence model. `presentAmong` approximates one by scanning the scene's own
-- turns — whoever spoke in it, plus whoever its prose named — and that approximation is what
-- the rail shows, what memory.Pressures presses with, and, since the offstage fix, what the
-- router and the referee are allowed to reach. It has one failure the player can see and the
-- engine cannot: somebody who walked out three beats ago is still named in the transcript,
-- so they are still "here", still wanting things at the Narrator, and still a target.
--
-- This table is the correction, and it is a correction rather than an EVENT on purpose. No
-- system turn is written the way Travel writes one: that line would have to say "X leaves"
-- in the campaign's narrative language, and Go does not write narrative prose anywhere in
-- this app — the chronicler's disposition reason is left alone for exactly that reason. What
-- the player is doing here is fixing what the engine believes about the room, not narrating
-- a departure. If they want the story to say she left, they type it.
--
-- Scoped to the SCENE, not the campaign, because presence is. A new scene recomputes from an
-- empty transcript, so the rows simply stop applying rather than needing to be cleared, and
-- what is left is a record of who the player said had gone, scene by scene.
--
-- The row is deleted to undo, not flagged: unlike a proposal there is nothing to audit here.
-- A removal is one click by the person playing, reversible by another, and a dismissed-state
-- column would be a history of somebody changing their mind about a checkbox.
CREATE TABLE IF NOT EXISTS scene_absences (
    scene_id  TEXT NOT NULL REFERENCES scenes(id) ON DELETE CASCADE,
    entity_id TEXT NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    at_turn   INTEGER NOT NULL,
    PRIMARY KEY (scene_id, entity_id)
);
