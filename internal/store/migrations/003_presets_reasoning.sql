-- Migration 003: presets, and the reasoning a thinking model wrote before its reply.

-- A preset is stored whole as JSON (internal/preset.Preset). It is edited as a unit and read
-- once per generation, so there is nothing to gain from normalising its blocks into rows.
-- builtin_version is set on the copy seeded from the built-in, so the editor can offer to
-- reset it when the built-in changes.
CREATE TABLE presets (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    data            TEXT NOT NULL,
    builtin_version INTEGER NOT NULL DEFAULT 0,
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL
);

-- Reasoning is kept beside the reply, never inside it: it is not part of the story and must
-- not reach later prompts or memory.
ALTER TABLE messages ADD COLUMN reasoning TEXT NOT NULL DEFAULT '';
