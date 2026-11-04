-- Migration 012: a card's core, one line of who the character is (role, defining traits,
-- voice). The prompt repeats it after the chat history so a long story does not wear the
-- character away. Empty means the prompt derives it from the description and personality.
ALTER TABLE characters ADD COLUMN core TEXT NOT NULL DEFAULT '';
