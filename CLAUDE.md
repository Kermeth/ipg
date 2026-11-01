# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Repository state

`D:\AI\ipg` is the repository root and the project root — a **Wails 3 (v3.0.0-beta.10)
desktop app** with a Go backend and a Svelte 5 + TypeScript + Vite frontend. It tracks
`origin` at https://github.com/Kermeth/ipg.git on branch `main`.

It is an **agentic TTRPG driven by a local KoboldCpp model** — campaigns, a character defined
by stats and tags, and four agents (Narrator, NPCs, Skill Checks, Plot Checker). Fully offline.

The design lives in `C:\Users\denze\.claude\plans\glowing-swinging-mist.md` and is worth
reading before non-trivial work: it records decisions and the reasoning behind them.
Milestones run M0–M8 and **all are complete**. The turn loop routes, checks, rolls, applies
and narrates; NPCs speak from a digest; the chronicler writes witness-scoped memory at scene
end with a plot checker validating it against canon; and the world advances off-screen.

### Load-bearing constraints

- **KoboldCpp serves one model and generates sequentially.** The four agents are one model
  wearing four hats, differentiated by system prompt, samplers, and GBNF grammar. Nothing runs
  in parallel, so LLM calls per turn are a budget and background work never runs during a turn.
- **Go rolls the dice, the LLM only classifies and narrates.** All dice math lives in
  `internal/rules` — pure, deterministic, seeded per campaign, testable with zero LLM calls.
- **A fight is prose and a skill check, and the machinery that made it a mode is gone.** For
  several milestones violence had a board behind it: `internal/store/fight.go` held zones and
  who stood in them, `internal/rules/tactics.go` chose every enemy's action from an ordered
  policy so four foes cost no model calls, `internal/agents/skirmish.go` laid the thing out
  once, and `agents.RoundBlock` handed the Narrator the results with a stated exemption from
  `castRule`. It worked. It was removed anyway, because what the model is good at — that this
  guard hesitates, that one runs, that somebody swings early out of fear — was precisely the
  part Go had taken over, and entering a fight was a mode change with a button on it. Migration
  020 drops both tables; `rules.Advance`, `Rung` and `IsDown` went with them, fights having been
  their only caller. **Nothing else moved, which is the argument that it was separable**: a
  wound is a tag on a character, so `grazed` and `badly-wounded` are still conditions the
  referee can apply, still show on the sheet and still heal the ordinary way; an enemy was
  always an ordinary character row; and `rules.Resolve` resolved an attack exactly as it
  resolves picking a lock. What IS lost is the no-stack rule — nothing now stops a referee
  putting `grazed` and `wounded` on the same person, and because target tags invert, an enemy
  hit three times gets steadily easier to hit. That was a deliberate trade, not an oversight.
- **Rolls derive from `(seed, turn)`**, so no RNG state is persisted and any campaign replays
  identically. Never introduce a running generator.
- **A check STOPS and asks, and the thing that makes that possible is the oldest decision in
  the engine.** The referee commits to a consequence for every band *before* the dice, so there
  is a real moment in every check where the stakes are fully known and the outcome is not —
  and that moment can be handed to the player without anything downstream being able to soften
  what follows. `Submit` ends at the question; `Roll` or `Decline` finishes the beat. It is
  **not** implementable by blocking: `session.Queue.Run` holds its one slot for the whole job
  and refuses rather than queues, so waiting for a click inside it would leave a campaign
  permanently busy the first time somebody closed the app with a question on screen. The state
  is a row (`pending_checks`), which is also what survives a restart. Two consequences worth
  carrying: **`at_turn` is written down**, because the live counter moves whenever a turn is
  appended and `Travel` appends one, so the dice a player was shown the odds for must not be
  re-derived from a counter that has since moved; and **`rules.PreviewRoll` and `rules.Resolve`
  share one `assemble`**, so the arithmetic on screen cannot drift from the arithmetic that
  runs. The dice are already decided when the question appears — the choice on offer is *roll
  or withdraw*, never a reroll, a re-aim, or a resource that changes the number.
- **The world rolls its own dice now, and the engine needed no change to let it.** `rules.Resolve`
  has always taken participants either way round and a target's tags invert whichever side they
  are on; what was missing was a reason and a trigger, and a scene-plan step marked `attempt`
  supplies both — read off the Director's answer, so the trigger costs no model call. It fires
  only on a beat where the PLAYER did not roll, which is the one-roll-per-beat invariant and the
  turn budget in one guard. **The hazard it exposed is worth carrying**: `agents.PlayerHandle`
  and `rules.OwnerActor` are both the string `"actor"`, so while the prompt showed the player
  under that handle and somebody else could be acting, a consequence written `owner: actor`
  landed on the wrong character silently. `actor` now means the attempter on both sides of that
  boundary, and `internal/app/initiative_test.go` is the seam test.
- **A campaign knows what it is ABOUT, and the spine cites rather than restates.** `story_arcs`
  (migration 031) is a premise plus the stretches the story moves through, composed from the
  world's notes by a fourth loremaster pass and edited in the World tab beside canon — authored,
  so it never decays and is never summarised away. **A stage keeps no score**: `objectives` and
  `threats` already are an intention with a ladder, and a stage's intent names them. Only the
  CURRENT stretch reaches the planner and the chronicler; the whole of it reaches only the screen
  where the author edits it. Advancing it is a REVIEWED proposal, never an application — and the
  chronicler can now propose a **quest** as well, which is the first route from something the
  fiction turned up into a row in `objectives`.
- **A scene knows what it is FOR, and that is the first forward-looking thing in the app.** Every
  agent before the planner answered a question about right now — the router classifies a line, the
  referee prices an action, the Director picks one move for one beat, the chronicler reads a scene
  already over — so nothing anywhere could hold an intention and a scene was whatever the last
  five minutes had made of it. `scene_plans` (migration 030) is an intent, an ends-when and up to
  four steps, written at the scene close in its own slot after the opening beat, and read by the
  **Director alone**. The Director gained a field and lost nothing: the move is HOW the world
  presses, the step is what the pressure is ABOUT, and with no plan its prompt and grammar are
  byte-identical to what they were. **The plan never reaches a prose agent** — handed a bare list
  a model reports it back, which is measured three times in `internal/agents/CLAUDE.md`, so a
  Narrator given a plan would write about the plan instead of enacting it.
- **A threat becomes somebody, and no engine work was needed to make it so.** `threats.entity_id`
  has existed since migration 024 and nothing ever filled it, so a monster that landed reached
  the Narrator as a name and one line of prose — no character row, no rows in `tags`, nothing for
  `rules.Resolve` to invert. It was scenery the dice could not see. `internal/app/embody.go` and
  `internal/agents/adversary.go` give an arriving threat a persona and a mixed-sign trait list,
  and the mechanic that makes that mean anything was already here: **a target's tags invert**, so
  its `huge` and `thick-hided` are −1 on every roll aimed at it and its `cold-blooded` is +1.
  What makes a thing formidable and how it can be beaten are ONE list with two signs. Two ways
  in: a button in the Threats panel that proposes a body for review, and an automatic pass on
  the scene close that landed it, because the opening beat cannot introduce a thing the app knows
  nothing about. The weakness is deliberately NOT stated to the opening — it reaches the player
  through the dice and the sheet, and through one physical detail the beat is fenced into showing
  without naming.
- **One trait catalog, TWO vocabularies, and the split decides what a model is offered rather
  than what is legal.** Widening the traits for monsters made both prompts that read them worse,
  in opposite directions, and one list could not be narrow enough for a smith and wide enough for
  a flood. The reader gets `rules.PersonTraitSlugs(register)`; the adversary agent and the sheet's
  own picker get `rules.TraitSlugs()`, every trait there is. `NormalizeTrait` is untouched, so any
  well-formed slug is still legal from anywhere — a player may put `venomous` on whoever they
  like. Measured both ways in `internal/rules/CLAUDE.md`.
- **A campaign has a REGISTER, and it decides what a model is OFFERED rather than what the engine
  accepts.** `campaigns.register` is `standard` | `intimate`, and at standard every part of it
  renders to nothing — no widened vocabulary, no extra Director moves, no directive — so every
  campaign written before it, and every measurement in every `CLAUDE.md` here, is unchanged. This
  is the `adversary` trait flag's contract widened to the whole app: `rules.Normalize`,
  `NormalizeOp` and `NormalizeTrait` never read the register, so a player may still write any
  well-formed slug on any sheet in any campaign. It gates prompts, never mechanics — and the one
  thing it deliberately does NOT gate is the `seduce` action kind, because an authored rider
  gating on a kind must not go silently inert when somebody changes a setting.
- **Intimacy is somebody's state, and no engine work was needed to make it so — the same argument
  the adversary work made.** An advance used to land in `rules.KindOther`, the box that fires no
  rider and moves no feeling, so the engine could not see the one kind of scene being played.
  `seduce` is a tenth kind, and everything downstream was already built to consume it: riders gate
  on it, rooms have an opinion about it through the `hinders`/`helps` lists that already existed,
  and `DispositionShift` moves feeling for it as it does for `persuade`. **`rules.Resolve` did not
  change at all**, because a seduction target is what the roll is against and so a target's tags
  invert exactly as they do for an attack — which fixes the polarities for free: `chaste` is +1
  and inverts into a wall, `touch-starved` is -1 and inverts into a way in. What makes somebody
  hard to reach and how they can be reached are ONE list with two signs.
  The one genuinely new thing is `npc_state.closeness`, and it is a column rather than a tag
  precisely BECAUSE tags invert: a relationship is not an obstacle.
- **There are no stats.** A character IS its tags: permanent ones are traits, everything else
  is a condition picked up in play. The sheet splits on `Scope`, and the engine needed no
  change to support it.
- **Tags are the shared world state**, not decoration. Flat ±1, explicit lifetime scope, and a
  language-neutral `slug` that mechanics key on plus a localized `label` for display. Never
  match on `label`.
- **Canon vs chronicle.** `world_rules` / `factions` are authored and never decay or get
  summarised away; `facts` / `episodes` / `summaries` are extracted from play and do.
- **Go returns error codes, never prose.** See `internal/apperr`; the frontend translates.
  Every code needs an `err.<CODE>` key in both catalogs — enforced by a test.

### Where the rest of it lives

This file holds the invariants that bind every package. The measured findings behind each
area live beside the code they constrain, in a `CLAUDE.md` that loads when you touch it:

| File | Holds |
|---|---|
| `internal/agents/CLAUDE.md` | grammars and their silent failures, every agent's prompt, the *Who is told what* table, the Director and the pacing rules |
| `internal/rules/CLAUDE.md` | the four catalogs, riders, modifiers, dispositions, what a roll may change |
| `internal/store/CLAUDE.md` | the schema rules: one `tags` table, derived grants, the audit logs, what a turn stores |
| `internal/app/CLAUDE.md` | the turn loop, scene close, presence, travel, retry, the world ticking off-screen |
| `internal/memory/CLAUDE.md` | digest budgets, and what a present character presses the Narrator with |
| `internal/cards/CLAUDE.md` | the hostile-input path: what a SillyTavern import drops |
| `frontend/CLAUDE.md` | Svelte 5 runes, the prose parser, i18n catalogs, palettes |

Two of those findings are worth carrying into any task, wherever it starts. **GBNF failures
are SILENT** — a grammar KoboldCpp cannot parse is discarded and generation proceeds
completely unconstrained, with no error, which is why agent output is parsed as untrusted text
whatever grammar was sent (`internal/agents/CLAUDE.md`). And **a target's tags invert**, the
single least obvious rule in the engine (`internal/rules/CLAUDE.md`).

## Commands

`task` is not on PATH; the Task runner is embedded in the Wails CLI, so always drive builds with
`wails3 task <name>` (run from the repo root).

```
wails3 dev                        # dev mode: Vite HMR on :9245 + Go rebuild/restart on *.go change
wails3 task build                 # debug build -> bin/ipg.exe (dispatches to build/windows/Taskfile.yml)
wails3 task build DEV=false       # production build (-tags production, -trimpath, -ldflags "-w -s -H windowsgui")
wails3 task run                   # run bin/ipg.exe
wails3 task package               # NSIS installer (FORMAT=msix for MSIX)
wails3 task common:generate:bindings   # regenerate frontend/bindings from Go services
wails3 task common:update:build-assets # regenerate build assets after editing build/config.yml
```

Frontend-only (run from `frontend/`):

```
npm run check       # svelte-check type check
npm run test        # node --test over src/**/*.test.ts (the prose parser); no extra dependency
npm run build       # production vite build -> frontend/dist
npm run dev         # vite alone; normally you want `wails3 dev` instead
```

Tests:

```
go test ./internal/...            # all Go tests
go test -run TestName ./internal/kobold/
IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run Live -v
```

**`./internal/...` really is all of them now.** The root package is `main.go` alone and has no
tests; the services and their 45 test files are `internal/app`. This inverts what this file used
to warn about — while the services lived at the root, `go test ./internal/...` silently skipped
every one of them and the command had to be `go test . ./internal/...`. Live tests are gated on
`IPG_KOBOLD_URL` and skip when it is unset, so the default run stays hermetic and offline.

**Do not run `go build ./...` or `go test ./...`** — they fail on `build/ios`, which is stock
Wails scaffolding whose `main()` sits behind `//go:build ios`, leaving the package without an
entry point on every other platform. Use `go build .` and `go test ./internal/...` instead.
Likewise `gofmt -l .` always flags three untouched `build/ios` files; format `main.go` and
`internal/` explicitly.

## Architecture

**Go → JS bridge.** `main.go` constructs `application.New` with a `Services` list; every exported
method on a registered service struct becomes callable from the frontend. `wails3 generate bindings`
statically analyses the Go source and writes TypeScript wrappers into `frontend/bindings/<go-module-name>/`
— currently `frontend/bindings/ipg/`, because the module is `ipg`. Those files are
generated (`-clean=true` wipes the directory first) — **never hand-edit them**, and remember that
renaming the Go module renames the import path every `.svelte` file uses.

Bindings regeneration is a *build dependency*, not a separate step: `common:build:frontend` depends
on `common:generate:bindings`, which depends on `go:mod:tidy`. Adding a service method and running
`wails3 task build` is enough; run the bindings task by hand only when you need the TS to exist
before the next Vite run.

**Events.** `application.RegisterEvent[T](name)` in `init()` gives the binding generator the
payload type so `Events.On(...)` is typed on the JS side. Backend emits with `app.Event.Emit(name, data)`;
frontend subscribes via `Events.On` from `@wailsio/runtime`. Registered today: `narration.delta`
(the token stream), `turn.state` (`TurnState` — the queue's state and **whose**), `turn.stage`
(`TurnStage` — which part of the turn is running: routing, checking, directing, narrating,
speaking, moving, chronicling, summarising, embodying, opening, planning), `turn.roll` (a `rules.Detail` as JSON, empty string for no roll), `turn.speaker` (the
answering NPC's name, empty for the Narrator) and `turn.pending` (`TurnPending` — whether a
campaign is waiting on a roll, and **whose**).

The three campaign-scoped payloads are structs for one reason: **one queue set serves every
campaign**, so an event with no campaign id on it broadcasts, and reading a character's card
put "Thinking…" on a play screen that was not waiting for anything. The play screen drops
anything not addressed to it, and clears its stage when the state reaches `idle` — which the
queue always reports, whatever the job did.

**Bound services are thin adapters, and they are all ONE package: `internal/app`.** The repo
root is `main.go` and nothing else — main owns the store, constructs the services in order and
registers them, and it stays at the root because `//go:embed all:frontend/dist` cannot climb out
of its own directory. Everything else moved down.

**The single package is a constraint, not a preference, and two things enforce it.** Go will not
split one package across directories, so "a folder per domain" means a package per domain — and
`SettingsService.koboldClient()` is an *unexported method* called from six services. Across a
package boundary it would have to become `KoboldClient()`, and Wails binds **every exported
method** on a registered service, so the model client would become frontend API. Same for
`castOf`, `member`, `probe` and the queue helpers. The service layer reaches into itself
constantly and the unexported half is exactly what must not be published, so it is one package
by construction. Bindings land at `frontend/bindings/ipg/internal/app/`, mirroring the Go import
path the way `internal/store`'s models already did.

Two files in `internal/app` belong to no service and exist so a shared helper has a name a reader
can guess: `card.go` (the `store.Card` ↔ `memory.Card` conversion) and `errors.go`
(`codedStorageErr`, called from fourteen files and long declared at the bottom of
`campaignservice.go`, which owned it in no sense). `NewModelQueues` is exported for one caller
only — `main.go`, which is now outside the package. Services
implement Wails' optional `ServiceStartup(ctx, ServiceOptions) error` / `ServiceShutdown() error`
(see `pkg/application/services.go:98,118`): startup runs in registration order with a context
live for the app's lifetime, shutdown in reverse.

Thirteen are registered, in this order — and the order is load-bearing twice over. Every file
named below is in `internal/app/`:

| Service | File | Owns |
|---|---|---|
| SettingsService | `settingsservice.go` | the KoboldCpp endpoint, the shared `kobold.Client`, connection status |
| CampaignService | `campaignservice.go` | creating, listing and opening campaigns, the narrative language and the REGISTER, and drafting a new one from its notes |
| CanonService | `canonservice.go`, `canoncompose.go` | world rules, factions, tenets, the budgeted canon block, and composing all three from a world's notes |
| CastService | `castservice.go` | NPCs, their state, factions and the digest inspector |
| CharacterService | `characterservice.go`, `characterread.go`, `charactercompose.go`, `cardimport.go`, `charactertraits.go` | the player and NPC sheets, cards, traits, and the reader's propose-then-accept |
| PortraitService | `portraitservice.go` | portrait upload and normalisation |
| ThemeService | `themeservice.go` | transcript palettes, validated again on the way out of storage |
| PlaceService | `placeservice.go`, `placecompose.go` | places, their conditions and links, travel, and composing a map from notes |
| ItemService | `itemservice.go` | what characters carry, and what it grants them |
| ObjectiveService | `objectiveservice.go` | what the player is working on, and the log of what moved it |
| ThreatService | `threatservice.go`, `embody.go` | what is coming for the player, its clock, the log of what wound it, and **giving one a body** — the character an arriving threat becomes |
| ProposalService | `proposalservice.go` | the shared review: what an agent suggested, and what a player accepted |
| SessionService | fifteen files, below | the turn loop, the roll a check stops to ask for, retry, scene end, the journal |

**Package map.**

```
internal/app       the thirteen bound services and the 45 tests that cover them — the ONLY
                   package that may import every other one, and the only one Wails looks at.
                   Adapters: it owns no rules, no prompts and no SQL, and every method here
                   should read as "load some rows, call something under internal/, return".
internal/rules     THE game engine: dice, tags, riders. Pure — no I/O, no clock, no
                   global randomness. Nothing else may compute dice or tag arithmetic.
                   FOUR disjoint catalogs live here: tags/ (conditions, reachable from a
                   roll), traits/ (permanent, reachable only from the reader), places/
                   (campaign-scoped, reachable from a roll aimed at the room) and items/
                   (campaign-scoped and all negative, reachable from a roll aimed at a
                   thing — the only one with a `suppresses` flag).
internal/cards     reads a SillyTavern card, and drops the parts of that format whose
                   purpose is to override this app's own agent instructions. The one
                   hostile-input surface in the project. Pure.
internal/canon     assembles authored canon into the prompt block under a token budget.
                   Also pure: it takes entries and a Counter, never touching db or network.
internal/agents    prompt assembly and output parsing. Prompts are authored in ENGLISH
                   whatever the campaign language, with the output language as a directive
                   at the END of the system prompt where a small model weights it most.
internal/memory    per-entity digest assembly under a token budget. Pure, like canon.
                   Memory is WRITTEN, not remembered: the model never recalls anything,
                   it is handed a block built from the database.
internal/session   the single work queue every model call passes through. One job at a
                   time per campaign; a second submission is REFUSED, not queued.
internal/apperr    stable error codes crossing the Go/JS boundary
internal/store     SQLite (modernc.org/sqlite, pure Go); migrations/*.sql are embedded
internal/kobold    KoboldCpp client: Generate, Stream (SSE), Abort, TokenCount, Health
internal/i18n      no runtime code — only the test guarding the frontend catalogs
internal/theme     transcript palettes: the built-in sets, and the hex-only validation that
                   stands between a stored string and a CSS custom property. Pure.
internal/portrait  image normalisation: decode, centre-crop, 256px, JPEG. Pure, like rules
                   and canon. Portraits reach the UI as data URIs, NOT as an asset route:
                   under `wails3 dev` the webview is served by Vite, so a Go route would
                   exist in a packaged build and not where it would be worked on.
```

`main` opens the store and passes it to services; it owns closing it. Failure to open the
database is fatal at startup by design — nothing in the app works without it.

**Slices cross the boundary as `T[] | null`.** Go's nil slice becomes JS `null`, so every
generated binding that returns a slice is typed nullable even when the Go path always returns
an empty one. Call sites use `?? []`.

**Expected failures are returned as data, not errors.** `ConnectionStatus.errorCode` is the
pattern: an unreachable server is a state the UI renders. Reserve Go `error` returns for cases
the user cannot act on, and note they reach JS as an exception whose message carries the code —
`frontend/src/lib/errors.ts` extracts it.

**`frontend/bindings/` is generated but committed.** Two dozen tracked files, so a change to a
service signature lands in the diff and gets reviewed like anything else — but it also means a
regeneration you forget shows up as an unrelated dirty tree for whoever runs the build next.

**And one file is NOT DETERMINISTIC, which is worse than a forgotten regeneration.**
`internal/rules/models.ts` comes back in one of two forms at random: `DefaultScope` sits either
above `ScopeExchange` or below `ScopePermanent` in the `Scope` enum. Measured — four consecutive
regenerations with `internal/` byte-identical to its commit gave the first form twice and the
second form twice. `DefaultScope` is declared in `catalog.go` and the five `Scope*` values in
`tag.go`, so this is almost certainly map iteration order over the two files, and the generator
is beta software. It is cosmetic (same members, same values, and TypeScript enum order means
nothing) but it has a real consequence: **a dirty `models.ts` after a regeneration is not
evidence of anything**, in either direction. Check `git diff frontend/bindings/ipg/*.ts` — the
service files — to know whether a change was binding-neutral, and just `git checkout` a lone
`models.ts` hunk rather than committing the coin-flip.

**Asset embedding.** `//go:embed all:frontend/dist` in `main.go` bakes the built frontend into the
binary. A stale or missing `frontend/dist` means a stale UI in the built exe — the Taskfile builds
the frontend before the Go build for this reason. `frontend/public/*` is copied verbatim into `dist/`.

**Build system.** Root `Taskfile.yml` holds only thin `build`/`run`/`package`/`dev` entry points that
dispatch to `{{.GOOS}}:build` etc.; the real work lives in `build/Taskfile.yml` (platform-agnostic:
frontend deps, bindings, icons, server/docker targets) and per-OS files under `build/windows|darwin|linux|ios|android/`.
`build/config.yml` drives app metadata and dev-mode watching, and is fully filled in. Editing
it requires `common:update:build-assets` to propagate into the generated assets. That generator
does **not** touch `build/windows/msix/*`, which must be edited by hand. `build/windows/nsis/project.nsi`
is generated once and then left alone — edits there survive regeneration, unlike `wails_tools.nsh`,
which is rewritten every time.

Dev mode's watcher (`build/config.yml` → `dev_mode.ignore`) deliberately excludes `frontend/`, since
Vite handles that side; only `*.go`, `*.js`, `*.ts` outside `frontend/` trigger a Go rebuild.

## Known and unfixed

Real, currently true, and deliberately left. Delete an entry when it is fixed rather than
letting this become folklore.

- **A miss still reads as a hit about one beat in TWELVE, and the number moved because the
  measurement was wrong rather than because the prompt improved.** `OutcomeBlock` took the
  original defect from 16 of 20 to 3 of 20, and `agents.beatTrailer` — moving the verdict, the
  move and the aftermath onto the end of the player's message, where `personReminder` already had
  to go — took a DEEP transcript to **0 of 40**. What was left was a residual on a thin window,
  recorded as 2/10 from `TestLiveBandFidelity`. That test was measuring a prompt this app has
  never sent: `SessionService.direct` sets `NarratorInput.Move` on EVERY narrated beat and
  `AllowedMoves` permits only hard moves on a miss, so a real missed check always arrives with a
  concrete instruction that the world presses — and the fixture sent none. The same fixture
  error this codebase has now made three times and documented each time: the position fixture
  that measured 0/12 against 0/12 because its transcript was too thin, and the gear fixture whose
  history already contained the break.
  The test now runs three arms. **MEASURED, 26B Q4, n=12 on the MISS arm**: `bare` (no verdict in
  words) **3/12** wrong, `band` **2/12**, `move` — the shape play actually sends — **1/12**. The
  trend is monotone and in the right direction and **n=12 cannot separate those three**, so do
  not read the move as the fix; read it as the arm that has to be asserted, because it is the one
  that describes a turn. Note also that `bare` is 3/12 here against the 16/20 that originally
  motivated `OutcomeBlock`: everything around it changed in between, so the two are not the same
  arm and the old number is history rather than a control.
  **What remains unfixed is that ~1-in-12 residual**, and it is at the floor of what prompt
  wording buys — the only lever left is a judge pass plus a retry, which is a second generation
  on the most expensive beat in the app and is not obviously worth it. Re-measure with
  `IPG_BAND_RUNS` at 50 or more before believing any difference between the arms.
- **The estimator leaves about a QUARTER of every budget unused, and that is now a measurement
  rather than a suspicion.** `canon.Estimate` and `memory.estimate` both assume 3.5 characters a
  token; measured against the loaded model's own tokeniser on real prompt text it is **4.52**, so
  a nominal `CanonBudget` of 600 delivers roughly 465 real tokens and a 700-token digest roughly
  540. It errs in the safe direction, which is why it has never caused a fault, and widening it
  is not obviously right: the divisor is model-specific, and a wrong guess the other way overruns
  silently. Left as it is, deliberately, now that the cost of leaving it is known. Anything that
  changes it should re-run `TestLivePromptBudget`, which reports the true ratio.
- **The referee gets a shorter list for `remove` than for `add`, and the asymmetry is the fix for
  a silent no-op.** `ApplyEffects`' `OpRemove` UPDATEs `tags`, and a GRANTED tag has no row there
  — so a removal aimed at one affected zero rows, never reached `landed`, and the aftermath block
  stayed honest and said nothing. The outfit conditions made it reachable: the referee is shown
  EFFECTIVE tags, so `armoured` and `well-dressed` were in the actor's slugs and a miss could
  spend an op lifting one, forever, invisibly. `SkillCheckInput.Removable` is the WRITTEN slugs of
  the actor, everyone present, the room and what is carried, enumerated into the grammar's new
  `remop` arm for that one call — `AllowedMoves`' discipline, so a removal that could not land is
  unemittable rather than merely discarded, and with nothing written the arm is dropped entirely.
  The op that actually ruins a coat is still `add filthy` on the item's handle, and the prompt now
  says so where it used to say only "removing one they do not have does nothing".
- **The chronicler does not move closeness, so a relationship only ever ratchets UP from the
  dice.** `rules.ClosenessShift` raises it a rung on a clean `seduce` and nothing lowers it except
  an author on the sheet. Adding a `closeness` delta to the chronicler's `updates` array is the
  obvious completion and was deliberately not taken in the same pass: that is a fifth thing on the
  riskiest agent in the app, whose arrays are LAST in its root rule — so a truncated answer loses
  them whole — and each one measured +22% on a scene close already running ~18s. Revisit with
  `endscene_live_test.go` running and a number for what the fifth array costs.
- **The register directive is measured as safe, not as effective.** n=4 per arm on a 26B Q4: both
  arms wrote the beat, neither refused, and the intimate arm was the more physically specific —
  but at a single beat the Director's move gloss is doing most of the work, and n=4 cannot
  separate the arms on anything finer. It ships because the standard arm does not move, which is
  what makes it safe; whether it earns its tokens is unmeasured. Raise `IPG_REGISTER_RUNS` well
  past 4 before believing anything about the intimate arm.
- **Withdrawing from a check and typing the same thing again IS a reroll**, and it is the one
  hole in "rolls derive from `(seed, turn)`" that the two-phase check opened. `Decline` clears
  the row, the resubmission gets a new turn index, and the dice are therefore different — which
  is exactly what `Retry` was built to make impossible. It is left because the alternative is
  worse: keeping the declined `at_turn` and reusing it when the next referee answer happens to
  match on kind and target is real complexity in the one path that must never apply a
  consequence twice. It also costs the player something to do it — the withdrawal is narrated,
  so their character has visibly backed down, and the referee re-plans the bands against a
  world that has moved. Watch for it becoming a habit before spending anything on it.
- The app icon (`build/appicon.png`) is still the Wails logo.

## Gotchas

- `frontend/.npmrc` sets `minimum-release-age=10080` (7 days) as a supply-chain guard. npm ignores
  it today; pnpm/bun honour it and may refuse very fresh package versions.
- Windows builds emit a temporary `wails_windows_<arch>.syso` in the project root and delete it
  afterwards; a stray `.syso` from an interrupted build will be linked into the next build.
- The Vite dev port (9245) is `strictPort` on both sides — the Taskfile passes `--strictPort` and
  `vite.config.ts` sets it — so a port conflict fails loudly instead of silently shifting ports.
- Runtime data lives at `%APPDATA%/ipg/ipg.db` (`os.UserConfigDir()`), **not** in the repo. Delete
  that directory to reset to a clean state; WAL means `-wal`/`-shm` siblings are normal.
- `store.Open` sets `SetMaxOpenConns(1)`. The chronicler writes on a background queue while a
  player turn reads, and more connections buy contention, not throughput.
- **KoboldCpp capability detection**: only `/api/extra/version` is truthful. `POST
  /api/extra/embeddings` answers **200 with an empty vector and `"model":"inactive"`** when no
  embeddings model is loaded, so status codes are not a capability signal (verified against
  1.119). Live checks: `IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/kobold/ -run Live -v`
  — skipped when the variable is unset, so the normal run stays hermetic.
- SSE frames from `/api/extra/generate/stream` name their field `token` but carry multi-token
  **chunks**; the final frame is `{"token":"","finish_reason":"stop"}`. Never count callbacks
  as tokens — use `TokenCount`.
- Never run `gofmt -w .` from the repo root: it reformats the three untouched `build/ios`
  template files. Format explicit paths (`gofmt -w main.go internal/`) instead.
- The built `bin/ipg.exe` cannot be replaced while the app is running — `wails3 task build`
  fails with "used by another process". Close the app first.
- The `-race` detector needs cgo and there is no gcc here, so concurrency tests run with
  `-count=N` instead. Keep `internal/session` logic simple enough that this suffices.
- The chronicler names the scene as well as summarising it, and the title and summary are
  written onto the `scenes` row *as well as* into `summaries`. Two readers with genuinely
  different needs: the journal wants a scene beside the account of it, prompt assembly wants
  text keyed by turn range. `SetSceneRecord` leaves a field alone when the incoming value is
  empty, so a later pass cannot blank a title an earlier one wrote.
- Reading a character's card is one model call of ~8s, on the same queue as play, so it cannot
  overlap a turn — `queues.go` holds the per-campaign queue set that both services share. A
  turn in progress comes back as `Proposals.ErrorCode`, not as an exception.
- The reader's grammar was written spaced, following the plot checker's exception, and then
  measured against a compact one: the empty-list bias never appeared, and compact was better on
  every axis (9 traits against 7, ~8.0s against ~11.5s). The exception is a measurement, not a
  principle. A bare instruction in that prompt — "Both goals are wanted." — came back verbatim
  AS the goal three runs out of three; phrase instructions around the JSON keys.
- Measured on a 26B Q4, after the compact grammars: a skill-check turn is ~12s (~1s routing,
  ~6s planning the check, ~5s narration) and plain narration ~5s. The plan's 3–8s estimate was
  optimistic. Generation is the whole cost — prompts run under 100 tokens — so output size is
  the only lever. The Director adds one more call to every NARRATED turn (not to dialogue
  turns), and it costs about what routing does exactly as predicted: **~1.2s warm**, ~2.0s on
  the first call of a run (`director_live_test.go`, which asserts a 6s ceiling rather than the
  measured figure). The two-generation turn is now measured too, by
  `TestLiveNarratedTurnCost`: **somebody answered 2 of 6 narrated turns**, an answered turn ran
  **~12.1s** and a narration-only turn **~8.5s**, for an overall mean of **~9.7s**. So the
  ceiling question this file used to leave open lands nearer 10s than 7s. Two of the three
  guesses behind it were close and one was not: the NPC's second generation is ~3.6s rather
  than the ~5s guessed, and plain narration is no longer the ~5s recorded above — the beat now
  carries place, objectives, pressures and aftermath blocks. `mayVoice` is what rations it:
  never twice running.
- A scene-end pass is **~18s** end to end for an eight-turn scene: chronicle, plot check, then
  the Narrator's opening beat for the next scene. **On one close in five it also folds**, which
  is a further generation and its own `summarising` stage; on one in twenty it folds twice, when
  a completed chapter finishes an arc in the same pass. Neither figure is measured yet. (~15s before the chronicler grew its three
  proposal arrays; `endscene_live_test.go` now times it and fails past 45s.) It runs on the same queue as turns, so it cannot
  overlap play, and every stage is best-effort: a scene must always be closable even with no
  model reachable.
- Turns store the speaker's name, not just a role. A transcript outlives its session, so
  deriving "who said this" from live state made every reopened NPC line anonymous. They store
  the roll readout for the same reason — and because **retry depends on it**.
- **Retry must never re-run the check.** `resolveCheck` calls `ApplyEffects`, so resolving a
  second time would not only reroll the dice, it would apply the turn's consequences again —
  one sword blow wounding a bandit twice. `Retry` reuses `turns.outcome` verbatim and
  regenerates prose only. It also generates BEFORE deleting the old reply, so an unreachable
  model cannot destroy the text the player asked to improve.
- **A deleted turn does not rewind `turn_counter`.** Reusing a turn number would put two
  different generations at the same `(seed, turn)` point, and tag lifetimes are measured
  against the same counter. Gaps in `idx` cost nothing: every read orders by it.
- **The player pointing at someone overrules the router.** `Submit`'s `addressee` skips
  `Router.Route` entirely rather than hinting to it — and saves the ~1s routing call. The
  frontend resolves both the clicked portrait and `@Name` against `PlayView.Cast`, so the
  backend has one way of being told, not two.
- **Best-effort must not mean silent.** `EndScene` used to discard the chronicle error and log
  only successful passes, so a scene that closed without being remembered looked identical to
  one that was — the reported symptom was "nothing happens", and the player had clicked four
  times. Failures are logged to `chronicle_log` too, and `SceneReport` tells the UI which
  happened. Any long backend step needs its own visible state: the queue's `turn.state` alone
  described it as "Rolling…", which is what `turn.stage` now exists to fix.
