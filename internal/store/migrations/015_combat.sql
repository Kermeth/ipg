-- Migration 015 — a fight the engine understands.
--
-- Violence already worked as prose plus a skill check. What it could not do was hold a shape:
-- who is where, who is still standing, and whether crossing the room costs you anything. This
-- is that shape, and it is deliberately the smallest one that makes those three questions
-- answerable.
--
-- `zones` is an ORDERED JSON list of names and range is index distance. No grid — this
-- frontend has no libraries by design, and a grid is a rendering problem before it is a rules
-- one. "The doorway, the taproom, the stairs" is enough geometry for closing and withdrawing
-- to mean something, which is all the tactics need.
--
-- There is NO round column. One player input is one round is one campaign turn is one
-- exchange, and turn_counter already counts it — a second clock would drift from the first,
-- and the first is the one tag lifetimes are measured against.
--
-- WOUND TRACKS ARE NOT HERE. A rung is a tag on the character, so it survives the fight, shows
-- on their sheet, heals by the ordinary path and costs no storage. A hit-point column would be
-- a second, fight-shaped idea of how hurt somebody is, and the two would disagree the first
-- time anyone was hurt outside a fight.
CREATE TABLE IF NOT EXISTS fights (
    id           TEXT PRIMARY KEY,
    campaign_id  TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    scene_id     TEXT REFERENCES scenes(id) ON DELETE SET NULL,
    started_turn INTEGER NOT NULL,
    ended_turn   INTEGER,
    zones        TEXT NOT NULL DEFAULT '[]',
    outcome      TEXT NOT NULL DEFAULT ''
);

-- One open fight per campaign, enforced rather than assumed: two would mean two boards
-- claiming the same round, and the second would silently never resolve.
CREATE UNIQUE INDEX IF NOT EXISTS idx_fights_open
    ON fights(campaign_id) WHERE ended_turn IS NULL;

-- Who is in it.
--
-- `acts` is before-or-after the player, not a number. With the enemy round resolved as a batch
-- there is nothing finer to honour, and an initiative score would promise an ordering the
-- engine does not actually implement.
--
-- entity_id is an ordinary character id: enemies are characters, walk-ons if the story invented
-- them, and one that goes down and is never mentioned again is forgotten at scene end by the
-- machinery that already exists.
CREATE TABLE IF NOT EXISTS combatants (
    fight_id  TEXT NOT NULL REFERENCES fights(id) ON DELETE CASCADE,
    entity_id TEXT NOT NULL,
    side      TEXT NOT NULL CHECK (side IN ('friend','foe')),
    zone      INTEGER NOT NULL DEFAULT 0,
    stance    TEXT NOT NULL DEFAULT 'press'
              CHECK (stance IN ('press','hold','flank','ranged','flee')),
    acts      TEXT NOT NULL DEFAULT 'after' CHECK (acts IN ('before','after')),
    PRIMARY KEY (fight_id, entity_id)
);
