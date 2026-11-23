# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Repository state

`D:\AI\ipg` is the repository root: a **Wails 3 (v3.0.0-beta.10) desktop app** with a Go backend
and a Svelte 5 + TypeScript + Vite frontend, tracking `origin` at https://github.com/Kermeth/ipg.git.

**`main` is this app; work happens on a branch off `main` per feature** (`feature/<name>`).
It was rebuilt from scratch on the `rewrite` branch, which `main` was fast-forwarded to after
commit `09aafe7`. Before that, `main` held an agentic TTRPG engine (dice, tags, Director,
chronicler); nothing from it is carried over unless named below. To look for an old pattern,
check `git show 5905ed9:<path>` (the old app's last commit) before reinventing it.

The new app is **memory-first roleplay on any OpenAI-compatible endpoint**, local-first with
KoboldCpp. The plan is `C:\Users\denze\.claude\plans\hello-claude-i-would-deep-muffin.md`. Read
it before non-trivial work. In short:

- **Memory works the way VectFox does** (github.com/KritBlade/VectFox):
  - An LLM extracts structured events from sliding windows of chat.
  - Retrieval is hybrid: dense embeddings plus SQLite FTS5, fused with RRF.
  - Results are re-ranked by importance, persistence and recency.
  - A recent-events block is always injected.
  - Ghosting drops raw messages from the prompt once events cover them.
- **The world takes its shape from Yozakura** (github.com/mistval/yozakura): a map of connected
  locations with characters at them, and scenes with a present cast.
- **Characters evolve through witness-scoped memory.** Every event records who witnessed it, and
  a character recalls only what they saw.
- **Off-screen life is one cheap "meanwhile" pass per scene change.** NPCs never hold full
  conversations with each other off-screen.
- **Dice are light:** 2d6 in three bands. The model writes an inline `[[roll: …]]` marker, and Go
  rolls. A player roll stops the turn and asks; an NPC roll resolves on its own.
- **Presets are SillyTavern chat-completion preset JSON.**

Milestones: M0 strip and scaffold (**done**), M1 `internal/llm` (**done**), M2 world, cast and chat (**done**), M3
native modular preset (**done**), M4 map and scene (**done**), M4b tracker update pass (**done**), M5 memory (**done**), M5b dice (**done**),
M6 meanwhile and lore (**done**), M7 polish (**done**: the lore-grown map, world export/import, long-chat paging, the activity log, embedding controls, the icon),
M8 open threads (**done**; plan in `C:\Users\denze\.claude\plans\open-threads.md`),
M9 spatial positions (phases 1–3 **done**; plan in `C:\Users\denze\.claude\plans\spatial-positions.md`),
M10a replay bench (**done**; plan in `C:\Users\denze\.claude\plans\replay-bench.md`),
M10b scene summaries (**done**; plan in `C:\Users\denze\.claude\plans\scene-summaries.md`),
M11 image prompts (**done**; plan in `C:\Users\denze\.claude\plans\image-prompts.md`),
M12 character ideas (**done**; plan in `C:\Users\denze\.claude\plans\character-ideas.md`),
M13 character arcs (**done**; plan in `C:\Users\denze\.claude\plans\character-arcs.md`),
M14 scene trail (**done**; plan in `C:\Users\denze\.claude\plans\scene-trail.md`),
M15 map from an image (**done**), M16 vision extras (**done**; both planned in
`C:\Users\denze\.claude\plans\vision.md`), M17 trace log (**done**; plan in
`C:\Users\denze\.claude\plans\trace-log.md`),
M18a anti-slop (**done**), M18b garments (**done**; both in
`C:\Users\denze\.claude\plans\anti-slop-and-garments.md`),
M19 recall bench (**done**; plan in `C:\Users\denze\.claude\plans\recall-eval.md`),
M20 fresh-context scene starts (**done**, on by default; plan in
`C:\Users\denze\.claude\plans\fresh-scenes.md`),
M21 characters from lorebooks (**done**; plan in `C:\Users\denze\.claude\plans\lore-characters.md`).

**The user plays with 16k context on a local model, wants no HUD visuals, and wants trackers
(time, scene, wardrobe/inventory, relationships/mood) to be app state, never text the model
writes.** Their SillyTavern preset (Sola V3 Flame, ~22k tokens of instructions) is inspiration
only. Budget at 16k: reply ~700, preset ~2k, card+cast ~1.2k, trackers ~300, recall ~1.2k,
recent events ~700, lore ~600, history ~9k.

### Load-bearing constraints

- **The database file is `%APPDATA%/ipg/ipg-rp.db`, not `ipg.db`.** `ipg.db` belongs to `main`,
  and its `schema_migrations` already records versions 1–31, so this schema's `001` would be
  skipped as "applied". Never point the two apps at one file.
- **One local model generates one reply at a time.** Model calls per turn are a budget.
  Background work (extraction, meanwhile) runs only while idle, one bounded job at a time, through
  `internal/session.Queue`, which **refuses** a second job rather than queueing it. Never wait for
  user input inside a queue job: a pending player roll is a row, not a blocked goroutine.
- **Go rolls the dice; the model only asks for a roll and narrates the result.** Rolls derive from
  `(world seed, message idx, roll ordinal)`, with no persisted RNG state, so a regenerated
  swipe (same message, same index) rolls the same dice: there is no rolls table to consult.
  The built-in preset's Dice block teaches `[[roll: who | action | difficulty | tags]]`; "]]"
  is the first stop sequence and the stream is cut once a complete marker appears
  (`dice.Split` also accepts one missing its brackets, since servers drop the stop text).
  One roll per generation: a continuation after a roll, and impersonation, run with
  `noRoll` and strip markers. A player's roll (who is the player, "you", or blank) becomes a
  `pending_rolls` row and the turn ends; `ResolveRoll` continues the reply from the result.
  The player's rolls (`ResolveRoll`, `RollManual`) also emit `dice.rolled` with Go's result,
  and the chat throws two dice on screen that land on it (`DiceThrow.svelte`, presentation
  only) while the reply continues; NPC rolls are not thrown.
  Anyone else rolls at once (an uncarded name rolls with no tags) and the reply continues in
  the same queue job. The roll is written into the message as a line starting with
  `dice.RollPrefix`, which the UI shows as a chip and the model and memory read as text. Any
  other write to the transcript (Send, retrack, Travel) clears a pending roll.
  **A line that attempts something gets a roll reminder** (`prompt.Attempts`, `AttemptRule`): left
  to the Dice block alone, a small model decided "I try to read her notes without her noticing"
  itself. When the history ends with the player's line, its narration (not its speech) holds an
  attempt cue (English or Spanish), the reply may roll and the preset's Dice block is on, the
  reminder rides last with the narrator rule. Go only spots the wording; the model still judges
  whether it is uncertain, and its difficulty and tags. `TestLiveAttemptRoll` measured rolls asked
  5/12 without it, 12/12 with it.
- **`apperr.Wrap` returns `error`, and `codedStorageErr(nil)` is nil.** A typed nil `*Error`
  converted to `error` is non-nil; `return codedStorageErr(st.Write(...))` once reported
  successful writes as failures.
- **A provider's failure keeps its status and message** (`llm/providererr.go`). OpenRouter
  answers **200** with `{"error": {"code": 502, "message", "metadata": {provider_name, raw}}}`
  and no choices when the model behind it fails, sends the same object in a stream frame, and
  may end a stream with `finish_reason: "error"`; `providerError` turns each into BAD_STATUS
  with `apperr.Error.Status` (also set from HTTP errors) and a clipped detail. The trace gets
  the number (`status`) only. The screen shows the detail on request (`ErrorDetail.svelte`):
  failed Activity entries keep it (`ActivityEntry.ErrorDetail`, memory only), and `codeOf`
  keeps the last ERR_LLM_ error from any screen (`lasterror.svelte.ts`), shown at the top of
  the Activity tab and under the chat's error.
- **Structured model output is untrusted text**, whatever grammar or `response_format` was sent.
  GBNF failures on KoboldCpp are silent: an unparseable grammar is dropped and generation runs
  unconstrained. Parse tolerantly. `llm.CloseJSON` recovers truncated JSON.
- **A screen never waits on a probe.** `serverInfo` re-probes after `healthTTL`, and the probe
  sends an embedding, which KoboldCpp queues behind any generation (measured 25-30 s). What a
  screen only shows (the Memory and Lore views' embedding status) reads `knownServerInfo`,
  the last answer however old; work inside the model queue keeps `serverInfo`.
- **An empty embedding vector means "no embeddings model".** KoboldCpp answers
  `/api/extra/embeddings` with 200, an empty vector and `"model":"inactive"`, so status codes are
  not a capability signal.
- **Samplers are pointers.** Temperature 0 is a setting; an omitted field means "server
  default". A preset's unknown samplers go through `ChatRequest.Extra`, and the configured model
  always wins over an `Extra["model"]`.
- **The API key is write-only from the UI.** `GetSettings` returns `hasApiKey`, never the key,
  and a blank field on save keeps the stored one. **It is sealed before it is stored**
  (`internal/secret`: DPAPI for the Windows account, with app entropy, prefixed `dpapi:v1:`),
  in `llm.apiKey` and in every profile slot (`app/keys.go`: `openKey`, `secret.Seal` in
  `useConfig`). Startup reseals plain keys from older builds and checkpoints the WAL; the
  store runs with `secure_delete = FAST`, so the plain text does not linger in the file. A key
  that does not open (a database from another account) reads as none and
  `Settings.KeyLost` asks for it again. Never log, capture or export a key.
- **Connection profiles are a quick switch** (`app/profiles.go`): `local`, `openrouter`
  (address fixed) and `custom`, each with its own address, key and models in
  `llm.profile.<id>`. The `llm.*` keys stay the live connection that everything reads;
  `SaveConnection` writes both, `SwitchProfile` copies a slot back (an empty custom one
  leaves no client, as a bad address at startup does). A connection saved before profiles
  belongs to the profile its host names (`profileOf`). Settings and the header chip both
  switch (`connection.svelte.ts`).
- **Background work gives way; it is never refused and never waited on.**
  `modelQueue.runBackground` starts a job only when the queue is free and nothing foreground is
  on its way in. Every foreground `run` and every transcript write (`queue.clear`, behind
  `refuseWhileBusy`) cancels the background job and waits for it to stop. `ChatState.Background`
  marks its events so the UI never locks the composer for it, and `ChatView.Busy` counts
  foreground work only. Tests that queue fake model answers turn automatic tracking off (the
  chat fixture does) or the background pass eats them.
- **Trackers are deltas applied by Go, and the latest pass is undoable.** After Send,
  Regenerate, Continue, Swipe and Edit, `scheduleTracking` runs one grammar-constrained call
  over the messages after `worlds.tracked_idx` (at most `prompt.TrackerNewLines`, journeys
  skipped). `prompt.ParseTracker` drops names that cannot be in each list, clamps every value
  and discards disabled kinds; `applyPass` writes `character_state`, the clock and presence,
  and records a `tracker_updates` row with a snapshot of what it overwrote. **Every pass
  records a row, even an empty one**, so `retrack` (called before a reply is regenerated,
  continued, swiped, edited or deleted) can undo exactly the pass that read it. Time and
  presence are undone from the delta, states from the snapshot. Hand edits (`SaveState`) are
  not passes and are never undone. A pre-empted pass applies nothing and the next one rereads
  what it missed. The prompt gets the state through the `trackers` marker under
  `prompt.StoryStateHeader`.
  **Off KoboldCpp the grammar binds nothing**, and a hosted model (Gemma 4 on OpenRouter)
  wrote every person's changes without `"name"`, so all were dropped. When the server is not
  KoboldCpp, `TrackerInput.Shape` adds the exact answer shape with the pass's own names and
  ids (`trackerShape`); KoboldCpp's prompt is unchanged. Extraction and meanwhile do the
  same, and parse leniently (`prompt/loose.go`; meanwhile once got moves as
  `{"Odo": "Harbour"}`). The arc pass does too (`arcShape`, and `ArcMaxTokensPerShaped`,
  since indented JSON with cites ran out at 170 a person); its parser reads a bare list,
  nameless entries by position, plain-string items with inline cites "(E3, E5)", and a tag's
  kind from the roll it cites, while every guard still holds. The card tidy and conceive
  (also Flesh out) state their shape too (`cardShapeRule`): told "- strengths and weaknesses:
  ...", Gemma made one key of it, and wrote past episodes under "story"; `ParseTidy` and
  `Past` read both. Measured fine with no change: summaries, the speaker pick, opening setup,
  scene ideas and wish, split, places, sparks, draft, rework, lore match. The vision calls
  are not measured off KoboldCpp.
- **Clothes are tracked garment by garment, and the outfit phrase is derived from them**
  (M18b; `prompt/garments.go`, `app/garments.go`, `character_state.garments` and
  `garments_scene`). Each garment is `{item, state, where}` with state `worn`, `open` (on but
  undone, pushed aside) or `off` (where it is now). The tracker pass (kind `Wardrobe`) reports
  `clothes`, only the garments that changed (a grammar enum for the state; `prompt.Clothes`
  decodes leniently, so one wrong entry or a sentence never loses the answer, and a shape
  placeholder "..." is dropped); `ApplyClothes` matches names loosely (`garmentIndex`: "shirt"
  is the "linen shirt"), adds unknown ones, and `withGarments` writes the list, its scene and
  `Outfit = OutfitPhrase` (what is still on), so image prompts and seeding keep reading
  `outfit`. An older answer's whole `outfit` is still applied, split by `SplitOutfit`.
  **An "off" garment holds for the scene it came off in** (`garments_scene`, remapped by the
  archive; `VisibleGarments`): a later scene forgets the shirt on the floor without a write,
  like positions. A state with no garments yet (a card's outfit, an older world) is split from
  the phrase when read (`promptGarments`), so nothing is migrated. Undo needs nothing new (the
  snapshot holds the whole state). **The prompt carries every garment** (the user's decision):
  in the trackers block ("wearing: …; taken off: shirt (on the floor)"), but while anyone's
  clothes are changing (`DressLines`: something open or off) the block moves to depth 0 with
  the positions (`DressHeader`) and the trackers block leaves clothes out. Hand edits
  (`StateInput.Garments`, the Trackers tab's garment rows) are not passes. `TestLiveGarments`
  measures the pass (grammar and shape).
- **Open threads are story hooks the player knows of, kept by the tracker pass** (`threads`
  table, `app/threads.go`, `prompt/threads.go`). They are rumours, promises, mysteries and threats, not
  quests. The tracker pass (kind `Threads`) sees open ones as `T1..` and unheard seeds as
  `S1..`, and its delta may open up to `prompt.MaxOpenedPerPass`, note, resolve or fade,
  or mark a seed `heard` (seed → open). `ParseTracker` maps ids back to app ids and drops
  openings that repeat a listed thread (`SimilarThread`). Past `MaxOpenThreads`, the thread
  touched longest ago fades. All of it is in the pass's snapshot (`Threads`,
  `OpenedThreads`), so `retrack`/undo restores it like the rest. The story prompt gets up to
  `PromptThreads` open threads (the current place's first) and one seed, appended to the
  `trackers` marker under `ThreadsHeader`, which says they are hooks, never orders.
  **Seeds** come from the meanwhile pass: while fewer than `SeedBelow` threads are open and
  `TrackerOptions.Seeds` is on, it also asks for one `rumour` (it then runs even with nobody
  away), and a new seed replaces any unheard one. Hand edits (`AddThread`, `SaveThread`,
  `SetThreadStatus`, `DeleteThread`) are not passes and are never undone.
- **Positions are tracker state that hold for one presence** (`character_state.position`,
  kind `Positions`). The pass writes a short phrase (spot, posture, who they are beside) per
  person, and may position someone in the same pass they arrive (`pname` covers the absent
  while Presence is on). Each position records the scene and the message counter it was set
  at; `visiblePosition` shows it only in that scene and only if set at or after the person's
  current `scene_presence.joined_idx`. So leaving and coming back later, or Travel, hide a
  stale position **without any write**, and presence undo needs no position bookkeeping. The
  player has no presence row, so theirs holds for the scene. Positions change nearly every
  reply, so the story prompt gets them at depth 0 with the `charAnchor` (`Input.Positions`,
  `PositionsHeader`; "the newest lines win", because the pass lags one reply), also for the
  narrator with no carded company and for impersonation; with the anchor switched off they go
  to the `trackers` block. `TrackerBlock` never repeats them. A hand edit that leaves the
  shown position as it was keeps its stamp. `TestLiveSpatial` measures it, off against on.
  **The model follows a wrong position**, so `ParseTracker` guards two misfires in Go: a
  `left` needs a sentence of the new lines that names the person (or is their own line) with
  an exit cue (`exitCues`), since small models list whoever the talk moved away from; and
  `dropStalePositions` strips the clauses naming someone who moved away ("behind the bar,
  beside Aria" keeps "behind the bar"), also when the delta copies the old position back.
- **Spots are the named parts of a place, and they give memory earshot** (phase 2;
  `locations.spots`, `character_state.spot`, `messages.spots`). With positions on and a place
  on the scene, the pass writes a `spot` per person before the position phrase; `spotOf` maps
  it to the place's own spelling (`SpotKey`) or adds it as new (at most `MaxNewSpots` a pass,
  `MaxSpots` in all; never another place on the map, `TrackerInput.OtherPlaces`). A spot shares the position's stamp (`positionHolds`), so it hides with
  it, and a new stamp starts from what still holds. `applySpots` adds new spots to the place
  and records on the message the pass read where everyone stood (names, JSON); both are in
  the snapshot and undone with the pass. The prompt gets "Parts of this place" in the location
  block and `spot · phrase` in the positions. Extraction reads those records over its window
  (`SpotsFrom`, `whereWas`); when people were apart, it is told who was where and that quiet
  words did not carry; each event then also gives `quiet` and `at` (a grammar enum of the window's spots), and Go sets a quiet event's witnesses to whoever was in that part (the model never narrows them itself). `ParseExtract` also does not re-add a named person who was in another
  part of the place from every listed witness. Hand edits: the Trackers panel's spot field and
  the Map panel's "Parts of this place" (`MapService.SetSpots`).
- **Ways on say which way they lie, and the absent cast is named, never located** (phase 3).
  `exitsOf` gives each exit `world.Compass` from the map coordinates as the user sees them
  ("Market (north, 10 minutes)"; too close to tell gives none). The story state block adds
  "Not here: …" with `NotHereNote` (`notHere`: cast who have been in a scene, latest first, then
  those with a tracked relation, at most `MaxNotHere`). It never says where they are: the
  meanwhile pass's moves must not leak into the scene.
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
  its roll lines). Each person's answer opens with an `impact` sentence (without it a small
  model writes null after null), then `toward_player` (how they now see the player; Go picks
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
- **Lore activates per book, and one query embedding serves the whole turn.** Each enabled book
  scans its own `scan_depth` latest messages (`lore.Activate`: SillyTavern keys, secondary
  logic, Unicode whole words, `/regex/flags` keys, constants first then highest order within
  the book's budget, written in ascending order to the before/after world-info markers).
  Semantic entries also activate at cosine >= the book's threshold (default 0.55, measured on
  Qwen3-Embedding). `ChatService.lazyEmbed` embeds the turn's query once, on first use, for
  both lore and memory recall. ST positions other than before/after the card are placed after,
  probability and recursion are not done; imports say so.
- **The map grows from lore as the story reaches its places.** A place pass (`readPlaces`,
  batches of `prompt.PlacesBatch`, background or "Read places now") records per lore entry
  whether it is a single travelable place (kingdoms and regions are not), its map name, its
  neighbours with minutes, and a compass direction; editing an entry's content resets it.
  After each reply `growMap` (no model call) scans the latest `growScan` story messages with
  `placeKeys` only (the place name and the keys containing it, so a race entry keyed with its
  village does not grow the village on every mention of the race), creates the location from
  the entry (`lore_entry_id`, `origin_msg`), places it with `world.Place`, and joins it to
  neighbours on the map (the shorter time when two entries disagree). `retrack` removes places
  a changed message brought (`ungrow`), unless someone is there; a place the user deletes is
  marked `removed` and never grows back. A place already drawn by hand under one of its names
  is linked instead. "Read places now" (`LoreService.ReadPlaces`) reads, then draws every known
  place at once (`drawPlaces`: no `origin_msg`, so nothing ungrows them; clusters grow from
  what is drawn, a near name resolves through the other entries' keys). `ParsePlaces` drops a
  place whose name is not in the entry's own title or keys. The current place's own lore entry is skipped in `loreBlocks`, since its
  text is already the location description. Growth never writes to the transcript: it reports
  `map.updated` and the chat shows a passing note. The map is not bounded to the default
  1000×640 canvas: `world.Place` stays within the canvas widened to every existing place,
  and "Tidy layout" (`MapService.Tidy`, `world.Layout`: springs sized by journey time,
  label-aware repulsion, then an overlap-removal pass) may spread it further; it returns the
  old positions and `MoveLocations` undoes it.
- **Lorebook people are offered as cast, never made automatically** (`app/lorepeople.go`,
  `prompt/people.go`, `store/lorepeople.go`; plan `C:\Users\denze\.claude\plans\lore-characters.md`).
  A people pass (`KindPeople`, after the place pass, under the same "grow from lore" switch,
  `peopleBatchesPerRun`; a lorebook import schedules the background run) reads each entry once
  that is not a place (`lore_entries.person`: '' unread, yes, no, `dismissed`; editing the content
  resets it unless dismissed). Only someone who could walk into a scene counts, by the user's
  decision: no gods, dead, legends, peoples, factions or kinds of creature. `ParsePeople` keeps a
  name only from the entry's own title or keys (`namedBy`), that reads as a name (not a role, a
  group or a possessive "Einhasad's temple"). An entry naming somebody already in the cast is
  linked to them (`characters.lore_entry_id`) and never offered. The rest are `lore` ideas
  first in `CharacterService.Ideas`; `DraftFromLore` fleshes the entry out with the Conceive call
  (`ExistingCard` = the entry, the entry itself left out of the call's lore via `skipLore`,
  placed where the entry says when that is on the map, `lorePlace`), the user reviews it, and
  `AdoptFromLore` stores and links it; `DismissLorePerson` stops the offer. **Any entry can be
  made a character by hand** (the Lore screen's "Make a character", for people the pass missed):
  `lorePerson` reads any entry (named by its title, else its first key), refuses one a character
  holds (`LoreService.LoreHolders`, shown as "→ name"), and adopting marks it a person so its
  other entries go by that name. `LoreCharacter.svelte` is the draft-review-adopt panel for both
  screens.
  **A turn brings lore people into the cast when the story reaches them, by the user's wish**
  (`app/lorecast.go`, under the same switch). In `Send`, after the player's line and before the
  speaker pick, `castFromLore` takes the person entries nobody holds that the turn's activation
  brings in by a key (not constant, not meaning) and whose name is in the latest `growScan`
  messages (a card site keyed Monica as "Oh"), up to `maxLoreArrivals` (3) a turn; each is
  fleshed out (`draftLore`) and stored (`adoptLore`) with no review, then `cast.joined` gives the
  chat a passing note. A failed card is skipped (it comes on a later turn); Stop ends the turn.
  Mentioned is not here: they start where the entry says, and join the scene only if that is the
  scene's place. Deleting a character linked to a lore entry dismisses it
  (`store.DeleteCharacter`), so the next mention does not bring them back. Measured
  (`TestLiveLoreCast`): a turn naming two lore people and a goddess took 1m38s (two cards, two
  appearances, the reply); both joined, the one living at the tavern in the scene, and the reply
  used them. **Openings run it too, on their text** (`castFromLore`'s `seed`): `Begin` on the
  wish, before the setup call, then `bringLoreIn` puts whoever it named in the opening;
  `NewScene` on the title, pitch and newcomer names, before `growScene` (so a wish reads them as
  cast and a newcomer by their name is them), and they join through `choice.With`; narrating an
  arrival on the journey's pitch. **"Read the lorebooks now"** (`LoreService.ReadAll`, the Lore
  tab) reads every unread entry, places then people, reporting `lore.reading` (phase, left); it
  creates and draws nothing. An unreadable people answer reads its batch as nobody (as memory
  saves an empty window); places get two retries. `ReadStatus` says what is left and how many
  people are found but not cast. **The entry stays
  and is linked**: `sceneLoreSkip` leaves it out of `loreBlocks` while the character is present
  (their card says it), and it activates as before while they are away; so does any other entry
  the pass found about somebody of their name (books describe a person twice; `lorePeople`
  offers each name once). `ParsePeople` also refuses several people as one ("Grassy, Woody,
  Bricky", `several`). `TestLiveLorePeople` scores a known book and, with `IPG_LORE`, lists
  what a real World Info book gives: on a 399-entry book, ~80 of 104 right before the prompt
  named past-era legends and combat foes; on its misreads after, 33 of 35 (named robots and
  living villains count, by the prompt).
- **A world exports as one JSON archive, read and written from the live schema**
  (`store.ExportWorld` / `ImportWorld`, `archiveTables`). Every world table is listed with how
  its rows belong to the world and which columns are ids; import gives every row a fresh id
  (so an archive imports any number of times), keeps the seed, rebuilds `events_fts`, skips
  columns this version lacks and defaults the ones the archive lacks. Embeddings, tracker undo
  history, presets and settings are left out on purpose. **A migration that adds a table must
  add it to `archiveTables` or to the left-out list**, or `TestArchiveCoversEveryTable` fails.
  Connections are re-ordered on import to keep `a < b`.
- **Nothing reads the whole transcript.** The chat view carries the latest `viewWindow` (150)
  messages and `HasOlder`; the screen pages back with `ChatService.Older`. A turn loads the
  latest `loadWindow` (400), far more than a prompt holds. Anything that needs older messages
  reads them from the store: extraction (`MessagesAfter` the cursor, `MessagesBetween` for a
  dirty window, `MessagesBefore` for context), drafting a card from an old message, and the
  unread counts (`CountStoryAfter`). Do not reintroduce `WorldMessages` on a hot path. On the
  screen, older pages survive a fresh view only while the latest window has not moved; edits
  to an older message are patched in place (`ChatService.Message`).
- **Background steps report through a note, and the activity log shows them.** The background
  run wraps each step in `ChatService.step`, which puts an `ActivityEntry` in the context; a
  step fills it with `noted(ctx, ...)` when it did something (a code like "remembered" plus
  numbers, worded by the frontend as `activity.<code>`). Steps that did nothing leave no entry;
  failures and steps stopped by the user always do. The log is in memory, per world, capped at
  `activityCap`, and `activity.updated` tells the screen. New background work should run inside
  `step` and note what it did, rather than discarding its error.
- **One model queue for the whole app** (`app.modelQueue`, built once in `main.go`), not one
  per world: the server generates one reply at a time, so a second world's job would only
  wait inside the server. Every transcript write refuses with `ERR_BUSY` while it runs,
  because a generation in flight is reading the transcript.
- **Message indexes never rewind.** `worlds.message_counter` hands out `messages.idx`;
  deleting a message leaves a gap. Rolls (M5b) and presence (`scene_presence.joined_idx` /
  `left_idx`) are measured against it.
- **Presence and position move together.** A character present in a scene is at the scene's
  location (`characters.location_id`); one sent out goes offstage (NULL). Placing someone on
  the map where the scene is brings them in. `joinScene` / `leaveScene` in `app/scene.go` are
  the only way to change presence. A scene with no location (a chat begun before the map)
  leaves positions alone. Rejoining at the same message index reopens the old presence row,
  because the primary key includes `joined_idx`.
- **Travel ends the scene.** `ChatService.Travel` closes every presence, opens a scene at the
  destination, moves the player and chosen companions, brings in whoever lives there, advances
  the clock by the shortest path (`world.Distance`; unreachable costs no time) and writes a
  `system` line. Travelling from a scene with no location only sets its location. **History
  spans scenes** (`loadWindow`), so a journey never wipes context; ghosting thins it, and with
  `FreshScenes` on earlier scenes leave once memory covers them.
  No card greeting is posted on arriving. "Narrate the arrival" sends the narrator an empty
  turn; while the scene holds only the journey line, `reply` makes it a scene opening
  (`arrivalOf`, the pitch Travel keeps under `scene.pitch.<world>`, `genSceneOpening`), since a
  plain reply over a history ending at the old place kept describing the old place, and
  regenerating it reuses the pitch (`sceneOpeningOf`).
- **The clock is app state.** `worlds.clock` is minutes since 00:00 on day 1 (new worlds start
  at 08:00), with an optional `calendar_start` date. `world.At` breaks it down; the frontend
  only formats. Every message records the clock it was written at (`messages.clock`, -1 when
  older than the clock). The prompt gets it through the `trackers` marker ("[Story state]":
  time, place, who is here) and the location marker carries the description and the ways on.
- **Presence is history, not a flag.** Leaving and rejoining makes a second `scene_presence`
  row. Memory (M5) will derive event witnesses from these rows, so they are never overwritten.
- **Who answers:** an explicit addressee (clicked face, `@Name`, or `"narrator"`) wins and
  skips the pick, and addressing someone absent brings them into the scene. With nobody
  present it is the narrator. Otherwise one short grammar-constrained pick call
  (`prompt.BuildPick`), which falls back to the narrator on any failure.
- **Characters talk among themselves only when asked.** A normal turn is one reply. "Let them
  talk" (`ChatService.LetThemTalk`) chains up to `talkTurns` (3) replies among the characters
  present, each chosen by `prompt.BuildNext` from everyone but the last speaker, plus the
  player as "stop" unless the player spoke last; it stops on that, on a pending roll, or on
  Stop. When the narrator writes with carded characters present, `Input.narratorRule` (last
  in the prompt) forbids it their spoken lines and thoughts: they speak in their own turns.
- **A reply is cut where it starts speaking for somebody else.** `prompt.Cutoff` runs on the
  stream and stops it at the first line opening with another present name; stop sequences
  are capped at 4 for OpenAI-style servers and 16 for KoboldCpp. `CleanReply` also drops the
  speaker's own leading `Name:`.
- **The prompt is a preset walked in order** (`internal/preset` + `prompt.Build`). Markers
  are filled by the builder, history is budgeted newest-first by `llm.Estimate` (never one
  tokeniser round trip per line), in-chat blocks are injected at depth, and adjacent
  same-role messages are squashed because many local chat templates reject them.
- **The character anchor fights drift, and every preset has one.** A card's `core` is one
  line of who they are (role, defining traits, voice); empty, `prompt.CoreOf` derives it from
  the description's first sentence and the personality. The `charAnchor` marker (in-chat,
  depth 0, so after the history and before length/format/reminder) restates the speaker's core
  and every other present character's, or for the narrator who is who; impersonation has none.
  `Preset.Normalise` inserts it after the chat history when missing, so stored and imported
  presets get it on load; switched off, it stays off. The present cast and `{{core}}` use the
  same line. `TestLiveDrift` measures drift with a judge call; the user plays at high
  temperature by choice, so drift is fought with context, never with samplers.
- **An imported card is tidied by one model call** (`ChatService.TidyCard`, `prompt.BuildTidy`
  / `ParseTidy`, `app/tidy.go`), which the Cast screen calls after each `Import`. The
  description becomes labelled paragraphs (Who/Look/Tells/Wants/Intimacy) with **no length
  cap**, by the user's wish; a core, personality, roll tags and example lines (only when the
  card has none) fill their fields; outfit and inventory seed `character_state` when nothing
  tracks it yet; told episodes of the past become `origin = card` events (undated: stored at clock 0, they
  read "Day 1, night" in recall until `eventWhen` dropped their time) witnessed by the
  character alone; what the card says about the world (its scenario above all) becomes up to
  `MaxTidyLore` entries in a lorebook of its own, "From <name>'s card", and the scenario field
  is emptied. The replaced text is kept in `characters.original` (JSON, with the book's id) and
  `CharacterService.RestoreCard` puts it back and deletes the card's events and book (state
  stays). Deleting a character (`store.DeleteCharacter`) deletes the events they were the last
  witness of (nobody could recall them), keeps shared ones, and, when asked
  (`CharacterService.Delete(id, withLore)`; `CardLore` names the book for the confirmation),
  deletes the card's book. A failed or skipped tidy leaves the card as imported. **A card's scenario never
  reaches a prompt** (`toPromptChar` leaves it out, and the editor hides it): it is a card
  author's world, which the world description and lore replace, and it would only ever reach
  the model on that character's turns. The derived core (`firstSentence` via
  `proseFrom`) skips headings, rules, `a | b` tag rows and quoted lines.
- **A card of several characters becomes one character each** (`tidyGroup`, `prompt/split.go`).
  Before the tidy, one short call (`BuildSplit`/`ParseSplit`) classifies every named person as
  `plays` yes or no (in the story's scenes, or only backstory); explicit classification, not
  omission, is what keeps a card's past betrayers out. A card titled with one person's name
  alone (no "&"/"and"/",") is that person's card whatever the answer says. With two or more,
  the imported character takes the first name and the others are created with the card's
  text and portrait (someone already in the world is not made again); each gets a focused
  tidy (`TidyInput.Focus/Others`) with bonds to the rest, and only the first takes the world
  lore. A failed member keeps the card's text and is reported in `CardTidy.Untidied`. Any
  failure of the split call itself means a card of one. `TestLiveSplit` measures it.
- **Bonds are relationships a card sets up before the story, and the user wants them**
  (siblings, old friends, the player's maid; `characters.bonds`, `store.Bond`,
  `prompt/bonds.go`). Each is `{with, bond, closeness}`, where `with` is a name (matched by
  `prompt.SameName`, so the other card may come later) or `{{user}}`. The tidy extracts up to
  `MaxTidyBonds` and drops a card site's " - subtitle" from the name (`prompt.CardName`; both
  undone by `RestoreCard`); a bond toward the player seeds `character_state.closeness` (x2)
  when nothing tracks it yet. The speaker's card block lists all their bonds; the present
  cast shows only bonds between people who are here. Bonds are card data, never tracker
  state: the tracker's `relation` is toward the player only, and `ParseTracker` drops one
  that names someone else. Memory blocks are macro-expanded, since card events keep `{{user}}`.
- **Faces follow the tracked mood; the prompts never see them** (`character_expressions`,
  `messages.mood`, `frontend/src/lib/expression.ts`). A character may have a portrait per
  expression label, SillyTavern's 28 or any name (`expressionLabel`: the file name's stem), stored
  by `PortraitService.SetExpression` through `portrait.NormalizeExpression`, which crops a tall
  sprite square from the top and keeps a transparent one a PNG. Each pass records on every
  message it read the speaker's mood after it (`applyMoods`, undone with the pass through
  `MsgMoods`), so an old message keeps the face it was said with. Matching a mood to a label is
  presentation only and lives in the frontend (`faceFor`: the mood's words in order, the label
  itself, then the expression the word means, then the nearest one the character has; a
  negated word is skipped; nothing matched is the main portrait). A tall sprite is cropped to
  its head (`topSquare`). Cards often only *link* their expression pack (Chub's
  `extensions.chub.expressions`): import keeps the links (`characters.expression_links`) and the
  Expressions panel downloads them only when asked, one `FetchExpression` per label, through
  `app/fetch.go`, which follows https only and refuses at connect time any address on this
  machine or its network (the model server is on localhost; `publicIP` also refuses CGNAT and
  tailnets, NAT64 and other special-use ranges), with a timeout and a size cap. **Every image
  from outside goes through `portrait.decode`**, which refuses a declared size past `MaxSide`
  or `MaxPixels` before decoding (decoders allocate from the header, so a tiny file can ask
  for gigabytes) and turns a decoder panic into an unreadable image.
  Images a card carries (V3 PNG chunks, `.charx`) are stored at import; a ZIP pack goes
  through `SetExpressionsFromZip`; `FromCard` reads a card file again (links and images) for
  a character imported before. **The stage** (`Stage.svelte`, above the transcript) draws the
  present cast standing, visual-novel style, so every expression also keeps its whole sprite
  (`sprite` column, `portrait.NormalizeSprite`: fit in 1024px, transparency kept) and a
  character their main picture uncropped (`characters.stage_image`, kept by `keepStageImage`
  before `SetPortrait` bumps the version). Images from before migration 020 have no sprite; the
  panel offers to download them again. **A place may have a backdrop** (`locations.backdrop`,
  `app/backdrop.go`: from a file or an https link through the same guarded fetch, scaled by
  `portrait.NormalizeBackdrop` to fit 1920px, always JPEG), drawn behind the stage while the
  scene is there (the stage shows even with nobody present when there is one); set in the
  Map's side panel. Every stored picture goes out through `imageDataURL`, which trusts the
  stored type only if it is one the app writes: an archive could carry any text there.
- **Each character has a colour, hex only, and the prompts never see it** (`characters.colour`,
  `CharacterService.SetColour`, `frontend/src/lib/colour.ts`, `colours.svelte.ts`). The user
  may pick one; empty, the screen takes the most vivid hue of the portrait (`vividHue`, sampled
  once per portrait version on a canvas), else a hue from the name. Characters whose portraits
  are the same image (a split card's members) are spread evenly round the wheel from its hue
  in name order (`spreadHue`), so they never share a colour. Every colour is pulled
  into a lightness band that reads on the dark ground (`readable`) and shown on names (the
  transcript, the rail, Cast, the stage, where the speaker also stands in a pool of it) and on
  speech: a character's own quotes, and a narrator's quotes placed by `voices.ts` (a guess: a speech tag first, a nameless one such as "the dockworker bellows" leaving it uncoloured, then
  the first name of the nearest sentence before it in its paragraph, else a speech tag after
  it, else the last person named; the player is never a candidate). It
  reaches style attributes, so like palette colours it is `theme.NormalizeColor` on the way in
  and again on the way out of storage (an archive could carry anything).
- **Example worlds ship as specs, built on request** (`app/examples.go`,
  `internal/app/examples/<id>.json`, optional portraits in `examples/<id>/`). Not exported
  archives: a spec stays easy to edit and cannot drift with the schema. `WorldService.Examples`
  lists them and `AddExample` builds one as a new world with the store calls a tidied import
  makes: cards in the tidied shape (labels in English, "Look:" included), outfit and inventory
  as tracked state, the past as `origin = card` events only they hold, places with spots and
  ways, one lorebook, an unheard rumour, the start hour, and an opening wish under
  `opening.hint.<world>`, which `ChatView.OpeningHint` offers in the Begin panel until the
  story begins. The player is left to the user: **while the player still has the default name
  "You" (`ChatView.PlayerUnnamed`), the Begin panel asks for a name (required) and a line
  about them** (`CharacterService.NamePlayer`, which changes nothing else of the card), since
  every prompt names the player and "Write its opening for You" turned the story into second
  person and memory into "You llegó". A missing portrait file is skipped.
  A lore entry the place pass would take for a place the spec already draws under
  another name is marked `notAPlace` (read as no place): "Durnhal y los enanos" grew a "Durnhal"
  beside "Ruinas de Durnhal", and linking it to the place would hide it while the scene is there.
  `TestExamplesBuild` checks every spec; `TestLiveExampleWorld` plays the Spanish one.
- **A story opens with "Begin the story", never with a card greeting** (`ChatService.Begin`,
  `app/opening.go`, `prompt.OpeningNudge`). **Place and company are app state, decided before
  the narrator writes**: one grammar-constrained setup call (`prompt.BuildSetup`/`ParseSetup`)
  picks a map place (only when the scene has none) and up to `MaxSetupWith` of the cast;
  `setUpOpening` applies it with `locateScene` (shared with Travel from nowhere) and
  `joinScene`. An unusable answer falls back to where a chosen, or any, placed character is.
  Never leave this to the tracker pass: a small model reliably misses arrivals in an opening.
  The narrator then writes the first message through the normal pipeline (`genOpening`: no
  history, no roll) for the cast now present. With no history to scan, lore activation and
  memory recall look up `openingSeed` (world, place, player, present cores, the user's
  optional hint). The hint is kept
  under `opening.hint.<world>` so regenerating the opening (`isOpening`) keeps it, and the
  preview of an empty world with nobody addressed shows the opening. Cards still import
  `first_mes` and alternate greetings, but nothing uses them and the editor hides them. (There
  is no card export: a character leaves the app only inside a world archive.)
- **A scene can end without travel** (`app/newscene.go`, `prompt/scenes.go`, `NewScene.svelte`
  behind the scene bar's "End scene"). `SuggestScenes` makes one grammar-constrained call for
  one card per brief. **Go decides what each card is about; the model only dramatises it**
  (`app/scenehooks.go`, plan `C:\Users\denze\.claude\plans\scene-hooks.md`): left to its own
  ideas a small model wrote tableaux ("a priest alone at the altar watching incense smoke";
  `TestLiveSceneHooks`' judge scored 1.8 of 5 for specific and appealing, about 3.4 with hooks).
  The first brief is `follow` (with this scene's threads); the others are hooks
  (`sceneHookCands`: stalest open thread, the unheard rumour, a want, a bond toward the player,
  a miss rolled this scene with what came of it, an uncarded person the story keeps mentioning,
  someone away or never met), picked by score, of different kinds and people
  (`pickHooks`), each with only facts the player may know (`arcLook` with the player as viewer;
  summaries for "the story so far"; cast notes of mood and regard). The screen sends the keys
  of hooks already shown (`SceneRequest.Avoid`) so "New ideas" walks the story's material, and
  `Only` rerolls one card. **Each card also has a shape, the kind of scene, chosen in Go apart
  from its hook** (`app/scenevariety.go`, plan `C:\Users\denze\.claude\plans\scene-variety.md`):
  the user found every card a confrontation, since every brief and the craft rules asked for
  pressure. `prompt.SceneShapes` (cozy, romance, comedy, festivity, discovery, mystery, drama,
  action) each carry an ask (`shapeAsk`, "Shape: …" under the brief); `assignShapes` gives
  each hook a shape its kind fits (`shapeFits`: a miss is never cozy), unlike the panel's other
  cards (`SceneRequest.Shapes` on a reroll) and the shapes recent scene ends showed; follow
  has none. A mood chip (`SceneRequest.Mood`) gives every card, follow included, one shape and
  favours the hooks it fits. What full suggestions showed is recorded per scene end under
  `scene.shown.<world>`, and a hook shown at a recent earlier end loses score (`freshen`, with
  a little random jitter, so the hook order is partly chance); places no scene has been set at
  are hooks too (`HookPlace`). The craft rules ask for "a reason to care" and a last beat the
  player wants to answer (an invitation as well as a threat). With too few hooks, the old fixed directions
  (`prompt.SceneDirections`, fixed because a small model asked for three ideas writes one three
  times) fill in, and old captures (no `Briefs`) parse as before. The prompt is craft first
  (mid-action, one concrete detail, a stake, the last sentence a beat the player must answer,
  only follow may stay where and when the scene ended). Each card is an emoji,
  title and pitch, its `Hook`, **plus app state**: a map place (here first), hours passed
  (capped at `MaxSceneHours`) and up to `MaxSceneWith` of the cast, and, only when the wish asks
  or the story needs it, a `newPlace` (name, about, the listed place it is near, minutes) and up
  to `MaxCardNewcomers` newcomers (name, idea; people the story mentions with no card,
  `SceneCardsInput.Mentioned`, keep their names). It changes nothing; the screen can drop a
  card's new place or newcomer and toggle who of the cast comes. **"Just begin" with a wish reads it** (`ReadWish`: one
  `BuildSceneWish`/`ParseSceneWish` call, capture purpose `scenewish`, into place, new place,
  and `MaxWishNewcomers` newcomers; the player's chosen time stays, **and so does the company
  they pick on the panel** (present cast pre-ticked), plus anyone of the cast the wish names
  (`wishCompany`, by Go, whatever the model's `with` says: it dropped named people);
  the model copies `where` from the wish in its own words and **Go decides whether it is on the
  map** (`resolveWhere`: a full or shortened listed name is that place, anything else is new),
  because asked to pick a listed place before saying whether one is new, a small model picks
  here and writes null); both scene calls see the map's ways with compass directions
  (`SceneWay`), and a new place carries a `dir` that `world.Place` leans towards;
  an unusable reading, or no wish, keeps here with everyone present. Before the scene starts,
  `growScene` (`app/scenegrowth.go`) draws a new place beside the one it is near
  (`addScenePlace`: an existing place or lore entry by that name is used instead; no
  `origin_msg`, so nothing ungrows it; `map.updated`), and invents each newcomer with the
  Conceive call (`conceiveIn`, idea plus pitch plus what the player witnessed of them) and
  stores them (`storeConceived`) so they join; their appearance is drafted after the opening.
  The narrator never moves the scene or brings people: that is all app state.
  `NewScene` applies a card or the player's own wish like Travel: `StartScene`, the clock (hours plus any journey), the player,
  the named cast join, the unnamed present leave (offstage when the scene stays, behind when it
  moves), residents of a new place meet them; a `system` line ("A new scene begins: …") marks
  it, then the narrator writes the opening over the history (`genSceneOpening`,
  `prompt.SceneNudge`). The pitch is kept under `scene.pitch.<world>` with the scene id, so
  regenerating that opening (`sceneOpeningOf`) reuses it. The background run after it
  remembers the ended scene and runs meanwhile, as after travel.
- **The chat screen shows the open scene only; the prompt does not** (M14; `app/scenetrail.go`,
  `store/scenetrail.go`, `SceneTrail.svelte`). `ChatView.Messages`/`HasOlder` are the open
  scene's (`LatestSceneMessages`), `Started` says the world has any message (the Begin panel
  depends on it, not on an empty scene) and `Previous` is the scene before, with its summary
  or its last `previousTail` story lines, for the "Previously" card. `ChatService.Scenes`
  lists scenes with messages (`N`, title, place, start clock, summary and `SummaryState`:
  open, ready, pending, short, skipped), and `Older(world, scene, …)` pages one scene ("" is
  the open one) for the live transcript and the read-only reader alike. **This is
  presentation only**: a turn's history still spans scenes (`loadWindow`) unless
  `FreshScenes` is on (see memory). `scenes.title` keeps the
  title card's title (`announceScene`). The reader shows no tools, hides the composer and
  stage, and blocks every shortcut but Esc, so nothing acts on the live scene unseen.
- **A new scene gets a title card, which the prompts never see** (`app/titlecard.go`,
  `TitleCard.svelte`). The opening (`Begin`), `Travel` and `NewScene` emit `scene.started`
  (`SceneStarted`: kind, the card's title, place, minutes passed, clock) as soon as the scene
  is set up, before the narrator writes; the chat shows the card over the stage (on a strip of
  its own while the stage is hidden or empty) for a few seconds and reloads the view at once,
  so the new place and company are up while the opening streams. Nothing is stored for it.
- **Presets are global, stored whole as JSON, and the active one drives every generation.**
  The built-in (`preset.Default`, version `preset.BuiltinVersion`) is seeded on first use as an
  ordinary editable preset; bump the version whenever `Default` changes so stored copies show
  as outdated. `Preset.Normalise` enforces pick-one groups and a chat-history marker on every
  save. A broken preset row falls back to the built-in rather than failing a turn.
- **ST import carries what the app can run and says what it cannot** (`preset.Import`):
  prompt order (character 100001), sections from `══` headings, groups from `[PICK 1: X]`
  and the `↓`/`↑` pairs, samplers, continue/impersonation prompts. The reply length is capped
  at 1200 and the preset's context size is ignored. ST variable macros (`setvar`/`getvar`/`if`)
  are **not** run, by decision; affected blocks are reported as a warning. The app's own
  markers are inserted before the chat history.
- **The *narration* / "dialogue" format is applied by Go, not trusted to the model.** While the
  active preset's `formatting` block is on, `prompt.FormatProse` wraps narration left outside
  asterisks and quotes in `*…*` (one span per paragraph, joined to an adjacent action) and
  lifts quoted speech out of action spans (`*He says* "no" *and leaves.*`), after
  `CleanReply`; a continuation is formatted once joined to what it continues. It tokenises
  exactly as `frontend/src/lib/prose.ts` does, so keep the two in step. Lines opening with `[`
  (roll lines) are left alone, and formatting is idempotent. Small models drift into plain
  prose whatever the rule says, and each unformatted reply in the history pulls the next.
  Example dialogue is held to the same convention (`formatExample`, under `FormatsProse`):
  after a `Name:`, text with no quotes or asterisks is speech and gets quoted, anything else
  goes through `FormatProse`; the stored card stays SillyTavern-shaped. The tidy and the card
  drafter ask for examples that pair speech with the character's own body language
  (`exampleRule`), and keep their quotes.
- **Overused phrases are avoided per story generation, and nothing is stored for it**
  (`internal/slop`, `app/slop.go`, `slop.options`). `buildPlan` takes the user's list plus,
  with `Auto`, `slop.Repeats` over the latest `slop.Window` model replies (3-6 word phrases
  in two or more different replies; never one holding a cast, place, spot or way name or a
  capitalised word inside a sentence; one long repeated sentence gives one phrase).
  Recomputed every time from the history, so a ban decays as the repeats scroll out, and
  regenerate/edit/undo need no bookkeeping. **On KoboldCpp it is a real ban**:
  `ChatRequest.Extra["banned_tokens"]` (KoboldCpp reads it on `/v1/chat/completions` too,
  capped at 768, and matched ignoring case, measured on 1.124.2, so each phrase goes once).
  No note goes there, since naming a phrase can prime it.
  **Elsewhere** no ban field is sent (OpenAI-style servers may reject it); `Input.Avoid`
  (at most `maxAvoidNote`) rides with the anchor at depth 0, or in the trackers block with
  the anchor off. Structured calls never get a ban (it could break their JSON). The preview
  lists what is avoided; the trace records counts only. `llm.TestLiveBannedPhrases` checks
  the ban on a live KoboldCpp.
- **Reasoning is never story.** `<think>`-style blocks (and `reasoning_content` deltas) are split
  off while streaming (`prompt.ThinkFilter`, `SplitThink`), stored in `messages.reasoning`,
  shown collapsed, and never sent back to the model.
- **The preview is the real builder.** `ChatService.Preview` and every generation go through
  `buildPlan`, so the preview cannot drift from what is sent.
- **Every structured model call is replayable** (`internal/capture`, `app/capture.go`,
  `prompt/replay_test.go`). While the user has Settings → Debugging on (`debug.capture`, off
  by default), each call saves a JSON file under `%APPDATA%/ipg/captures/<world>/<purpose>/`
  holding the parser's input, the raw answer and what it was parsed to (`ChatService.capture`,
  written in the background, never failing a call; `DefaultKeep` per world and purpose). The
  files hold the story: they never go in the DB or an archive. A new structured call must
  capture (after its Parse, with its own purpose in `capture.Purposes`) and its input type
  must round-trip through JSON (`TestParserInputsRoundTripThroughJSON`). A reply is finished by
  `prompt.FinishReply` (think split, roll marker, `CleanReply`/`Cutoff`, `FormatProse`), which
  is what a reply capture replays. The user flags a wrong answer from the Activity tab
  (`FlagCapture`, by `ActivityEntry.Capture`/`MsgIdx`) or a reply's tools (`FlagReply`, found
  by the message's text); flagged copies go to `captures/flagged/`. `TestReplay` replays
  `internal/prompt/testdata/replay/` always and the folder in `IPG_REPLAY` when set; a case
  with `want`/`absent` is curated and fails the test, the rest report changes
  (`-args -replay.strict` fails on them, `-replay.update` accepts them). **Every guard fix
  brings a curated case**: the misfire that prompted it, renamed as the user wishes before it
  is committed. **Release builds never capture**: `-tags production` makes `captureBuild`
  false (`capture_release.go`), so `SetCaptureDir` keeps no folder and the Settings section
  and flag buttons never show. `wails3 dev` and `DEV=true` builds have it, stamped with the
  commit through `-X ipg/internal/buildinfo.Commit` (the Windows Taskfile; Go's own VCS stamp
  is off there).
- **Image prompts are copied, never generated, and copying calls no model** (`internal/imgprompt`,
  `app/images.go`, `ImagePrompts.svelte`). The user makes images in
  InvokeAI on the same GPU once KoboldCpp is unloaded, so a prompt must be ready with no model
  server. The model writes one field per character, once: `characters.appearance`, the lasting
  look as tags (`prompt.BuildAppearance`/`ParseAppearance`, which drops clothing, expressions,
  framing, quality tags and the name), drafted by the import tidy when empty (`seedAppearance`,
  one more call; a failure costs only the appearance) or by "Draft" (`ChatService.DraftAppearance`).
  **The outfit in detail is a second image-only field** (`characters.outfit_tags`,
  `prompt.BuildOutfit`/`ParseOutfit`, capture purpose `outfit`), because the tracker's outfit is
  a short phrase on purpose (it rides in every story prompt). It records the tracked outfit it
  was written for (`outfit_from`); `CharacterPrompt` uses it only while the tracker still says
  that, else the tracked phrase, and reports `Stale` so the panel asks for a new draft
  (`ChatService.DraftOutfit`, or a hand edit through `ImageService.SaveOutfit`). The tidy seeds
  it with the appearance. Never feed it back into the tracker or the story.
  Everything else is `imgprompt.Build` in Go: the count tag, the appearance, the outfit, an
  expression's tags, and framing per kind (portrait, sprite, expressions, a place's
  backdrop lit for the clock). **Quality, safety, artist and style tags and the negative prompt
  are the user's, set in InvokeAI** (a style preset wraps the copied `{prompt}`), by the user's
  decision: the app writes no negative and has no image settings. Anima's conventions for the
  rest: count tag first, lowercase, spaces for underscores, **no weights** (Invoke's Compel and
  Anima's `(word:2)` differ). The expression set is one InvokeAI dynamic prompt
  (`{a|b|…}`, seed locked) or one line per label. Images come back through
  `PortraitService.AddExpressionImage`: the label from the file name if it is a known one, else
  from the prompt the tool wrote into the PNG (`cards.ImagePrompt`: `invokeai_metadata` or
  Forge's `parameters`, walked by hand under the card bounds) matched by `imgprompt.LabelOf`,
  which needs no expression's tag set inside another's (`TestExpressionSetsAreDistinct`); else
  the panel asks. The story prompts never see the appearance. The fake model in app tests
  answers appearance calls from `looks` and outfit calls from `outfits`, apart from `picks`.
- **A portrait is read only by a model that says it can see** (`app/portraitlook.go`,
  `prompt/portraitlook.go`). `llm.Info.Vision` comes from KoboldCpp's `/api/extra/version`
  (`"vision"`, true only with an mmproj loaded); any other server is asked through its
  `/v1/models` list, where OpenRouter declares each model's `architecture.input_modalities`
  (`"image"` means it sees; the configured model, or the only one listed). That answer is
  cached per client and model (`listedVision`; failures are not). Servers that say neither
  stay false, and images are never sent on a guess. `SettingsService.vision` asks the server afresh each
  time (`llm.Client.Vision`, never the probe cache: KoboldCpp may have restarted without its
  projector). `SettingsService.CanSee` gates the editor's "Read the
  portrait" button and the automatic reading after a portrait upload (skipped while the
  description has unsaved edits). `ChatService.ReadPortrait` sends the stage image (whole
  picture), else the portrait, as an `image_url` part (`llm.Message.Images`, marshalled as
  content parts only when present), and one call answers both looks: the description's
  "Look:" paragraph (`SpliceLook`: in place, else after "Who:", else at the end) and the
  appearance tags (`appearanceTags`, the same filter as `ParseAppearance`), merged with the
  current tags (kept unless the picture contradicts them). `ParsePortraitLook`
  drops sentences about the picture itself or what they wear. The old description is kept
  as `original` (`keepOriginal`), so `RestoreCard` undoes it. Captures (`portraitlook`) keep
  the messages without the image (`llm.WithoutImages`).
- **A map picture is read in sections, never whole, and only names and positions are trusted**
  (M15; `internal/mapread`, `prompt/mapread.go`, `app/mapimport.go`, `MapImport.svelte`).
  Measured on the user's map: the whole picture in one call comes back **invented** (made-up
  names in alphabetical order, repeated points); a section of `mapread.DefaultSide` (650) px
  reads right; links between places are guessed. So `MapImportService.ReadMap` cuts
  overlapping sections (`Tiles`), asks each for names and 0-1000 positions only
  (`BuildMapTile`; asking for links ran the answer out of tokens), rejects an answer that looks
  invented (`Suspicious`: three names on a point, or eight in alphabetical order) and reads it
  again in quarters, then `Merge` joins one label's readings (positions wander up to ~145 px
  between sections; a leading "The" is ignored; numbered series never merge; cut-short and
  cut-and-misread names merge **only when read near a cut side**, `cutNear`, or "Aden Castle"
  passes for a cut "Devastated Castle"; a spelling tie goes to words other places share) and
  flags doubts (`Edge`, `Single`, `Spelling`) for the review. Ways come from geometry
  (`Ways`: a relative neighbourhood graph, sparse like roads). **There is no sea check**: on
  the user's map no colour told sea from land, so the review marks ferries (twice the time).
  A read is kept in memory per world and picture hash, so Stop or a failed section resumes
  without re-reading; nothing is stored before `ApplyMapImport`, which links places already
  on the map and lore places (place name, title or key) by name, scales 1 map unit per picture
  pixel, and records itself for `UndoMapImport` (`MapView.ImportUndo`). Gated by
  `SettingsService.vision` like every vision feature. `prompt.TestLiveMapRead` reads a whole
  map (`IPG_MAP`, optional `IPG_MAP_TRUTH`) to tune the cut; no map picture or list of its
  names is committed. **The picture can stay under the map** (migration 029, `worlds.map_image`
  with the rectangle it covers; `MapService.SetMapBackground` puts one at one unit per pixel
  from the origin, where an import puts places); while it shows, the Map tab draws the
  review's look (small dots, outlined ways, names only where they matter). **Sea crossings
  are suggestions only** (`SuggestFerries`: each section drawn with its ways as numbered
  magenta lines, `mapread.DrawWays`, and the model names the ones that cross water):
  measured, it finds most island crossings but about half of what it flags is land, so the
  review confirms each one. **Places match lore entries** (`MatchLore` in the review,
  `MatchMapLore`/`ApplyLoreMatches` for a map): an exact title or key needs no model;
  otherwise `prompt.LoreCandidates` offers up to three entries by distinctive shared words and
  the model judges them in batches; it may only choose a spelling the entry uses, one entry
  links one place, and a place's own description is kept.
- **The vision extras suggest; the user keeps** (M16; `app/visionextras.go`, one prompt file
  each). All gated by `SettingsService.vision`, all capture without the image:
  `SuggestExpression` pre-fills an unlabelled expression's field (a grammar enum of the
  character's labels) and the user assigns it; `ReadBackdrop` suggests a description, indoors
  and spots for the Map panel's fields, saved as any edit (sentences about the picture or a
  viewer are dropped); `ReadPortraitOutfit` stores the detailed outfit tags and seeds the
  tracker's outfit only when nothing tracks it (`seedCardState`), like "Read the portrait";
  `FleshOut` sends the picture with the card (`withPicture`); `CheckExpressions` warns where an
  expression image differs from the appearance tags or its label and changes nothing.
- **A character can be invented from an idea; nothing is stored until it is adopted**
  (`app/conceive.go`, `prompt/conceive.go`, `NewCharacter.svelte`, `ConceivedReview.svelte`).
  `ChatService.Conceive` makes one call whose answer has the import tidy's shape plus a name
  and **no lore** (inventing somebody never writes world facts); the idea, an optional name,
  rolled traits, a map place and a bond go in, with the lore the idea activates
  (`loreBlocks` over a one-message seed, capped at `conceiveLoreRunes`) and the cast's cores.
  `ParseConceive` reuses `ParseTidy` (through `decodeObject`), drops a name already the cast's
  or the player's (the wished name wins when free), caps bonds at `MaxConceiveBonds` and strips
  an "(Importance: n)" copied into the past. `AdoptCharacter` writes the card with the tidy's
  own helpers (`seedCardState`, `addBackstory`), places them (`placeNew`: the scene's place
  joins them only with `bringIn`, since presence and position move together), then
  `seedAppearance`. No `original` is kept, so `RestoreCard` does not apply.
  **A thin card is fleshed out by the same call** (`app/fleshout.go`, the editor's "Flesh out"):
  `ConceiveInput.Existing` carries the card as facts to keep (the character is left out of the
  cast so their own name is free), with the user's optional hint as the way to take them
  further. Small models move a thin card's facts into the examples or the past, so
  `ParseConceive` carries any sentence of the old description or personality whose words the
  new description, personality and core no longer cover (`LostFacts`) into an "Also:" line.
  `ApplyFleshOut` keeps the replaced text as `original` (an import's original, if kept, stays
  the one), merges bonds (`mergeBonds`: theirs stay), seeds state only where empty and adds
  the past as card events, so `RestoreCard` undoes it all. **The player's own card can be
  fleshed out too** (`ExistingCard.Player`): the model describes them and never decides for
  them; their card is the description alone, so the personality is folded into it as a
  "Personality:" line, and core, examples and bonds with themselves are dropped. The review
  hides those fields and the interview for the player.
  **Ingredients are rolled in Go** (`internal/inspire`, `CharacterService.RollTraits`): six
  tables by row index; the screen shows `inspire.<table>.<row>` from the catalogs, the prompt
  reads Go's English (`Trait.Prompt`), and `inspire.Resolve` turns the screen's rows back
  into text, so the prompt never reads text the screen sent. Append rows, never reorder;
  `TestCatalogsCoverInspirationRows` checks every row has its English key. **Rows fit
  settings** (`Row.In`: fantasy, modern, scifi; empty fits any world): a world rolls for its
  setting (`InspireSetting`, kept under `inspire.setting.<world>`; until the user picks one,
  `inspire.Guess` reads it from the world's name and description by cue words, else "" for
  rows that fit any world). A locked row stays whatever the setting.
  **Sparks** (`SuggestCharacters`, `prompt/sparks.go`) are one call for three people in fixed
  directions (`SparkDirections`: belongs, bond, trouble), each with a place and a `with` as
  grammar enums (empty places listed first); it works before the story begins. It reads the
  lore two ways: the user's wish and traits activate entries as a turn does, sent whole (capped
  at `MaxSparkLoreText`), and every other entry of an enabled book goes by title and the gist
  of its first sentence (`LoreGist`), capped tightly (`maxSparkLore` entries, `maxSparkGist`
  each, `maxSparkGistTotal` in all, then titles alone) since it rides on every press.
  **Rework** (`app/refine.go`, `prompt/rework.go`) rewrites description, personality, core or
  examples by instruction, for a draft or a saved card (the editor marks it unsaved).
  **Interview** talks with the card as the screen holds it through the active preset with
  nothing of the story (no memory, trackers, positions, lore, place or rolls) and a short-answer
  nudge, streaming as `interview.stream`, never `chat.stream`; nothing is stored, and an
  answer can be kept as example dialogue. Capture purposes: `conceive`, `sparks`, `rework`.
  **People the story keeps mentioning** are counted (`app/roles.go`, plan
  `C:\Users\denze\.claude\plans\named-roles.md`): extraction's `notePeople` bumps
  `memory_suggestions.mentions` once per window, and records the scene in
  `suggestion_scenes`, for each uncarded person among its new people (suggested on first
  sight) and its events' characters (counted only once suggested). **Recurring is counted in
  scenes**: at `PromoteScenes` (2) it sets `nudged` and emits `cast.recurring`, which the chat
  shows once as a passing note opening `DraftCast`; three windows of one long scene never do.
  **Each new person has a kind** (`prompt.MentionKinds`: person, role, group, creature) and a
  role; `classifyMention` settles it in Go (a lowercase or role-named "person" is a role, a
  plural one a group, and `commonNoun` demotes "Innkeeper" when the window and the events only
  ever write "the innkeeper"). **Bands and creatures are suggested as lore, never as
  characters**: extraction lists them in a list of their own, `new_groups` (asked inside
  `new_people`, and even told to, the model never listed one; with its own slot it left it
  empty until a closing line of the user message asked), merged into `NewPeople` with kind
  `group`/`creature`; they are one suggestion per `prompt.LoreKey` (no article, either number),
  counted also when an event's text names them (`TextMentions`), never suggested once the
  lore has an entry by that title or key, and shown on the Memory screen from 2 scenes
  (`worthShowing`, which also hides role-only people below it). "Add to lore"
  (`MemoryService.AddSuggestedLore`) writes an entry (title, `LoreKeys` in both numbers, the
  note as content) into the book the screen names ("From the story"), made if missing.
  **A role-only person
  ("the innkeeper") is one suggestion per role and place** (no name; `location_id`), shown in
  Ideas and the scene hooks only from 2 scenes (`worthOffering`); a named mention with the
  same role at that place takes it over (`PersonMention.Takes`). **Measured on KoboldCpp
  (`TestLiveNamedRoles`): the model writes "the innkeeper" in an event's text but not in its
  characters**, and re-listed him as new with the role "runs the rusty anchor"; so extraction
  is shown the roles suggested here as "the innkeeper (no name yet)" (`ExtractInput.Unnamed`),
  a role-only suggestion also counts when an event's text speaks of it
  (`prompt.TextNamesRole`: the head word after an article, a Spanish contraction or a
  possessive), and a "role" that is a clause is dropped (`verbPhrase`). In Spanish
  (`TestLiveNamedRolesSpanish`) the model described the job in `new_people` ("dueño de el
  ancla oxidada") while every event said "el posadero", so `alignRoles` takes the events'
  word when it is the only unaccounted role. **Roles carry no English**: `RoleLabel` has no
  article, a role with its place is `prompt.RoleAt` ("posadero · El Ancla Oxidada"; `RoleHead`
  cuts at " · "), and the draft prompt writes the card in the story's language. Adopting one
  (`ChatService.DraftSuggested`/`AdoptSuggested`) has the model invent a name
  (`DraftInput.Role`, `ParseDraftFor` refuses the role or a taken name), stores the role with
  its place ("innkeeper · Rusty Anchor") and makes them a witness of the remembered chat
  events there that name the role (`rememberRole`; hand-edit-like, never undone). A scene
  card's newcomer that stands for a role is invented the same way (`roleNewcomer`).
  **`characters.role` is optional, empty by default, never the player's** (the editor hides it
  and `Update` clears it); a role holds at its place (`roleAt`: they are there, or the role
  names it), so "the innkeeper" there is them (`castByRole`, `whoIs`): extraction lists them as
  "Bram (the innkeeper)" (`KnownRoles`), notePeople never suggests the role again, recall puts
  the role in front of a query naming them (`withRoles`), `CoreOf` names the role, and
  "@innkeeper" addresses them (`people.ts`). `SameName` is unchanged. `DraftCharacter` also
  reads what the player witnessed of them from memory (`knownAbout`, shown to the model as
  "What the story has told of them before"). `CharacterService.Ideas` (no model call) lists
  those people, places nobody lives at and open threads naming nobody of the cast. **People
  are ranked by impact** (`impactOf`: the summed importance of the chat events about them, by
  name or, for a role, by role at their place), then scenes, then mentions, in Ideas, the
  scene hooks and the new scene's mentioned list. **An invented name starts with a letter Go
  rolls** (`nameInitial`, for drafts of a role and role newcomers): left alone the model named
  every innkeeper Bram.
- **The trace log records what the app did, never the story** (`internal/trace`,
  `app/trace.go`). JSON lines in `%APPDATA%/ipg/logs/ipg-YYYY-MM-DD.log` (a new part past
  `MaxFileBytes`, pruned past `KeepDays` and `MaxTotalBytes`), written by one goroutine that
  drops and counts rather than block; on in release builds too, with Settings → Logs ("Open
  logs folder", "Detailed log" = `debug.trace`, which turns on Debug events). **Fields are made
  only by trace's constructors, and none takes free text**: numbers, booleans, `Code(err)`
  (the apperr code, never `err.Error()`: `llm.send` puts the server's error body, which
  echoes the prompt, into the text), `ID` (store id shape, else `?`), `OneOf`/`Sizes` (a closed
  set), `Word` (an app-made code), `Host` (host:port only), `Caller` (the bound method, from
  the stack) and `Env` (the environment: startup and the probe only). `TestTraceGuard` enforces
  it (literal keys, named allowed lists, no `trace.Op(...)`, no `log/slog` outside trace, `Env`
  in its files only) and `TestTraceHoldsNoStory` plays a turn, a tracker pass and a server
  that echoes the prompt, then searches the file for the story. Hooked at the chokepoints:
  migrations, the probe, `modelQueue.run`/`runBackground`/`yield`/`clear`, `ChatService.step`
  (never the note's `Names`), every `llm` call (`ChatRequest.Purpose`, the capture purpose,
  is set at each call site and never sent; a caller's cut is not a failure), `generate`
  (`turn.plan` with block sizes by marker, other preset blocks as "preset"), every error a
  bound method returns (`TracedService`'s `MarshalError`), Wails' errors (their Go type only)
  and panics (stack and the value's type only; `repanic` in queue jobs). **Wails' own logger
  never goes to the file**: at Debug it writes every bound call's arguments and result. New
  traced work adds an `Op` constant and uses the constructors.
- **The version lives in `internal/buildinfo`** (`Version`, bumped with `build/config.yml`
  and the Windows assets; `TestBuildAssetsMatch` checks them). `Commit` is stamped by the
  Windows Taskfile in release and debug builds; `capture.AppVersion` reads it. Settings shows
  `buildinfo.String()`. A tag `v<Version>` runs `.github/workflows/release.yml`: tests, the
  per-user NSIS installer and a draft release whose notes are that version's section of
  `CHANGELOG.md`. `ci.yml` runs the Go and frontend tests on Windows.
- **An update backs the database up before migrating** (`store.backupBefore`: `VACUUM INTO`
  `backups/<name>-before-<NNN>.db` beside it, only when the database already has migrations,
  newest `keepBackups` kept). A failed backup stops startup rather than migrate unprotected.
- **Go returns error codes, never prose.** See `internal/apperr`; the frontend translates. Every
  code needs an `err.<CODE>` key in every catalog, and `internal/i18n` enforces it.

### Package map

```
internal/app       bound services: thin adapters, one package (unexported helpers such as
                   SettingsService.llmClient must not become frontend API: Wails binds
                   every exported method). Settings, Theme, World, Character,
                   Portrait, Preset, Chat (chatservice.go: view and edits; chatturn.go:
                   send, regenerate, continue, impersonate, preview, pick, generate;
                   scene.go: presence/position, travel, clock; trackers.go: the
                   tracker pass, undo, options, hand edits; memory.go: extraction,
                   embedding, ghosting, recall), Map (locations, connections,
                   placing characters; dice.go: settling rolls, ResolveRoll,
                   RollManual; meanwhile.go; lore.go: activation and LoreService),
                   Memory (the Memory screen: events, options,
                   debug query, suggestions; the work lives on ChatService).
internal/store     SQLite (modernc.org/sqlite, pure Go, FTS5 included); migrations/*.sql
                   embedded and applied in order. Never edit a migration a DB has run.
internal/llm       OpenAI-compatible client: Chat, ChatStream, Embed, Models, EmbedModels
                   (OpenRouter lists embedders apart, in /v1/embeddings/models), Probe,
                   TokenCount/Estimate, CloseJSON. Base URL accepted with or without /v1.
                   KoboldCpp extras (version, true context, tokeniser, GBNF) light up when
                   /api/extra/version answers; nothing else assumes KoboldCpp.
internal/preset    preset model (sections, pick-one groups), the built-in modules, ST import.
                   Pure.
internal/prompt    preset + cards + cast + history -> messages; macros (card macros,
                   comments, trim); speaker pick; character drafting; think splitting;
                   reply cleanup; the tracker pass (BuildTracker, ParseTracker,
                   ApplyItems, TrackerBlock) and its open threads (threads.go:
                   ThreadBlock, SimilarThread); extraction (BuildExtract, ParseExtract).
                   Pure.
internal/memory    RRF + re-rank, cosine/nearest, FTS5 query building, rendering of the
                   recall and recent blocks. Pure.
internal/lore      world-info activation and SillyTavern World Info / character_book
                   import. Pure.
internal/dice      2d6 bands, (seed, idx, ordinal) rolls, modifiers from difficulty and
                   capped strengths/weaknesses, odds, the roll marker and roll lines. Pure.
internal/inspire   the inspiration tables for a new character, rolled with no model. Pure.
internal/slop      repeated-phrase detection and the default list of stock phrases. Pure.
internal/session   the single work queue
internal/capture   kept model answers for the replay bench: records, the background writer,
                   pruning, flagging.
internal/cards     SillyTavern V2/V3 card parsing (the hostile-input surface; see its CLAUDE.md)
internal/world     story clock (At, Duration, calendar dates) and the map graph (Distances
                   by Dijkstra, Neighbours). Pure.
internal/theme     transcript palettes, hex-only validation. Pure.
internal/portrait  image normalisation. Pure.
internal/imgprompt image prompts for the user to copy (Anima's conventions), expression tags,
                   reading a label back from a finished image's prompt. Pure.
internal/trace     the story-free trace log: field constructors, the rotating file sink
internal/apperr    stable error codes
internal/secret    sealing API keys (DPAPI on Windows; plain elsewhere, unsupported)
internal/buildinfo the release version and the stamped commit
internal/i18n      only the test guarding the frontend catalogs
```

All planned packages exist. all pure with I/O behind
narrow interfaces.

## Commands

`task` is not on PATH; the Task runner is embedded in the Wails CLI. Run these from the repo root:

```
wails3 dev                             # Vite HMR on :9245 + Go rebuild on *.go change
wails3 task build DEV=true             # debug build -> bin/ipg.exe (has the replay bench)
wails3 task build                      # release build (-tags production; DEV defaults to false)
wails3 task common:generate:bindings   # regenerate frontend/bindings from Go services
go test ./internal/...                 # all Go tests (hermetic)
go build .                             # the backend alone
```

Frontend (from `frontend/`): `npm run check` (svelte-check), `npm run test` (node --test over
`src/**/*.test.ts`), and `npm run build`.

**Driving the real app with Playwright**: a debug build started with `IPG_DEVTOOLS_PORT=9222`
opens WebView2's DevTools port (`devtools_dev.go`; release builds never do), and Playwright
attaches with `connectOverCDP`. Wails' loader ignores `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS`.
Point `APPDATA` at a scratch folder to keep real worlds out of it, but keep the exe outside that
folder's root: WebView2's data goes to `%APPDATA%\<exe name>`, and if that is the exe itself
it fails with `8000ffff`. A plain `go build` lacks the manifest `.syso` and crashes on start.
The window resizes through the runtime (`POST /wails/runtime`, object 6, method 33 `SetSize`),
which ignores the minimum size: Wails enforces `MinWidth`/`MinHeight` only on dragging. The window's
size and maximised state are kept in the `window.state` setting (`window.go`), so close the app
gracefully (`taskkill` without `/F`) to test it.

**Do not run `go build ./...`, `go test ./...` or `gofmt -w .`.** `build/ios` is stock Wails
scaffolding behind `//go:build ios`, so the first two fail and gofmt reformats it. Format with
explicit paths: `gofmt -w main.go internal/`.

Live tests are gated on `IPG_LLM_URL` and skip when it is unset
(`IPG_LLM_URL=http://localhost:5001 go test ./internal/llm/ -run Live -v`). `IPG_LLM_KEY`,
`IPG_LLM_MODEL` and `IPG_LLM_EMBED_MODEL` are optional, for hosted endpoints.

## Architecture

**Go → JS bridge.** `main.go` constructs `application.New` with a `Services` list. Every exported
method on a registered service becomes callable from the frontend through generated TS in
`frontend/bindings/ipg/`. Those files are generated and committed; **never hand-edit them**.
Bindings regenerate as a build dependency of `wails3 task build`. Go nil slices arrive as `null`,
so call sites use `?? []`.

**Expected failures are returned as data, not errors** (`ConnectionStatus.errorCode`). Reserve Go
`error` returns for cases the user cannot act on. They reach JS as exceptions whose message
carries the code, and `frontend/src/lib/errors.ts` extracts it.

**Services start in registration order and shut down in reverse.** Settings is first, because it
owns the model client the services added later borrow.

**Asset embedding.** `//go:embed all:frontend/dist` in `main.go`, which is why `main.go` must stay
at the root. The Taskfile builds the frontend before the Go build.

## Gotchas

- **Python on Windows writes CRLF in text mode.** Pass `newline='\n'` when rewriting files from a
  script, or `gofmt -l` will flag every Go file you touched.
- `frontend/.npmrc` sets `minimum-release-age=10080`. npm ignores it; pnpm and bun honour it.
- A stray `wails_windows_<arch>.syso` left by an interrupted build gets linked into the next one.
- Vite port 9245 is `strictPort` on both sides.
- `store.Open` sets `SetMaxOpenConns(1)`: background extraction and a turn share one connection.
- `bin/ipg.exe` cannot be replaced while the app is running.
- The `-race` detector needs cgo, and there is no gcc here. Use `-count=N` for concurrency tests.
- KoboldCpp SSE frames carry multi-token chunks. Never count callbacks as tokens.
- The app icon is drawn by `tools/appicon/main.go` (standard library, `//go:build ignore`); its header
  has the commands that regenerate `build/appicon.png`, the `.ico`/`.icns` and the favicon.
