-- What a character wears, in detail, as image tags, for the image prompts the user copies.
-- outfit_from is the tracked outfit it was written for: once the tracker's outfit moves on,
-- the detail is stale and the prompt falls back to the tracked phrase. The story never sees it.
ALTER TABLE characters ADD COLUMN outfit_tags TEXT NOT NULL DEFAULT '';
ALTER TABLE characters ADD COLUMN outfit_from TEXT NOT NULL DEFAULT '';
