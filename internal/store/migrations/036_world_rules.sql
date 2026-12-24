-- What is always true in a world, one rule per line; every prompt that writes story carries it.
ALTER TABLE worlds ADD COLUMN rules TEXT NOT NULL DEFAULT '';
