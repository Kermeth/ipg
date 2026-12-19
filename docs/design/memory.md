# Memory: extraction, recall, the recall bench, summaries, arcs, meanwhile

Design rules moved out of the root `CLAUDE.md`, which keeps one line for each and
points here. `<config>` is the app's config folder (`%APPDATA%\ipg` on Windows,
`~/.config/ipg` on Linux). Plans under `~/.claude/plans/` live on the Windows machine only.

- **Memory is windows of events, witness-scoped.** The background run after a reply (tracker
  pass, then up to `windowsPerRun` extractions, then embedding) extracts a window once a scene
  has `windowSize` (8) story messages past `worlds.extracted_idx`; an ended scene, or "Remember
  now" (`flush`), extracts whatever is left. Windows never cross scenes, **nor a change of
  presence** (`PresenceChanges`, `changedBetween`; a window cut short by one is complete):
  event witnesses default to everyone present for any message of the window
  (`WitnessesInRange`, from `scene_presence`) plus the player, so a window spanning an arrival
  made the newcomer witness what was said before they came (the recall bench caught it). The
  extractor may only narrow witnesses. `retrack` marks
  windows holding a changed message dirty, and dirty windows are re-extracted first, in place.
  Until then, recall skips those windows' events and ghosting keeps their raw messages.
  An unparseable extraction saves an **empty** window rather than blocking every later one.
  So `ParseExtract` decodes leniently (`prompt/loose.go`: quoted numbers, "yes", a string for
  a list, bare names for mentions; each event on its own), since one wrong type once lost a
  whole window off KoboldCpp. Off KoboldCpp, `ExtractInput.Shape` also states the shape.
- **Recall runs on every generation, inside `buildPlan`** (so the preview shows it). Ghosting
  first: messages covered by clean windows and older than `KeepRecent` leave the history.
  Candidates are events the rememberer witnessed (the speaker; for the narrator, the player
  and everyone present; for impersonation, the player), excluding chat events wholly inside
  the visible history (hand-written events always count). The recent block takes the latest
  candidates; recall takes pinned ones, then the top K of a hybrid search over the rest: FTS5
  bm25 (`memory.FTSQuery`, quoted terms joined by OR) and cosine over the world's vectors
  (cached in `memoryEngine`, keyed by embedding model), fused by RRF and re-ranked
  (`memory.Rank`, VectFox weights). Without an embeddings model it is keyword search alone.
  Vectors from another model count as missing and are re-embedded in the background
  (`embedBatchesPerRun` batches per run); "Embed missing now" / "Re-embed everything"
  (`MemoryService.Embed`) do it all at once with `embed.progress` events. Events and lore share
  `embedBatches`.
- **Recall is measured by a bench; run it after any change to recall**
  (`internal/app/recall_eval_test.go`, `testdata/recall/caravan.*`). A synthetic story is
  played into a fresh world; at each `@check` its cases run recall through
  `ChatService.memoryFor` (the same ghost-and-recall `buildPlan` and `MemoryService.Debug`
  call) and look for each case's facts (word-start substrings) in the blocks, scoring where
  they went: `visible` (the case tests nothing yet), `chapter`/`recent`/`pinned`/`recall`,
  `unused` (ranked, then cut), `missed` (a candidate neither search found), `scope`, `lost`.
  `TestRecallEval` replays the frozen events (`caravan.frozen.json`, from one live
  extraction): keyword only in plain `go test`, hybrid too with `IPG_LLM_URL` (vectors cached
  under the user cache dir). Results are compared with `caravan.baseline` as the replay bench
  does (`-recall.update`, `-recall.strict`); `-recall.sweep` varies one memory setting at a
  time (`MemoryOptions.weights` and `queryLines` are unexported overrides for it).
  `TestLiveRecallEval` extracts for real; `-recall.freeze` rewrites the frozen events. A
  case's `absent` facts are witness leaks and fail every mode, unless the case names the
  cause as `known`; found in an earlier scene's verbatim history they fail only in fresh mode.
  Every run measures both history modes (baseline lines `keyword` for the default, fresh, and
  `keyword:spanning`).
  `@open` is a checkpoint at a scene's opening, before the background run; the bench also
  catches up at each scene's end (the run after its last reply), and a scene's last short
  window is only saved once it has ended. `bridge` cases pass when the last scene's end is
  `visible`. `TestLiveFreshScene` opens the last scene in both modes for reading by eye.
- **A scene can start fresh** (M20, `MemoryOptions.FreshScenes`, on by default by the user's
  decision; `BridgeLines`, default 4; a stored `false` keeps it off). `memoryFor` then uses
  `ghostFresh`: the open scene ghosts as `ghost` does, earlier scenes' messages leave as soon
  as a clean window covers them whatever `KeepRecent` says, except the last `BridgeLines`
  story messages of the scene just before. Uncovered messages always stay, which is what
  keeps a scene's opening (written before the background run that flushes and summarises the
  ended scene) reading how the last one ended. Earlier scenes then reach a speaker only
  through witness-scoped memory, so nobody reads a scene they were not in. Measured: history
  at scene starts ~550 tokens to ~100, found unchanged; bridge 0 or 2 lose cases; fresh mode
  finds one more case with `ChapterBudget` 700. Repeated-phrase detection reads the unghosted
  history in both modes.
- **Each ended scene gets a summary, an event of origin `summary`, witness-scoped like the
  rest** (`app/summary.go`, `prompt/summary.go`). The background step (`KindSummary`, after
  extraction, before meanwhile, `summariesPerRun` a run) takes the oldest ended scene that is
  fully extracted, has no dirty window and at least `prompt.MinSummaryEvents` chat events the
  player witnessed; those events are its only input (never the transcript), and its
  witnesses are the player plus whoever witnessed **every** one of them (`planSummary`):
  someone who missed any part gets no summary and keeps the scene's events, so a summary never
  tells anyone what they did not see. `ParseSummary` drops a sentence naming one of the cast
  who is neither a witness nor named in the events. **Summaries ride in the recent block**
  (no preset marker): `recallBlocks` puts "The story so far, scene by scene" first, the
  latest that fit `MemoryOptions.ChapterBudget` (part of `RecentBudget`; 0 turns summaries
  off), and the events of a scene whose summary is shown leave the recent list; summaries are
  also recall candidates. **Stale summaries are deleted, never patched**: `MarkWindowsDirty`
  and re-extraction (`SaveWindow` on an existing window) delete their scene's summary, and so
  does a hand edit or delete of one of its events (`MemoryService.touchedEvent`); the next run
  writes it again. A summary edited by hand becomes `summaryEdited` and is never replaced; one
  deleted, or whose answer was unusable, goes on `summary.skipped.<world>` and is retried only
  by "Summarise scenes now" (`MemoryService.SummariseNow`, each scene once per press).
- **Characters grow beside their cards, never in them** (M13; `app/arc.go`, `prompt/arc.go`,
  `prompt/arcblock.go`, `store/arc.go`, `ArcService`). One background step (`KindArc`, after
  summaries, before meanwhile, `arcsPerRun` a run, `GrowthOptions` app-wide) reads the oldest
  ended, fully extracted scene with no `arc_passes` row: its chat events (never the
  transcript), up to `prompt.MaxArcCast` carded people who witnessed `MinArcEvents` of them,
  plus the player when they may earn a tag, and the scene's rolls (`dice.ParseRollLine` over
  its roll lines). **Witnesses grow too**: routine changes nobody, but watching the player kill,
  spare, save, lie or choose, or hearing someone admit what they feel, changes who sees it, and
  a bond a card already gives can still deepen. Measured on Gemini over OpenRouter, six scenes
  of a real campaign, 3 runs each: a confession went from nothing 0/3 to a kept view 3/3, a
  companion in a crisis 1/3 to 3/3; three quiet scenes and a routine one stayed empty 3/3, and a
  bandit fight stayed "nothing much" for two loyal companions (fair: they fight for a living).
  Each person's answer opens with an `impact` sentence (without it a small model writes null
  after null): how the scene left them, **never a retelling**, because an impact naming the
  player is taken as `toward_player` when that is null, and a retold event made a poor view.
  Then `toward_player` (how they now see the player; Go picks
  the line it replaces, the latest unpinned change naming the player, and when it is null an
  impact naming the player is taken as it), `change`, `reflection` (an event of origin
  `reflection` witnessed by them alone), opinions of others (`of` is a grammar enum without
  the player), an earned knack or scar, a want. **Everything cites events (E ids) its person
  witnessed, or Go drops it**; a scar needs their `Miss` and an event of importance >=
  `ScarImportance`, a knack their `Hit` and `KnackAfter` non-miss rolls sharing a word across
  the live passes' `arc_rolls`. **The player gets tags only, as offers** (`status = offered`,
  `ChatView.Offers`, the chat's offer panel, `ArcService.Accept`/`Decline`; declined ones stay
  so they are not offered again): nothing about the player changes without a click. A pass row
  marks its scene; the triggers that delete a summary (`MarkWindowsDirty`, `SaveWindow` on an
  existing window, `DeleteSceneSummary` from `touchedEvent`) delete the scene's pass, which
  cascades its rows and rolls and, through `replaced_by ... ON DELETE SET NULL`, brings back
  what it replaced. Hand edits (`pass_id` NULL) and a hand-edited reflection
  (`DisownReflection`) survive. **Into the prompt**: the speaker's anchor gets "Lately:"
  (pinned first, then newest, `MaxArcLines`) and "Wants now:", and keeps them "as the story
  has changed them"; others in the anchor get `MaxOthersLately`; opinions of present people sit
  with the bonds (card block, cast list); with the anchor off, lately rides in the card block
  and the cast. Another character's line shows only if the viewer (the speaker; the player for
  the narrator and impersonation) witnessed one of its causes (`arcLook`). Earned tags join the
  strengths and weaknesses at roll time (`withEarned`) and in the prompt, never in the card. On
  first use a world reads only from its latest ended scene (`arc.since.<world>`); "Read earlier
  scenes" (`ArcService.ReadNow`) does the rest. `TestLiveArcAnchor` measured a distrustful
  card answering with trust 0/4 alone and 4/4 with one arc line; `prompt.TestLiveArcPrompt`
  reruns kept arc captures (`IPG_ARC_CASES`) for prompt tuning.
- **Meanwhile runs once per scene, as the last model call of the background run.** The
  background order is: tracker pass, extraction (which flushes the ended scene), meanwhile,
  embedding (events and lore). `worlds.meanwhile_scene` is the scene it last ran for; the
  first run only marks the scene so the next has a "since". It shows the model up to
  `prompt.MaxOffstage` absent characters (most recently involved first) with their latest
  witnessed events, and writes `origin = meanwhile` events witnessed only by them. Moves may go
  anywhere **except the player's location**: nobody walks into the scene off-screen. It runs
  only with memory's background mode on.
