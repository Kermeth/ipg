# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Repository state

The repository root is a **Wails 3 (v3.0.0-beta.10) desktop app** with a Go backend and a
Svelte 5 + TypeScript + Vite frontend, tracking `origin` at https://github.com/Kermeth/ipg.git.
It is developed on **both Windows and Linux** (see Commands); releases and CI are Windows only.

**Branches follow gitflow, kept light:**

- `main` holds released code only; every release is a `v<Version>` tag on it. It stays GitHub's
  default branch, so visitors and people building from source get the released app.
- `develop` is where the next release gathers. Work happens on `feature/<name>`, branched off
  `develop`, and goes back **through a pull request into `develop`**, never a local merge: the repo
  is public, and CI must pass before the merge. Merge with a merge commit, which keeps the branch's
  commits. Only a typo or a small docs change goes straight to `develop`.
- Before pushing, check the diff for private data (keys, personal paths, text from real stories):
  a pushed branch is public. Fill in the pull request template, and say what was not tried.
- `release/<version>`, off `develop`: the version bump, the changelog and last fixes only. A pull
  request takes it into `main`; tag there, then merge `main` back into `develop`.
- `hotfix/<version>`, off `main`: an urgent fix to the released app. Same ending as a release.
- GitHub reads the issue forms, the pull request template and `dependabot.yml` from `main`, so a
  change to those takes effect at the next release.

`main` was rebuilt from scratch on the `rewrite` branch, which `main` was fast-forwarded to after
commit `09aafe7`. Before that, `main` held an agentic TTRPG engine (dice, tags, Director,
chronicler); nothing from it is carried over unless named below. To look for an old pattern,
check `git show 5905ed9:<path>` (the old app's last commit) before reinventing it.

The new app is **memory-first roleplay on any OpenAI-compatible endpoint**, local-first with
KoboldCpp. In short:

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

**Plans** are in `~/.claude/plans/` **on the Windows machine only** (`%USERPROFILE%\.claude\plans`);
on Linux they are not available, so rely on this file, `docs/design/` and the code. The master
plan is `hello-claude-i-would-deep-muffin.md`; read it before non-trivial work when you can.

Milestones M0–M21 are all **done**: M0 scaffold, M1 `internal/llm`, M2 world/cast/chat, M3
modular preset, M4 map and scene, M4b tracker pass, M5 memory, M5b dice, M6 meanwhile and lore,
M7 polish, M8 open threads (`open-threads.md`), M9 spatial positions (`spatial-positions.md`),
M10a replay bench (`replay-bench.md`), M10b scene summaries (`scene-summaries.md`), M11 image
prompts (`image-prompts.md`), M12 character ideas (`character-ideas.md`), M13 character arcs
(`character-arcs.md`), M14 scene trail (`scene-trail.md`), M15 map from an image and M16 vision
extras (`vision.md`), M17 trace log (`trace-log.md`), M18a anti-slop and M18b garments
(`anti-slop-and-garments.md`), M19 recall bench (`recall-eval.md`), M20 fresh-context scene
starts (`fresh-scenes.md`), M21 characters from lorebooks (`lore-characters.md`). Also planned
apart: `scene-hooks.md`, `scene-variety.md`, `named-roles.md`.

**The user plays with 16k context on a local model, wants no HUD visuals, and wants trackers
(time, scene, wardrobe/inventory, relationships/mood) to be app state, never text the model
writes.** Their SillyTavern preset (Sola V3 Flame, ~22k tokens of instructions) is inspiration
only. Budget at 16k: reply ~700, preset ~2k, card+cast ~1.2k, trackers ~300, recall ~1.2k,
recent events ~700, lore ~600, history ~9k.

### Design docs

Each feature's full rules, reasons and measurements are in `docs/design/`. **Read the topic's
file before changing that area**; the one-line rules below are what must never break.

| File | Covers |
|---|---|
| `llm.md` | provider errors, structured output, the API key, connection profiles, reasoning |
| `dice.md` | roll markers, player and NPC rolls, attempt reminders |
| `trackers.md` | the tracker pass and undo, garments, open threads, positions, spots, ways |
| `memory.md` | extraction windows, recall, the recall bench, fresh scenes, summaries, arcs, meanwhile |
| `knowledge-scope.md` | what each writer (NPC, player, narrator) may see in a story prompt |
| `offstage.md` | off-screen actions: private goals, ordinary updates, social follow-ups |
| `world.md` | lore activation, the map growing from lore, lore people, travel, clock, openings, new scenes, scene trail, title cards, example worlds |
| `prompt.md` | who answers, talk among themselves, cutoff, the preset walk, the anchor, ST import, formatting, slop |
| `characters.md` | the import tidy, group cards, bonds, colours, conceive / flesh out / sparks / roles |
| `images.md` | expressions and the stage, image prompts, portrait reading, map reading, vision extras |
| `infra.md` | background work, archives, the activity log, captures and replay, the trace log, version, backups |
| `experiments.md` | what was tried for reply accuracy and not built, with the numbers |
| `npc-simulation.md` | the measurements behind `offstage.md` and the reunion line |
| `grounding-evaluation.md` | the benchmark for who did what and where things are |
| `intelligence-evaluation.md` | the benchmark for short in-character decisions |

`<config>` below is the app's config folder: `os.UserConfigDir()/ipg`, so `%APPDATA%\ipg` on
Windows and `~/.config/ipg` on Linux.

### Load-bearing constraints

**Kept here in full:**

- **The database file is `<config>/ipg-rp.db`, not `ipg.db`.** `ipg.db` belongs to the old app,
  and its `schema_migrations` already records versions 1–31, so this schema's `001` would be
  skipped as "applied". Never point the two apps at one file.
- **One local model generates one reply at a time.** Model calls per turn are a budget.
  Background work (extraction, meanwhile) runs only while idle, one bounded job at a time, through
  `internal/session.Queue`, which **refuses** a second job rather than queueing it. Never wait for
  user input inside a queue job: a pending player roll is a row, not a blocked goroutine.
- **One model queue for the whole app** (`app.modelQueue`, built once in `main.go`), not one
  per world: the server generates one reply at a time, so a second world's job would only
  wait inside the server. Every transcript write refuses with `ERR_BUSY` while it runs,
  because a generation in flight is reading the transcript.
- **`apperr.Wrap` returns `error`, and `codedStorageErr(nil)` is nil.** A typed nil `*Error`
  converted to `error` is non-nil; `return codedStorageErr(st.Write(...))` once reported
  successful writes as failures.
- **Go returns error codes, never prose.** See `internal/apperr`; the frontend translates. Every
  code needs an `err.<CODE>` key in every catalog, and `internal/i18n` enforces it.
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
- **Nothing reads the whole transcript** but a search or a save the user asked for
  (`app/search.go`). The chat view carries the latest `viewWindow` (150)
  messages and `HasOlder`; the screen pages back with `ChatService.Older`. A turn loads the
  latest `loadWindow` (400), far more than a prompt holds. Anything that needs older messages
  reads them from the store: extraction (`MessagesAfter` the cursor, `MessagesBetween` for a
  dirty window, `MessagesBefore` for context), drafting a card from an old message, and the
  unread counts (`CountStoryAfter`). Do not reintroduce `WorldMessages` on a hot path. On the
  screen, older pages survive a fresh view only while the latest window has not moved; edits
  to an older message are patched in place (`ChatService.Message`).
- **Message indexes never rewind.** `worlds.message_counter` hands out `messages.idx`;
  deleting a message leaves a gap. Rolls (M5b) and presence (`scene_presence.joined_idx` /
  `left_idx`) are measured against it.
- **Presence and position move together.** A character present in a scene is at the scene's
  location (`characters.location_id`); one sent out goes offstage (NULL). Placing someone on
  the map where the scene is brings them in. `joinScene` / `leaveScene` in `app/scene.go` are
  the only way to change presence. A scene with no location (a chat begun before the map)
  leaves positions alone. Rejoining at the same message index reopens the old presence row,
  because the primary key includes `joined_idx`.
- **Presence is history, not a flag.** Leaving and rejoining makes a second `scene_presence`
  row. Memory derives event witnesses from these rows, so they are never overwritten.
- **The preview is the real builder.** `ChatService.Preview` and every generation go through
  `buildPlan`, so the preview cannot drift from what is sent.

**In brief; the full rule is in the named file:**

- **Structured model output is untrusted text** (`llm.md`), whatever grammar or
  `response_format` was sent: GBNF failures on KoboldCpp are silent. Parse tolerantly
  (`prompt/loose.go`, `llm.CloseJSON`); off KoboldCpp every structured call also states its
  answer shape, since the grammar binds nothing there.
- **A provider's failure keeps its status and message** (`llm.md`, `llm/providererr.go`);
  OpenRouter can fail with HTTP 200. The trace gets the status number only.
- **The API key is write-only from the UI and sealed before it is stored** (`llm.md`,
  `internal/secret`). Never log, capture or export a key. Sealing is DPAPI on Windows and the
  desktop keyring on Linux; **with no keyring the key stays plain text and Settings says so**
  (`Settings.KeyStorage`). Tests never touch the real keyring (`secret.UseMemoryKeyring`).
- **Connection profiles are a quick switch** (`llm.md`, `app/profiles.go`); the `llm.*` keys
  stay the live connection everything reads.
- **Reasoning is never story** (`llm.md`): think blocks are split off, stored apart, never
  sent back.
- **Go rolls the dice; the model only asks** (`dice.md`). Rolls derive from
  `(world seed, message idx, roll ordinal)`, so a regenerated swipe rolls the same dice. One
  roll per generation; a player's roll ends the turn as a `pending_rolls` row; any other
  transcript write clears it.
- **Background work gives way; it is never refused and never waited on** (`infra.md`).
  Foreground work and transcript writes cancel it. Tests that queue fake model answers turn
  automatic tracking off, or the background pass eats them.
- **Background steps run inside `ChatService.step` and report through `noted`** (`infra.md`);
  new background work does the same rather than discarding its error.
- **A migration that adds a table must add it to `archiveTables` or the left-out list**
  (`infra.md`), or `TestArchiveCoversEveryTable` fails. Never edit a migration a DB has run.
- **Every structured model call is replayable** (`infra.md`): a new one must capture with its
  own purpose, its input must round-trip through JSON, and **every guard fix brings a curated
  replay case**. Release builds never capture.
- **The trace log never records the story** (`infra.md`): fields come only from `trace`'s
  constructors, never free text or `err.Error()`; `TestTraceGuard` enforces it.
- **The version lives in `internal/buildinfo`** and is bumped with `build/config.yml` and the
  Windows assets (`infra.md`). **An update backs the database up before migrating.**
- **A restore happens at the next start, before `store.Open`; one app runs per database; the
  recovery screen has only `BackupService`** (`infra.md`, `instance.go`).
- **The new-version check is off until the user says
  yes** (`infra.md`, `app/updates.go`).
- **A deleted message is hidden first and deleted after the Undo time** (`infra.md`): chat calls
  on the transcript await `finishRemoval`.
- **Trackers are deltas applied by Go, and the latest pass is undoable** (`trackers.md`).
  Every pass records a row, even an empty one; hand edits are not passes and are never undone.
  Garments, threads, positions and spots are all tracker state and follow the same rules.
- **Positions and "off" / "open" garments hold for one presence / scene, hidden by stamps,
  never by writes** (`trackers.md`). The absent cast is named, never located.
- **Memory is windows of events, witness-scoped** (`memory.md`). Windows never cross scenes
  nor a change of presence; the extractor may only narrow witnesses.
- **Recall runs on every generation inside `buildPlan`; run the recall bench after any change
  to recall** (`memory.md`, `TestRecallEval`).
- **Summaries, arcs and reflections never tell anyone what they did not witness**
  (`memory.md`). Stale summaries are deleted, never patched. Characters grow beside their cards,
  never in them; nothing about the player changes without a click.
- **Meanwhile runs once per scene and never moves anyone into the player's location**
  (`memory.md`).
- **An off-screen update sees only what its readers witnessed, and Go checks its answer**
  (`offstage.md`): a private goal yields at most one event, witnessed by its owner alone.
- **A story prompt holds only what its writer can know** (`knowledge-scope.md`): an NPC never
  gets the journal, or anyone else's inventory, mood or opinions. A new source of facts in
  `buildPlan` must be scoped by writer; `TestStoryStateByViewer` checks the final request.
- **Lore activates per book; one query embedding serves the whole turn** (`world.md`).
- **The map grows from lore with no model call per turn; a place the user deleted never grows
  back** (`world.md`). Lorebook people join as cast only when the story names them.
- **A place may hold places, and a room is a place** (`world.md`, `app/placelabels.go`): models
  read and write labelled names ("Kitchen (Apartment)"), never stored; look places up with
  `findPlace`, and list them with `listedPlaces`. Naming a nearby place, or saying you go to any other, offers a move, never makes one.
  Places invented from an idea are reviewed before they are stored, and Go makes every room reachable.
- **Travel ends the scene; the clock is app state** (`world.md`). Place and company of an
  opening or new scene are app state decided before the narrator writes; the narrator never
  moves the scene or brings people.
- **Go decides what a scene card is about and its shape; the model only dramatises it**
  (`world.md`).
- **The chat screen shows the open scene only; the prompt does not** (`world.md`); title cards
  never reach a prompt.
- **Who answers, and characters talk among themselves only when asked** (`prompt.md`). A reply
  is cut where it starts speaking for somebody else.
- **The prompt is a preset walked in order; every preset has a character anchor**
  (`prompt.md`). Bump `preset.BuiltinVersion` whenever `preset.Default` changes. Drift is
  fought with context, never with samplers.
- **Off KoboldCpp a story request ends on a user turn, and prefill is KoboldCpp only**
  (`prompt.md`): Gemini behind OpenRouter refuses a request ending on the model's turn.
- **The *narration* / "dialogue" format is applied by Go** (`prompt.md`, `prompt.FormatProse`),
  tokenised exactly as `frontend/src/lib/prose.ts`: keep the two in step.
- **World rules are always sent, after the history, and must say that an allowed act succeeds**
  (`prompt.md`, `prompt/worldrules.go`); run `TestLiveWorldRules` after changing their wording.
- **Overused phrases are banned per generation, never stored** (`prompt.md`); structured calls
  never get a ban.
- **An imported card is tidied by one model call; a group card becomes one character each**
  (`characters.md`). A card's scenario never reaches a prompt. `RestoreCard` undoes a tidy.
- **Bonds are card data, never tracker state** (`characters.md`).
- **Colours are hex only and normalised on the way in and out of storage; the prompts never
  see them** (`characters.md`).
- **A character invented from an idea is stored only when adopted** (`characters.md`).
  Inspiration rows: append, never reorder.
- **Faces follow the tracked mood; the prompts never see them** (`images.md`). **Every image
  from outside goes through `portrait.decode`** and every fetch through `app/fetch.go`
  (https only, no local or private addresses).
- **Image prompts are copied, never generated** (`images.md`). The appearance and outfit tags
  never feed back into the tracker or the story.
- **Vision features run only when the server says it can see; images are never sent on a
  guess** (`images.md`). A map picture is read in sections, never whole.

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
internal/mapread   reading a map picture: overlapping sections, merging their readings,
                   and spotting invented answers. Pure.
internal/trace     the story-free trace log: field constructors, the rotating file sink
internal/apperr    stable error codes
internal/secret    sealing API keys (DPAPI on Windows; the Secret Service keyring on Linux;
                   plain text where neither is available)
internal/buildinfo the release version and the stamped commit
internal/i18n      only the test guarding the frontend catalogs
```

All planned packages exist. all pure with I/O behind

## Commands

`task` is not on PATH; the Task runner is embedded in the Wails CLI. Run these from the repo root
on either platform:

```
wails3 dev                             # Vite HMR on :9245 + Go rebuild on *.go change
wails3 task build DEV=true             # debug build -> bin/ipg (.exe on Windows; has the replay bench)
wails3 task build                      # release build (-tags production; DEV defaults to false)
wails3 task common:generate:bindings   # regenerate frontend/bindings from Go services
go test ./internal/...                 # all Go tests (hermetic)
go build .                             # the backend alone
```

Frontend (from `frontend/`): `npm run check` (svelte-check), `npm run test` (node --test over
`src/**/*.test.ts`), and `npm run build`.

**Do not run `go build ./...`, `go test ./...` or `gofmt -w .`.** `build/ios` is stock Wails
scaffolding behind `//go:build ios`, so the first two fail and gofmt reformats it. Format with
explicit paths: `gofmt -w main.go internal/`.

Live tests are gated on `IPG_LLM_URL` and skip when it is unset
(`IPG_LLM_URL=http://localhost:5001 go test ./internal/llm/ -run Live -v`). `IPG_LLM_KEY`,
`IPG_LLM_MODEL` and `IPG_LLM_EMBED_MODEL` are optional, for hosted endpoints.

### Windows

- Releases, installers (NSIS) and CI (`ci.yml`, `release.yml`) run on Windows only.
- Only the Windows Taskfile stamps the commit into `buildinfo.Commit`.
- A plain `go build` lacks the manifest `.syso` and crashes on start; build through `wails3 task`.
- `bin/ipg.exe` cannot be replaced while the app is running.
- **Python writes CRLF in text mode.** Pass `newline='\n'` when rewriting files from a script,
  or `gofmt -l` will flag every Go file you touched.
- A stray `wails_windows_<arch>.syso` left by an interrupted build gets linked into the next one.
- **Driving the real app with Playwright**: a debug build started with `IPG_DEVTOOLS_PORT=9222`
  opens WebView2's DevTools port (`devtools_dev.go`; release builds never do), and Playwright
  attaches with `connectOverCDP`. Wails' loader ignores `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS`.
  Point `APPDATA` at a scratch folder to keep real worlds out of it, but keep the exe outside
  that folder's root: WebView2's data goes to `%APPDATA%\<exe name>`, and if that is the exe
  itself it fails with `8000ffff`. The window resizes through the runtime (`POST /wails/runtime`,
  object 6, method 33 `SetSize`), which ignores the minimum size: Wails enforces
  `MinWidth`/`MinHeight` only on dragging. The window's size and maximised state are kept in the
  `window.state` setting (`window.go`), so close the app gracefully (`taskkill` without `/F`) to
  test it.

### Linux

- Go, `wails3` and Node may not be installed; check `which go wails3 node` before running
  commands, and say so rather than guess at results.
- The app uses WebKitGTK, not WebView2: the Playwright route above does not apply.
- API keys are sealed with a key kept in the desktop keyring (`internal/secret/keyring_linux.go`,
  the freedesktop Secret Service over D-Bus; oo7 on this machine). With no keyring, or its unlock
  prompt dismissed, they stay plain text in the settings table, Settings warns, and the trace's
  `secret.keys` line says why. `IPG_KEYRING_LIVE=1 go test ./internal/secret/ -run Live` tests
  the real keyring under its own item, removed afterwards.
- `wails3 task build` on Linux regenerates `build/windows/icon.ico` and `build/darwin/icons.icns`
  from the same `appicon.png`, so they show as modified; restore them with `git checkout` unless
  the icon really changed. `build/linux/ipg.desktop` is regenerated from the `CATEGORIES` and
  other vars in `build/linux/Taskfile.yml`: change those, not the file.
- To point the app at a scratch data folder, set `XDG_CONFIG_HOME`.

## Architecture

**Go → JS bridge.** `main.go` registers the services on the Wails app. Every exported
method on a registered service becomes callable from the frontend through generated TS in
`frontend/bindings/ipg/`. Those files are generated and committed; **never hand-edit them**.
Bindings regenerate as a build dependency of `wails3 task build`. Go nil slices arrive as `null`,
so call sites use `?? []`.

**Expected failures are returned as data, not errors** (`ConnectionStatus.errorCode`). Reserve Go
`error` returns for cases the user cannot act on. They reach JS as exceptions whose message
carries the code, and `frontend/src/lib/errors.ts` extracts it.

**`application.New` comes first in `main.go`** (it holds the instance lock); services are
registered on it once the store is open. **They start in registration order and shut down in
reverse.** Settings is first, because it
owns the model client the services added later borrow.

**Asset embedding.** `//go:embed all:frontend/dist` in `main.go`, which is why `main.go` must stay
at the root. The Taskfile builds the frontend before the Go build.

## Gotchas

- `frontend/.npmrc` sets `minimum-release-age=10080`. npm ignores it; pnpm and bun honour it.
- Vite port 9245 is `strictPort` on both sides.
- `store.Open` sets `SetMaxOpenConns(1)`: background extraction and a turn share one connection.
- The `-race` detector needs cgo, and there is usually no gcc. Use `-count=N` for concurrency tests.
- KoboldCpp SSE frames carry multi-token chunks. Never count callbacks as tokens.
- The app icon is drawn by `tools/appicon/main.go` (standard library, `//go:build ignore`); its header
  has the commands that regenerate `build/appicon.png`, the `.ico`/`.icns` and the favicon.
