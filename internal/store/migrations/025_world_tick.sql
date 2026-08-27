-- Migration 025 — the record of the world moving on its own.
--
-- AdvanceWorld has always been the only off-screen motion in the app, and it has always been a
-- button: no timer, no schedule, nothing automatic anywhere in the repo. So the world moved
-- exactly as often as the player remembered to move it, which for the reported complaint — a
-- plot that sits still — is most of the problem restated.
--
-- This table does TWO jobs, and that is why it is a table rather than a column.
--
-- It is the AUDIT TRAIL. An automatic tick rewrites NPC and faction goals unattended, on a
-- schedule nobody asked for; the manual button at least puts a report on screen afterwards.
-- chronicle_log, objective_log and threat_log all exist for exactly this, and this file is
-- emphatic that without one a bad pass is undiagnosable.
--
-- And it is the COUNTER, which is what makes the budget mirror the historian's fold rather than
-- merely resemble it. rollUp's idempotence comes from the turn range being the record of what it
-- consumed — no `folded` column, no modulo on a running count, and the pass retries itself when
-- it fails because the pending set keeps growing. The same shape here: how many scenes have
-- closed since the last tick that actually RAN is derivable from these rows and the scenes
-- table, so there is no counter to drift out of step with what happened.
--
-- `error_code` is what makes it self-correcting. A close where the model was unreachable writes
-- a row for the record and does NOT move the counter, so the next close fires. That satisfies
-- both halves of the rule this file states twice: best-effort must not mean silent, and a failed
-- pass that loses nothing should retry itself rather than raise an alarm.
--
-- `scene_id` is plain TEXT with no foreign key, matching objective_log's threat_id and
-- chronicle_log: the log outlives the rows it refers to, which is most of the point of keeping
-- one. A tick is filed against the scene that had just closed when it ran.
CREATE TABLE IF NOT EXISTS world_tick_log (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    at_turn     INTEGER NOT NULL,
    scene_id    TEXT NOT NULL DEFAULT '',
    elapsed     TEXT NOT NULL DEFAULT '',
    moved       INTEGER NOT NULL DEFAULT 0,
    skipped     INTEGER NOT NULL DEFAULT 0,
    error_code  TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_world_tick_log ON world_tick_log(campaign_id, at_turn DESC);
