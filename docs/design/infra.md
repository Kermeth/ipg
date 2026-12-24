# Infrastructure: background work, archives, captures, the trace log, releases

Design rules moved out of the root `CLAUDE.md`, which keeps one line for each and
points here. `<config>` is the app's config folder (`%APPDATA%\ipg` on Windows,
`~/.config/ipg` on Linux). Plans under `~/.claude/plans/` live on the Windows machine only.

- **Background work gives way; it is never refused and never waited on.**
  `modelQueue.runBackground` starts a job only when the queue is free and nothing foreground is
  on its way in. Every foreground `run` and every transcript write (`queue.clear`, behind
  `refuseWhileBusy`) cancels the background job and waits for it to stop. `ChatState.Background`
  marks its events so the UI never locks the composer for it, and `ChatView.Busy` counts
  foreground work only. Tests that queue fake model answers turn automatic tracking off (the
  chat fixture does) or the background pass eats them.
- **A world exports as one JSON archive, read and written from the live schema**
  (`store.ExportWorld` / `ImportWorld`, `archiveTables`). Every world table is listed with how
  its rows belong to the world and which columns are ids; import gives every row a fresh id
  (so an archive imports any number of times), keeps the seed, rebuilds `events_fts`, skips
  columns this version lacks and defaults the ones the archive lacks. Embeddings, tracker undo
  history, presets and settings are left out on purpose. **A migration that adds a table must
  add it to `archiveTables` or to the left-out list**, or `TestArchiveCoversEveryTable` fails.
  Connections are re-ordered on import to keep `a < b`.
- **Background steps report through a note, and the activity log shows them.** The background
  run wraps each step in `ChatService.step`, which puts an `ActivityEntry` in the context; a
  step fills it with `noted(ctx, ...)` when it did something (a code like "remembered" plus
  numbers, worded by the frontend as `activity.<code>`). Steps that did nothing leave no entry;
  failures and steps stopped by the user always do. The log is in memory, per world, capped at
  `activityCap`, and `activity.updated` tells the screen. New background work should run inside
  `step` and note what it did, rather than discarding its error.
- **Every structured model call is replayable** (`internal/capture`, `app/capture.go`,
  `prompt/replay_test.go`). While the user has Settings → Debugging on (`debug.capture`, off
  by default), each call saves a JSON file under `<config>/captures/<world>/<purpose>/`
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
- **The trace log records what the app did, never the story** (`internal/trace`,
  `app/trace.go`). JSON lines in `<config>/logs/ipg-YYYY-MM-DD.log` (a new part past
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
- **Other copies** (`store/backup.go`, `app/backupservice.go`), in the same folder: one a day
  the app is used (`daily`, 7 kept, skipped while there are no worlds), on request (`manual`)
  and what a restore replaced (`replaced`). They are written through a connection of their own
  and renamed when whole. A database that cannot be copied shows as an error in Settings.
- **A restore happens at the next start, never on an open database.** `PlanRestore` checks the
  copy and leaves `<db>.restore`; the app restarts itself (`startAgain`, `IPG_RESTART_PID`)
  and `ApplyRestore` runs before `store.Open`. The WAL moves with the database it belongs to.
- **A database that will not open shows the recovery screen** (`/?recovery`,
  `Recovery.svelte`), where only `BackupService` is registered: nothing on it may call another
  service. Starting with no worlds is offered only when the file is damaged.
- **A deleted world is written to `backups/deleted/` first** (its export file, newest 20), and
  is not deleted if that fails. `BringBack` imports it under its own name.
- **One app per database** (`instance.go`): the lock's id comes from the database's path, so a
  scratch data folder runs beside the real one. `application.New` takes the lock, so it comes
  before the trace log and the store, and services are registered afterwards. Wails needs D-Bus
  for it on Linux and will not start without; there the lock is skipped.
- **A deleted message is only hidden for 8 seconds** (`Chat.svelte`, `finishRemoval`): Go
  deletes it when the time is up, the chat closes, or anything else is asked of the story, so
  Undo has nothing to put back. Any new call that reads or writes the transcript from the chat
  goes through `tryAct` or awaits `finishRemoval` first.
- **New versions are looked for only once the user has said yes** (`app/updates.go`,
  `update.check`), at most daily, through `publicClient`. Only a plain version number is taken from
  GitHub's answer; the page the screen opens is a constant. Screens read the stored
  answer (`Updates`) and only then call `DailyUpdateCheck`; a failed check counts as the day's.
  A failed daily check is silent, the
  button's is not. It sees published releases only: while the repository is private, or a release
  is a draft, GitHub answers 404.
