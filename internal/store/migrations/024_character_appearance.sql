-- How a character looks, as image-model tags (hair, eyes, build, lasting features; never
-- clothing, which the tracker keeps). Read only to write image prompts the user copies to an
-- image tool: the story prompts never see it. Drafted by the model once, then edited by hand.
ALTER TABLE characters ADD COLUMN appearance TEXT NOT NULL DEFAULT '';
