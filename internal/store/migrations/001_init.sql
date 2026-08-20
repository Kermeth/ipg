-- Migration 001 — the whole world.
--
-- Connection PRAGMAs live in store.go, not here: they cannot run inside the transaction
-- each migration is applied in.
--
-- Written in full up front rather than grown milestone by milestone: the shape is
-- already designed, and a stable schema means later milestones add code instead of
-- migrations. Tables below are unused until the milestone that needs them.
--
-- Two families of state live here, and the distinction is load-bearing:
--
--   authored canon   world_rules, factions, faction_tenets, ...
--                    written by the player, never decays, never summarised away.
--
--   emergent chronicle   facts, episodes, npc_state, summaries
--                        extracted from play, decays, folded into summaries.

-- ---------------------------------------------------------------- core

CREATE TABLE IF NOT EXISTS campaigns (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL,
    brief          TEXT NOT NULL DEFAULT '',
    seed           INTEGER NOT NULL,          -- deterministic replay of every roll
    turn_counter   INTEGER NOT NULL DEFAULT 0,
    narrative_lang TEXT NOT NULL DEFAULT 'en', -- fixed at creation: memory is written in it
    created_at     INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS characters (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('pc', 'npc')),
    persona     TEXT NOT NULL DEFAULT '',
    voice       TEXT NOT NULL DEFAULT '',
    stats_json  TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS idx_characters_campaign ON characters(campaign_id, kind);

-- Tags are the shared world state: mechanics, relationships and conditions all.
-- `slug` is language-neutral and drives every comparison; `label` is display only.
CREATE TABLE IF NOT EXISTS tags (
    id           TEXT PRIMARY KEY,
    campaign_id  TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    owner_id     TEXT NOT NULL,                -- character, npc, or scene
    slug         TEXT NOT NULL,
    label        TEXT NOT NULL,
    polarity     INTEGER NOT NULL CHECK (polarity IN (-1, 1)),
    scope        TEXT NOT NULL CHECK (scope IN
                     ('exchange', 'scene', 'until-healed', 'campaign', 'permanent')),
    created_turn INTEGER NOT NULL,
    removed_turn INTEGER                       -- NULL while active
);
CREATE INDEX IF NOT EXISTS idx_tags_owner ON tags(campaign_id, owner_id, removed_turn);
CREATE UNIQUE INDEX IF NOT EXISTS idx_tags_active_unique
    ON tags(campaign_id, owner_id, slug) WHERE removed_turn IS NULL;

CREATE TABLE IF NOT EXISTS scenes (
    id           TEXT PRIMARY KEY,
    campaign_id  TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    title        TEXT NOT NULL DEFAULT '',
    started_turn INTEGER NOT NULL,
    ended_turn   INTEGER,
    summary      TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS turns (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    scene_id    TEXT REFERENCES scenes(id) ON DELETE SET NULL,
    idx         INTEGER NOT NULL,
    role        TEXT NOT NULL,                 -- player | narrator | npc | system
    content     TEXT NOT NULL,
    tokens      INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_turns_campaign ON turns(campaign_id, idx);

-- ------------------------------------------------- authored canon

CREATE TABLE IF NOT EXISTS world_rules (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('premise', 'law', 'tone', 'constraint')),
    text        TEXT NOT NULL,
    weight      INTEGER NOT NULL DEFAULT 3,    -- drives budget-aware injection order
    active      INTEGER NOT NULL DEFAULT 1,
    rider_json  TEXT                           -- NULL = pure flavour, no mechanics
);
CREATE INDEX IF NOT EXISTS idx_world_rules_campaign
    ON world_rules(campaign_id, active, weight DESC);

CREATE TABLE IF NOT EXISTS factions (
    id              TEXT PRIMARY KEY,
    campaign_id     TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    summary         TEXT NOT NULL DEFAULT '',
    ideology        TEXT NOT NULL DEFAULT '',
    long_term_goal  TEXT NOT NULL DEFAULT '',
    short_term_goal TEXT NOT NULL DEFAULT '',
    goal_status     TEXT NOT NULL DEFAULT 'active'
                    CHECK (goal_status IN ('active', 'blocked', 'achieved', 'abandoned')),
    next_step       TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS faction_tenets (
    id         TEXT PRIMARY KEY,
    faction_id TEXT NOT NULL REFERENCES factions(id) ON DELETE CASCADE,
    text       TEXT NOT NULL,
    weight     INTEGER NOT NULL DEFAULT 3
);

CREATE TABLE IF NOT EXISTS faction_relations (
    faction_a TEXT NOT NULL REFERENCES factions(id) ON DELETE CASCADE,
    faction_b TEXT NOT NULL REFERENCES factions(id) ON DELETE CASCADE,
    stance    TEXT NOT NULL CHECK (stance IN ('allied', 'rival', 'war', 'unaware')),
    PRIMARY KEY (faction_a, faction_b)
);

-- Membership is the leverage: it pulls faction tenets and standing into an NPC's digest,
-- so authoring a faction's code once shapes every member without per-NPC writing.
CREATE TABLE IF NOT EXISTS memberships (
    entity_id  TEXT NOT NULL,
    faction_id TEXT NOT NULL REFERENCES factions(id) ON DELETE CASCADE,
    rank       TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (entity_id, faction_id)
);

CREATE TABLE IF NOT EXISTS faction_standing (
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    faction_id  TEXT NOT NULL REFERENCES factions(id) ON DELETE CASCADE,
    value       INTEGER NOT NULL DEFAULT 0,
    reason      TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (campaign_id, faction_id)
);

-- --------------------------------------------- emergent chronicle

CREATE TABLE IF NOT EXISTS facts (
    id           TEXT PRIMARY KEY,
    campaign_id  TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    text         TEXT NOT NULL,
    scene_id     TEXT REFERENCES scenes(id) ON DELETE SET NULL,
    created_turn INTEGER NOT NULL,
    salience     INTEGER NOT NULL DEFAULT 3
);

-- The whole trick behind NPC knowledge: an NPC retrieves only facts they witnessed.
-- Telling someone something is an INSERT here, which makes rumour spread free.
CREATE TABLE IF NOT EXISTS fact_witnesses (
    fact_id   TEXT NOT NULL REFERENCES facts(id) ON DELETE CASCADE,
    entity_id TEXT NOT NULL,
    PRIMARY KEY (fact_id, entity_id)
);
CREATE INDEX IF NOT EXISTS idx_fact_witnesses_entity ON fact_witnesses(entity_id);

CREATE TABLE IF NOT EXISTS episodes (
    id           TEXT PRIMARY KEY,
    campaign_id  TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    entity_id    TEXT NOT NULL,
    text         TEXT NOT NULL,
    salience     INTEGER NOT NULL DEFAULT 3,
    created_turn INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_episodes_entity
    ON episodes(campaign_id, entity_id, salience DESC, created_turn DESC);

CREATE TABLE IF NOT EXISTS npc_state (
    entity_id          TEXT PRIMARY KEY,
    long_term_goal     TEXT NOT NULL DEFAULT '',
    short_term_goal    TEXT NOT NULL DEFAULT '',
    goal_status        TEXT NOT NULL DEFAULT 'active'
                       CHECK (goal_status IN ('active', 'blocked', 'achieved', 'abandoned')),
    next_step          TEXT NOT NULL DEFAULT '',
    disposition        INTEGER NOT NULL DEFAULT 0,
    disposition_reason TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS summaries (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    level       TEXT NOT NULL CHECK (level IN ('scene', 'session', 'arc')),
    covers_from INTEGER NOT NULL,
    covers_to   INTEGER NOT NULL,
    text        TEXT NOT NULL
);

-- Continuity problems the plot checker raised, as REVIEWABLE SUGGESTIONS.
--
-- Never applied automatically: a checker that cites canon will sometimes flag a legitimate
-- development, and silently rewriting or blocking established play is far worse than showing
-- the player a note they can dismiss.
CREATE TABLE IF NOT EXISTS contradictions (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    rule_id     TEXT NOT NULL,              -- the world rule contradicted, or '' for a fact clash
    detail      TEXT NOT NULL,
    at_turn     INTEGER NOT NULL,
    dismissed   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_contradictions_open
    ON contradictions(campaign_id, dismissed, at_turn DESC);

-- Audit trail for the chronicler, which rewrites world state unattended. Without this a
-- bad extraction pass is undiagnosable after the fact.
CREATE TABLE IF NOT EXISTS chronicle_log (
    id          TEXT PRIMARY KEY,
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    at_turn     INTEGER NOT NULL,
    payload     TEXT NOT NULL,                 -- raw agent output, before validation
    applied     TEXT NOT NULL                  -- what actually landed after clamping
);

-- ------------------------------------------------------- retrieval

-- unicode61 with diacritic folding rather than porter: porter stems English only, and one
-- database holds campaigns in several languages.
CREATE VIRTUAL TABLE IF NOT EXISTS facts_fts USING fts5(
    text,
    content = 'facts',
    content_rowid = 'rowid',
    tokenize = 'unicode61 remove_diacritics 2'
);

CREATE VIRTUAL TABLE IF NOT EXISTS episodes_fts USING fts5(
    text,
    content = 'episodes',
    content_rowid = 'rowid',
    tokenize = 'unicode61 remove_diacritics 2'
);

-- Populated only when KoboldCpp exposes an embeddings model; retrieval falls back to FTS5.
CREATE TABLE IF NOT EXISTS embeddings (
    owner_table TEXT NOT NULL,
    owner_id    TEXT NOT NULL,
    vec         BLOB NOT NULL,
    PRIMARY KEY (owner_table, owner_id)
);

-- ------------------------------------------------------- settings

CREATE TABLE IF NOT EXISTS settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
