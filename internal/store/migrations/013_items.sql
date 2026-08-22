-- Migration 013 — things you carry.
--
-- An item's mechanical arm is a DERIVED tag, composed at read time and never written into
-- `tags`. That is the whole design, and the reason is two lines further up in 001_init.sql:
--
--   CREATE UNIQUE INDEX idx_tags_active_unique
--       ON tags(campaign_id, owner_id, slug) WHERE removed_turn IS NULL;
--
-- One `armed` per owner. Two swords would fight over it — and worse, AddTag treats a
-- duplicate as a no-op returning the existing row, so the second sword would silently
-- attach to the first sword's tag and dropping the first would retire the tag the second
-- was relying on. A wrong modifier on every roll after that, with nothing in the data to
-- show where it went. Deriving means the index is never approached, there is exactly one
-- source of truth for what an item gives you, and internal/rules never learns the word "item".
--
-- There is deliberately NO unique index on (owner_id, slug): two daggers are two rows. They
-- are two things, they are dropped separately, and collapsing them into a quantity would
-- make "the one with my initials on it" unrepresentable.
--
-- Resources fall out of the same row rather than needing a concept of their own. The grant
-- applies while qty > 0 and `empty_slug` applies at qty = 0, so one `rations` row with
-- empty_slug 'hungry' is supply pressure with nothing new invented. Money is kind='money'
-- with no grants at all: it buys things, it does not modify rolls, and a local model doing
-- arithmetic across a transcript is not something to build on.
--
-- grants_slug is validated against the CONDITION catalog at write time, with rules.Normalize
-- supplying polarity and label. A model that decides an item is worth +1 has decided the
-- difficulty of every future roll, unreviewably — so quantities and grants are set by the
-- player on accept, never by an agent.
CREATE TABLE IF NOT EXISTS items (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    -- Whoever is carrying it. Free text like tags.owner_id, so a place can hold an item as
    -- readily as a person can, without this table learning what either of them is.
    owner_id    TEXT NOT NULL,
    name        TEXT NOT NULL,
    slug        TEXT NOT NULL,
    kind        TEXT NOT NULL DEFAULT 'gear'
                CHECK (kind IN ('gear','money','supply','keepsake')),
    -- qty is 1 for a thing and a count for a supply. Never negative: a debt is a fact about
    -- the world for the chronicler to record, not an item with minus three in it.
    qty         INTEGER NOT NULL DEFAULT 1 CHECK (qty >= 0),
    equipped    INTEGER NOT NULL DEFAULT 0,

    -- What it gives you while you have it, and what its absence gives you when you run out.
    grants_slug      TEXT NOT NULL DEFAULT '',
    grants_polarity  INTEGER NOT NULL DEFAULT 0,
    empty_slug       TEXT NOT NULL DEFAULT '',
    empty_polarity   INTEGER NOT NULL DEFAULT 0,
    -- Whether the grant needs the thing in hand. A sword does, a signet ring does not.
    needs_equipped   INTEGER NOT NULL DEFAULT 0,

    notes        TEXT NOT NULL DEFAULT '',
    created_turn INTEGER NOT NULL DEFAULT 0
);

-- The only read that matters on the hot path: everything one owner is carrying.
CREATE INDEX IF NOT EXISTS idx_items_owner ON items(campaign_id, owner_id);
