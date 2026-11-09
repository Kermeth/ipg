-- Migration 019: the expression images a card links to (Chub's expressions extension, V3
-- "emotion" assets), as a JSON object of label -> https URL. Kept so the Expressions panel
-- can offer to download them; nothing is fetched without the user asking.
ALTER TABLE characters ADD COLUMN expression_links TEXT NOT NULL DEFAULT '{}';
