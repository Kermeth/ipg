-- Migration 031 — what the campaign is ABOUT, and the stages it moves through.
--
-- `campaigns.brief` is one or two lines injected into every prompt, and until now it was the
-- whole of what the app knew about the shape of a campaign. `summaries.level = 'arc'` is a
-- COMPRESSION TIER and not a story unit — it is what several chapters fold into, written after
-- the fact. So nothing anywhere said where a campaign was going, which is why the world could
-- only ever be about the last few scenes.
--
-- THE SPINE CITES; IT DOES NOT RESTATE. That is the whole design, and it is the answer to a
-- real objection: `objectives` and `threats` are already "an intention with a ladder", read
-- from the player's side and the world's, and a third table with a clock on it would give this
-- app two words for one state — the failure it committed once with `fights`. So a stage has NO
-- progress ladder, NO clock and NO status counters of its own. It has an intent, in a sentence,
-- which NAMES the objectives and threats that carry it. Those already move: the chronicler
-- nudges an objective, the world winds a threat, and the stage is the sentence saying what
-- their moving amounts to.
--
-- One arc per campaign is NOT enforced, deliberately. `current_stage_id` is what makes an arc
-- live, so a campaign that finishes one and starts another keeps the first as a record of where
-- it has been — the same reason a proposal is never deleted. Nothing today creates a second.
CREATE TABLE IF NOT EXISTS story_arcs (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    title       TEXT NOT NULL DEFAULT '',
    -- One paragraph: what this campaign is about, from the world's side. It is authored — by a
    -- model proposing and a player accepting, exactly like a world rule — so it never decays
    -- and is never summarised away. Canon's lifetime, not the chronicle's.
    premise     TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'active'
                CHECK (status IN ('active','blocked','achieved','abandoned')),
    -- Which stage the campaign is in. NULL before anything has been accepted, and it is the
    -- column that says an arc is live: a spine with no current stage tells the planner nothing,
    -- which is exactly the state every campaign written before this migration is in.
    current_stage_id TEXT,
    created_turn INTEGER NOT NULL DEFAULT 0
);

-- The stages, in order.
--
-- `ord` is the intended sequence and, unlike a plan step's, it is meant: a spine that could be
-- taken in any order is a list of things rather than a shape. It is still ADVISORY, because the
-- player will get there their own way — what it decides is which stage comes next when one is
-- finished, not what may happen while it runs.
CREATE TABLE IF NOT EXISTS arc_stages (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    arc_id      TEXT NOT NULL REFERENCES story_arcs(id) ON DELETE CASCADE,
    ord         INTEGER NOT NULL DEFAULT 0,
    -- One sentence: what this stretch of the campaign is for. It names the objectives and
    -- threats it is about rather than duplicating their state.
    intent      TEXT NOT NULL DEFAULT '',
    -- One sentence: what would move the campaign past it. A hint for the player and an input to
    -- the planner, never a trigger — advancing a stage is a reviewed proposal, because
    -- completing the campaign's spine unattended is the biggest single thing a model could get
    -- wrong here.
    ends_when   TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'active'
                CHECK (status IN ('active','blocked','achieved','abandoned')),
    -- The turn it was left behind on, NULL while it has not been. Nullable rather than zero for
    -- threats.arrived_turn's reason: turn zero is a real turn.
    spent_turn  INTEGER
);

CREATE INDEX IF NOT EXISTS idx_arc_stages_arc ON arc_stages(arc_id, ord);

-- Rebuild `proposals` to add two kinds, because SQLite cannot alter a CHECK.
--
-- Migration 026 did this once already to add 'threat' and set out why it is safe: nothing
-- references this table, no foreign key points at it, and every read is "what is waiting for
-- this campaign". The same argument holds, and the same care is taken — 'fight' stays in the
-- list because removing it would make this migration refuse to apply to any campaign played
-- before 020, and 'objective' stays because it is still how a quest is CLOSED.
--
-- 'quest' is a quest that does not exist yet. Until now the chronicler could only ever propose
-- closing one the player already had, so a story that turned up something worth doing had no
-- route from the fiction into `objectives` at all — the player had to notice and type it.
--
-- 'stage' is the campaign's spine moving on. It is a proposal and never an application, and
-- that is `ObjectiveService.Close`'s rule taken one level up: a nudge lands, a close is
-- reviewed. Advancing the arc is the largest claim anything in this app can make about a
-- campaign, and a model firing it unattended will fire it wrong.
CREATE TABLE IF NOT EXISTS proposals_new (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('place','item','objective','threat','fight','quest','stage')),
    payload     TEXT NOT NULL,
    source      TEXT NOT NULL,
    at_turn     INTEGER NOT NULL,
    status      TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','accepted','dismissed')),
    reason      TEXT NOT NULL DEFAULT ''
);

INSERT INTO proposals_new (id, campaign_id, kind, payload, source, at_turn, status, reason)
SELECT id, campaign_id, kind, payload, source, at_turn, status, reason FROM proposals;

DROP TABLE proposals;
ALTER TABLE proposals_new RENAME TO proposals;
