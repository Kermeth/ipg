-- How often the story has brought up a suggested person, and whether the chat has offered to
-- make them a character. The chat offers once, at prompt.PromoteAt mentions.
ALTER TABLE memory_suggestions ADD COLUMN mentions INTEGER NOT NULL DEFAULT 1;
ALTER TABLE memory_suggestions ADD COLUMN nudged INTEGER NOT NULL DEFAULT 0;
