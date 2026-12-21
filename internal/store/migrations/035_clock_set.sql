-- An absolute time setting supersedes elapsed time through the current transcript.
ALTER TABLE worlds ADD COLUMN clock_set_from INTEGER NOT NULL DEFAULT 0;
