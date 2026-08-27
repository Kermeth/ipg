-- Migration 024 — the things coming for the player, and how close they are.
--
-- The reported symptom was a monster that lurked for three scenes and did nothing. Migration
-- 023 fixed half of it: the pacing rule was resetting at every curtain, so the world's patience
-- could never build. This is the other half, and it is a missing feature rather than a bug.
--
-- `show-a-sign-of-an-approaching-threat` is soft, cheap, available on three of four bands, and
-- its gloss says outright "Not its arrival". Nothing in the engine records that a threat was
-- ever signalled, so the move can fire forever and never becomes anything. CLAUDE.md already
-- records measuring exactly that on a real campaign — 32 turns, seven moves, all soft, that one
-- five times. A world that can only foreshadow is a world where the foreshadowing means nothing.
--
-- A threat is an OBJECTIVE THE WORLD HOLDS, and this table is 014_objectives.sql read from the
-- other side: a named intention, a coarse ladder, a status, and an audit log beside it. That is
-- why the status vocabulary is npc_state's and factions' verbatim rather than a new one — the
-- rule against a fifth list meaning the same four things — and it maps honestly:
--
--   active     winding.
--   blocked    the player did something that stalled it. Not decorative: a blocked threat does
--              not wind, so stalling one is a real thing to achieve in play.
--   achieved   the clock filled and the world got what it wanted.
--   abandoned  defused, or the author dropped it.
--
-- "Achieved" reads oddly for a monster until you read it from the monster's side. The
-- player-facing label is an i18n key and says "Arrived", which is the slug/label split every
-- other vocabulary here already has.
--
-- What the four cannot say is "it has landed but no opening has been told about it yet", and
-- that is a real distinction with a real consumer. It is not a fifth word: it is two nullable
-- turn columns, which is how this schema already says when something stopped being true
-- (`removed_turn`, `closed_turn`). The pair also buys the fold's best property — if the opening
-- fails, and it is best-effort with its own OpenErrorCode, `announced_turn` stays NULL and the
-- next close announces it. The pass retries itself.
--
-- `filled` is CHECKed at zero and no higher, because the ceiling is per-row. Clamping rather
-- than refusing is objectives.progress' argument verbatim: winding past the end means "it is
-- here", and refusing would lose a wind that was directionally right.
--
-- `segments` is per row rather than a constant, and it is the one dial that makes authoring a
-- threat mean anything — a slow conspiracy and a hunt should not arrive at the same speed. No
-- model ever sets it, so the usual argument against letting a number be chosen does not apply.
--
-- `entity_id` is nullable and ON DELETE SET NULL, objectives.place_id's shape: the monster
-- usually IS a walk-on, and a threat has to survive the deletion of the character it was about.
-- ForgetWalkOns deletes ephemeral characters at every scene close, so the service that creates
-- a threat pointed at one promotes it first — committing to a walk-on is what makes it
-- permanent, exactly as editing a proposed place does. The threat's own `name` is what every
-- read and every prompt renders, never the character row's, so a lost link costs the link and
-- not the threat.
CREATE TABLE IF NOT EXISTS threats (
    id             TEXT PRIMARY KEY,
    campaign_id    TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    name           TEXT NOT NULL,
    detail         TEXT NOT NULL DEFAULT '',
    entity_id      TEXT REFERENCES characters(id) ON DELETE SET NULL,
    status         TEXT NOT NULL DEFAULT 'active'
                   CHECK (status IN ('active','blocked','achieved','abandoned')),
    filled         INTEGER NOT NULL DEFAULT 0 CHECK (filled >= 0),
    segments       INTEGER NOT NULL DEFAULT 6,
    created_turn   INTEGER NOT NULL DEFAULT 0,
    arrived_turn   INTEGER,
    announced_turn INTEGER
);

CREATE INDEX IF NOT EXISTS idx_threats_open ON threats(campaign_id, status);

-- Every movement, with what was asked for beside what landed.
--
-- objective_log's argument, and it applies harder here. An objective moves when a player or the
-- chronicler decides it should; a threat's clock advances ON ITS OWN, on every scene close and
-- on every foreshadowing beat, with nobody watching. By the time the monster arrives, the beat
-- that wound it is twenty turns back and the scene that did it has been summarised away. Without
-- this, "why did that scene open with a disaster" has no answer.
--
-- `source` says what wound it — 'move', 'scene-close', 'calm-scene' or 'player'. `threat_id` is
-- plain TEXT with no cascade, matching objective_log: the log outlives the row, which is most
-- of the point of keeping one.
CREATE TABLE IF NOT EXISTS threat_log (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    threat_id   TEXT NOT NULL,
    at_turn     INTEGER NOT NULL,
    source      TEXT NOT NULL,
    proposed    TEXT NOT NULL DEFAULT '',
    applied     TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_threat_log ON threat_log(campaign_id, at_turn DESC);
