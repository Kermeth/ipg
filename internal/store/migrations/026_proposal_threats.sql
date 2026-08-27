-- Migration 026 — a threat is a thing an agent may propose.
--
-- The chronicler already reads a whole scene and already validates names against the cast, so it
-- is the one agent positioned to notice that the Narrator has been circling something for three
-- scenes. The reported case is exactly that: a monster the story invented, in prose, that nobody
-- had a way to turn into a clock without typing it in by hand.
--
-- Which means `proposals` needs a fourth kind, and the CHECK in 011 does not have one. SQLite
-- cannot alter a CHECK, so this is the rebuild — the cost 006_walk_ons.sql chose a boolean column
-- to avoid, paid here because a threat genuinely is a fourth kind of proposal rather than a flag
-- on an existing one.
--
-- The rebuild is safe to do rather than merely necessary, and the reason is in the original file:
-- NOTHING references proposals. No foreign key points at it, `id` is not stored anywhere else,
-- and every read is "what is waiting for this campaign" — so copying the rows into a new table
-- and renaming loses no relationship. The whole migration runs inside the transaction the runner
-- wraps every file in, so a campaign either has the new table or the old one.
--
-- 'fight' STAYS in the list even though migration 020 dropped both combat tables and nothing can
-- propose one any more. Removing it would make this migration fail on any campaign that still
-- holds such a row, which is every campaign played before 020 — and a CHECK that admits a value
-- nothing writes costs nothing, while a migration that refuses to apply costs the database.
CREATE TABLE IF NOT EXISTS proposals_new (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL
                CHECK (kind IN ('place','item','objective','threat','fight')),
    payload     TEXT NOT NULL,
    source      TEXT NOT NULL,
    at_turn     INTEGER NOT NULL,
    status      TEXT NOT NULL DEFAULT 'pending'
                CHECK (status IN ('pending','accepted','dismissed')),
    reason      TEXT NOT NULL DEFAULT ''
);

INSERT INTO proposals_new (id, campaign_id, kind, payload, source, at_turn, status, reason)
    SELECT id, campaign_id, kind, payload, source, at_turn, status, reason FROM proposals;

DROP TABLE proposals;

ALTER TABLE proposals_new RENAME TO proposals;

CREATE INDEX IF NOT EXISTS idx_proposals_pending
    ON proposals(campaign_id, status, at_turn DESC);
