-- Migration 014 — what the player is working on.
--
-- The original design carried exactly this as "open threads" in the chronicler's output and it
-- was never built. The consequence was a campaign with no memory of its own intentions: the
-- Narrator knew the player's long-term goal, which never changes, and nothing about the three
-- things they are actually chasing this week.
--
-- The status vocabulary is npc_state's and factions', verbatim — active | blocked | achieved |
-- abandoned, already in ValidGoalStatuses and already in the chronicler's grammar. A fifth
-- vocabulary meaning the same four things is how a codebase acquires two words for one state.
--
-- `progress` is 0..3 and is rendered to the model as WORDS, never as the integer, for the
-- reason dispositions are: "nearly there" drives prose and "2" does not. It is a coarse ladder
-- on purpose — just begun, underway, nearly there, done — because a percentage invites a model
-- to do arithmetic on a story.
--
-- `owner_id` is free text like tags.owner_id, so an NPC or a faction can be working on
-- something too. Only the player's are shown to the Narrator today; the column costs nothing
-- and means the table does not have to be rebuilt when they are.
--
-- `place_id` is nullable and ON DELETE SET NULL: an objective survives the deletion of the
-- room it was about, exactly as a scene does.
CREATE TABLE IF NOT EXISTS objectives (
    id           TEXT PRIMARY KEY,
    campaign_id  TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    owner_id     TEXT NOT NULL,
    title        TEXT NOT NULL,
    detail       TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'active'
                 CHECK (status IN ('active','blocked','achieved','abandoned')),
    progress     INTEGER NOT NULL DEFAULT 0 CHECK (progress BETWEEN 0 AND 3),
    next_step    TEXT NOT NULL DEFAULT '',
    place_id     TEXT REFERENCES places(id) ON DELETE SET NULL,
    created_turn INTEGER NOT NULL DEFAULT 0,
    closed_turn  INTEGER
);

CREATE INDEX IF NOT EXISTS idx_objectives_open
    ON objectives(campaign_id, owner_id, status);

-- Every movement, with what was proposed beside what landed.
--
-- The same argument as chronicle_log, and it applies harder here. A disposition swing the
-- chronicler got wrong is a number the player can feel being wrong in the next scene; a quest
-- that quietly advanced two rungs is invisible, and by the time it matters the scene that
-- moved it is twenty turns back. Without this a bad pass is undiagnosable.
--
-- `source` says who moved it — 'player' or 'chronicler' — because "I do not remember marking
-- that done" is the question this table exists to answer.
CREATE TABLE IF NOT EXISTS objective_log (
    id           TEXT PRIMARY KEY,
    campaign_id  TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    objective_id TEXT NOT NULL,
    at_turn      INTEGER NOT NULL,
    source       TEXT NOT NULL,
    proposed     TEXT NOT NULL DEFAULT '',
    applied      TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_objective_log
    ON objective_log(campaign_id, at_turn DESC);
