-- Migration 029 — a check that has been asked for and not yet rolled.
--
-- A roll used to be silent and automatic: the referee planned it, Go rolled it, and the
-- player read the arithmetic afterwards in the roll box. A check now STOPS and asks. The
-- player is shown what they are up against — the action, the target, every modifier with the
-- side it came from — and presses Roll or withdraws.
--
-- This is a TABLE and not a field on the service, and that is the whole design of it. The
-- alternative is to block inside session.Queue.Run until the click arrives, and that queue
-- holds its one slot for the duration of the job and REFUSES rather than blocks: a player who
-- closes the app, or the tab, or simply walks away mid-check would leave the campaign
-- permanently busy with a Wails promise nobody will ever settle. `advanceWorld`'s hazard with
-- a worse blast radius. So phase one takes a slot, writes this row and releases; the click
-- takes a fresh slot and reads it back. A row survives a restart, which is what makes the
-- play screen able to restore the panel instead of losing a six-second generation.
--
-- ONE per campaign, enforced by the UNIQUE on campaign_id rather than by a check in Go. Two
-- pending checks in one campaign is two half-finished beats in one transcript, and the state
-- the whole feature rests on is "this campaign is waiting for exactly one answer".
--
-- `at_turn` is the load-bearing column. Rolls derive from (seed, turn) and no RNG state is
-- persisted, which is what makes a campaign replay identically — so the roll the player
-- presses for HAS to be the roll the preview was computed against. The live turn counter
-- cannot serve: it is incremented inside AppendTurn, and Travel appends a turn, so anything
-- the player does while deciding would silently re-roll the dice they were shown the odds
-- for. Written down here, the dice are fixed the moment the question is asked.
--
-- `plan_json` is the referee's CheckPlan verbatim, and it is persisted rather than recomputed
-- for two independent reasons. It is a ~6s generation on local hardware, and re-running it
-- would mean a second opinion on which tags apply. More importantly the premise of the whole
-- feature is that the consequences for all three bands were committed BEFORE the dice — the
-- oldest decision in this engine — and a plan re-asked for after the player has seen the odds
-- is a plan that has seen them too.
--
-- `preview_json` is rules.Preview: the modifiers, their sum and the band thresholds. Stored
-- rather than recomputed on read so the panel cannot drift from the plan it was built from
-- even if a tag changes underneath it — the tags the roll will use are the ones named in
-- plan_json, and this is what those tags meant when the question was asked.
CREATE TABLE IF NOT EXISTS pending_checks (
    id           TEXT PRIMARY KEY,
    campaign_id  TEXT NOT NULL UNIQUE REFERENCES campaigns(id) ON DELETE CASCADE,
    scene_id     TEXT NOT NULL REFERENCES scenes(id) ON DELETE CASCADE,
    at_turn      INTEGER NOT NULL,
    input        TEXT NOT NULL DEFAULT '',
    plan_json    TEXT NOT NULL DEFAULT '',
    preview_json TEXT NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL
);
