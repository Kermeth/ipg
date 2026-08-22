-- Migration 011 — the propose-then-accept spine, made shared.
--
-- An agent writes a proposal; only a player turns one into a row. That rule already exists
-- twice, hand-rolled and with nothing in common: a walk-on (006) is a character an agent
-- created outright and the scene end deletes again if nothing kept it, and the card reader
-- returns traits the player ticks before any of them is saved. Places, items, objectives and
-- fights are four more of the same shape, and six hand-rolled instances of one rule is how
-- the rule stops being one rule.
--
-- The payload is JSON in a text column for the reason it always is here: it is variable by
-- kind, it is never queried or aggregated — every read is "what is waiting for this
-- campaign" — and the Go type that marshals it is what versions it.
--
-- The payload is IMMUTABLE once written, and the review that accepts one is editable. Those
-- two together are the audit trail, and it is the same argument as chronicle_log: this row
-- is what the model said, the row it became is what landed, and a pass that quietly created
-- something nobody meant is undiagnosable without both halves. Nothing overwrites a payload
-- with the corrected version — that would erase exactly the half worth keeping.
--
-- `status` rather than deleting a dismissed row, so a model that proposes the same thing
-- every scene end can be seen doing it.
CREATE TABLE IF NOT EXISTS proposals (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL
                CHECK (kind IN ('place','item','objective','fight')),
    payload     TEXT NOT NULL,              -- the proposal as JSON, exactly as validated
    source      TEXT NOT NULL,              -- 'chronicler' | 'skirmish' | 'player' | ...
    at_turn     INTEGER NOT NULL,
    status      TEXT NOT NULL DEFAULT 'pending'
                CHECK (status IN ('pending','accepted','dismissed')),
    reason      TEXT NOT NULL DEFAULT ''    -- why the model said it, in its own words
);

-- The only read that matters during play: what is waiting, newest first.
CREATE INDEX IF NOT EXISTS idx_proposals_pending
    ON proposals(campaign_id, status, at_turn DESC);
