-- Migration 030 — what a scene is FOR, and the steps the world means to take in it.
--
-- Every forward-looking thing in this app until now was a ladder Go turned: an objective's
-- 0..3 progress, a threat's filled/segments clock, the pace fuse. The model itself was purely
-- reactive — the Director is a classifier picking one move for the CURRENT beat out of a set
-- Go computed, told the recent moves only so it does not repeat one. Nothing anywhere could
-- hold an intention across two beats, so nothing could build toward anything, and a scene was
-- whatever the last five minutes had made of it.
--
-- This is the intention. It is written at the scene close, read by the Director on every
-- narrated beat, and revised when the player walks away from it.
--
-- WHAT IS DELIBERATELY NOT HERE, because each was considered and each would have broken
-- something that works:
--
--   * No pre-committed consequences. The referee commits to a branch for every band at the
--     DICE, from the tags as they are then. A plan that decided them three beats earlier would
--     be arithmetic against a world that has since moved, and it would break the one ordering
--     the whole check rests on.
--   * No beat schedule and no beat count. That would compete with AllowedMovesFor and
--     PatienceLimit — the pacing rule that decides how hard the world may press — and when two
--     systems both decide pacing, one of them wins silently and nobody can tell which.
--   * No clock and no progress ladder. `objectives` and `threats` already are "an intention
--     with a ladder", read from the player's side and the world's. A third would give the app
--     two words for one state, which is how it acquired `fights` once already.
--   * No place. A step is something somebody means to do, not somewhere it happens; the scene
--     already has a place, and it can change under the plan (see followPlace).
--
-- The status vocabulary is `objectives`' and `npc_state`' and `threats`', verbatim, for their
-- reason: a fifth list of four words meaning the same four things is a list that drifts. And
-- `blocked` earns its place here rather than being a synonym for abandoned — the player having
-- stalled something is a real, resumable state, and a step whose actor walked out of the room
-- is exactly that rather than a step that will never happen.
CREATE TABLE IF NOT EXISTS scene_plans (
    id           TEXT PRIMARY KEY,
    campaign_id  TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    -- One plan per scene, enforced. A second would be a second opinion about what this scene
    -- is for, and nothing downstream could choose between them. Revising REPLACES the steps
    -- and bumps `revision`; it does not write another row.
    scene_id     TEXT NOT NULL UNIQUE REFERENCES scenes(id) ON DELETE CASCADE,
    -- One sentence: what this scene is for, from the WORLD's side. Not what the player should
    -- do — nothing in this app tells the player what they do.
    intent       TEXT NOT NULL DEFAULT '',
    -- One sentence: what would make this scene over. A hint on the rail and nothing more.
    -- Scenes are ended by the player, deliberately: ending one automatically would be the mode
    -- change that removing the fight board was about.
    ends_when    TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'active'
                 CHECK (status IN ('active','blocked','achieved','abandoned')),
    -- Bumped by a revision, so the log can say which plan a step belonged to and the rail can
    -- tell a plan that was rewritten from one that was merely advanced.
    revision     INTEGER NOT NULL DEFAULT 1,
    created_turn INTEGER NOT NULL DEFAULT 0,
    revised_turn INTEGER
);

-- The steps themselves: what the world means to do, one clause each.
--
-- `ord` is the intended ORDER and is advisory. The Director may advance any open step, because
-- a plan that had to be followed in sequence would be a script, and the player is the reason a
-- scene is worth planning rather than writing.
CREATE TABLE IF NOT EXISTS plan_steps (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    plan_id     TEXT NOT NULL REFERENCES scene_plans(id) ON DELETE CASCADE,
    ord         INTEGER NOT NULL DEFAULT 0,
    -- Free text like tags.owner_id: a character id, or empty for the world itself. Empty is
    -- the common case and a real one — a door gives, a lamp gutters, the tide comes in.
    actor_id    TEXT NOT NULL DEFAULT '',
    intent      TEXT NOT NULL DEFAULT '',
    -- Whether this step can FAIL — whether it is something somebody attempts rather than
    -- something that simply happens. It is the column M11 is built on: a step with this set
    -- and a present actor, advanced on a beat where the player did not roll, becomes a real
    -- skill check with the NPC as the actor and the player as the target.
    --
    -- Meaningless without an actor, and overruled to false in Go when there is none: there has
    -- to be somebody to hold the dice.
    attempt     INTEGER NOT NULL DEFAULT 0 CHECK (attempt IN (0,1)),
    status      TEXT NOT NULL DEFAULT 'active'
                 CHECK (status IN ('active','blocked','achieved','abandoned')),
    -- The turn the step was spent on, NULL while it is open. Nullable rather than zero for
    -- threats.arrived_turn's reason: turn zero is a real turn.
    spent_turn  INTEGER
);

CREATE INDEX IF NOT EXISTS idx_plan_steps_plan ON plan_steps(plan_id, ord);

-- What was proposed beside what landed, which is UpdateThreat's discipline and chronicle_log's.
--
-- A plan is written and rewritten by a model and advanced unattended by a classifier, so the
-- question "why does this scene think it is about the harbour" has to be answerable after the
-- fact. Keeping only the current state answers it with the state.
--
-- `plan_id` is NOT a foreign key, and that is `objective_log.objective_id`'s precedent taken for
-- a sharper reason. A revision REPLACES the plan row, so a cascade here would delete the history
-- of a plan at the exact moment that history became the only record of it — the log would hold
-- nothing but the current revision, which is the state, which is what it exists not to be. It
-- cascades from the CAMPAIGN, because a deleted campaign really should take its logs with it.
CREATE TABLE IF NOT EXISTS plan_log (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    plan_id     TEXT NOT NULL,
    at_turn     INTEGER NOT NULL DEFAULT 0,
    -- Who did it: the planner, a revision, the Director advancing a step, or Go blocking one.
    source      TEXT NOT NULL DEFAULT '',
    proposed    TEXT NOT NULL DEFAULT '',
    applied     TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_plan_log_plan ON plan_log(plan_id, at_turn);

-- Which step a beat advanced, on the beat that advanced it.
--
-- `turns.move` and `turns.roll`'s reason exactly: Retry reuses the beat verbatim rather than
-- re-deciding it, so the step has to be recoverable from the row rather than re-picked — a
-- retried beat that advanced a different step would be a different beat. It is also how the
-- transcript can say what a scene was building toward after the plan itself has been revised
-- out from under it.
--
-- Existing rows keep an empty step, which reads as "this beat advanced nothing" everywhere.
ALTER TABLE turns ADD COLUMN plan_step TEXT NOT NULL DEFAULT '';
