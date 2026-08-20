-- Migration 003 — remove the unused stats column.
--
-- characters.stats_json came from a design where a character had stats alongside tags. That
-- was resolved the other way: a character IS its tags, permanent ones being traits. Nothing
-- has ever read or written this column.
--
-- Dropping rather than leaving it: a column that exists but means nothing is an invitation
-- for someone later to assume it is load-bearing.
ALTER TABLE characters DROP COLUMN stats_json;
