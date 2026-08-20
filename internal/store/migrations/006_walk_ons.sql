-- Migration 006 — characters the story invents on the spot.
--
-- Until now every character was authored by the player in the Cast tab, so a bandit the
-- Narrator described was prose and nothing more: there was no entity to carry a wound, and
-- an op owned by "target" is dropped when there is no target.
--
-- A walk-on is a real character in every mechanical respect — it holds tags, it can speak,
-- it can be remembered — and differs only in that nothing has committed to keeping it. At
-- scene end the ones the chronicler left no trace of are forgotten, so a night of tavern
-- brawls does not silently accumulate forty nameless bandits in the cast.
--
-- `ephemeral` rather than a new `kind`: kind carries a CHECK constraint, which SQLite can
-- only change by rebuilding the table, and a walk-on genuinely IS an npc. Promotion is
-- clearing this flag and nothing else.
ALTER TABLE characters ADD COLUMN ephemeral INTEGER NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_characters_ephemeral
    ON characters(campaign_id, ephemeral);
