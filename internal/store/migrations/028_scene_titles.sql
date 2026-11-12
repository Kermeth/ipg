-- Scene titles: the chat screen lists past scenes in a trail, by the title their card gave
-- them ("" for a scene with none: the opening, a journey). The prompts never read it.
ALTER TABLE scenes ADD COLUMN title TEXT NOT NULL DEFAULT '';
