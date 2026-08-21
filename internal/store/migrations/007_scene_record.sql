-- The scene log: give every scene its own summary row and a way to read it back cheaply.
--
-- The chronicler already wrote scene summaries into `summaries`, keyed only by the turn range
-- they cover. That is the right shape for prompt assembly and the wrong shape for a journal,
-- which needs to show a scene beside the account of it. Copying the text onto the scene keeps
-- both readers simple, and the backfill below means scenes played before this migration still
-- appear in the log with what was written about them.

CREATE INDEX IF NOT EXISTS idx_turns_scene ON turns(scene_id, idx);

UPDATE scenes
   SET summary = COALESCE((
         SELECT s.text FROM summaries s
          WHERE s.campaign_id = scenes.campaign_id
            AND s.level = 'scene'
            AND s.covers_from = scenes.started_turn
          ORDER BY s.id LIMIT 1
       ), summary)
 WHERE summary = '';
