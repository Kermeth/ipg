-- Journal reads a campaign's facts one scene at a time (SessionService.Journal ->
-- store.FactsInScene), and `facts` carried no index at all beyond its FTS shadow — so every
-- scene in the list cost a full scan of every fact the campaign had ever recorded, and the
-- journal got slower with exactly the thing that makes a campaign worth having a journal for.
--
-- Ordered (campaign_id, scene_id) to match the WHERE clause. facts_fts is untouched: it answers
-- a different question (FactsKnownBy narrows a witnessed set by match) and is not a substitute
-- for a scan on this one.
CREATE INDEX IF NOT EXISTS idx_facts_scene ON facts(campaign_id, scene_id);
