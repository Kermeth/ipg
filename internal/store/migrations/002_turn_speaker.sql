-- Migration 002 — remember who spoke.
--
-- A turn recorded only its role, so once an NPC line was persisted the transcript could no
-- longer say WHICH character said it: reopening a campaign turned every past NPC line into
-- an anonymous one. The name has to live with the turn.
--
-- Existing rows keep an empty speaker, which the UI renders with its neutral fallback. Their
-- names are not recoverable, so backfilling would mean inventing them.
ALTER TABLE turns ADD COLUMN speaker TEXT NOT NULL DEFAULT '';
