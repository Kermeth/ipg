# frontend

Svelte 5 + TypeScript + Vite, with no libraries and no router. `npm run check` type-checks and
`npm run test` runs the prose parser's tests under node's own runner.

`frontend/bindings/` is generated from the Go services — never hand-edit it; the root
`CLAUDE.md` has the regeneration rules and the one generated file that is not deterministic.

## Load-bearing constraints

- **Palette colours are hex-only, and that is a boundary not a preference.** The three values
  are written into CSS custom properties on the document element, so a string that is not a
  colour is markup handed to the browser. `internal/theme` accepts `#rgb`/`#rrggbb` and
  nothing else — not named colours, not `rgb()`, not `var()` — and `ThemeService` validates
  again on the way *out* of storage, because a palette written before a rule existed must not
  reach `style.setProperty`. Built-ins cannot be edited or deleted, only duplicated: a palette
  named Ink that is not Ink would make every description of the app's own defaults wrong.

## Architecture

**The frontend has no libraries and no router.** Svelte 5 runes only: `App.svelte` switches on
a `view` string and an `openWorld` id. Module-level runes (the palette in `lib/theme.svelte.ts`
and the locale inside `lib/i18n/index.svelte.ts`) are the app's shared state. `.svelte.ts` is
what makes a rune legal outside a component, and renaming one to `.ts` breaks it silently at
build time.

A world opens on `WorldHome` (tabs: `Chat`, `Map`, `Cast`, `Preset`; presets are global even
though the tab sits in a world). Inside a world the app header is not drawn: `WorldHome`'s one bar carries the app's name,
the way back, the tabs and Settings (and is the window's drag handle), and the chat's composer
starts at one line and grows, so the story keeps the height. `Map.svelte` draws locations in map units (a new map fills the
default 1000×640 canvas; a tidied or grown one spreads past it) through a `viewBox` that pans
(drag the background) and zooms (wheel, the +/−/fit buttons), with drag to move and a side
panel for editing, ways and who is where. Names are drawn in their own layer with a halo;
zoomed out they hide except the selected, hovered, current and peopled places, and travel
times show only on the lit place's ways until zoomed in. "Tidy layout" calls
`MapService.Tidy` (`world.Layout`) and keeps its `before` for "Undo tidy". `Stage.svelte` sits between the scene bar and the transcript: the present cast standing as
sprites (mood → `faceFor` → sprite, else their neutral sprite, else the mood's head crop framed, else the main picture framed),
the latest character speaker forward (in a pool of their colour, `colourOf`) and the rest dimmed, click to address, over the place's backdrop (`BackdropPicker.svelte` in the Map panel sets it), in the light of the story hour (`light.ts`: keyframes blended by the minute, a multiply tint and dimming, the people lit less than the scene; a place marked indoors in the Map panel, `locations.indoors`, gets window light by day and lamplight at night); its height (a share of the window, `ipg.stage.share`; by default about 28% of it) and
collapse are per-viewer `localStorage` (wrapped in try/catch); folded, it is a strip of faces, and
a window under 760px tall starts folded. From 1500px wide (`SIDE_STAGE_AT` in `Chat.svelte`) the
stage is a full-height column beside the story, whose transcript and composer share one centred
column. `SceneTrail.svelte` sits under the scene bar: past scenes as chips (`scenes.ts` names them:
title, else place, else "Scene n"), the rest behind "…", reloading on `scene.started` and
`memory.updated`; a chip opens the read-only reader in `Chat.svelte` (`reading`, messages via
`Older` with the scene id, `Message.readonly`), headed by `SceneRecap.svelte`, which also draws the
"Previously" card (its open state is `Chat.svelte`'s `previousOpen`, so it survives a visit to the
reader and folds for a new scene). `SceneBar.svelte` sits above the transcript: the place chip opens travel, the time chip
opens the clock. `clock.ts` only formats and does arithmetic; Go owns the breakdown.
`system` messages (journeys) render as dividers in `Chat.svelte`, not as `Message`s.
The chat's rail (`ChatRail.svelte`) has three tabs (`railTab`): Scene, Trackers and Activity, all one width (it grows a little on large windows), so switching never moves the story. `Trackers.svelte` is the Trackers tab; it listens to `trackers.updated` and
reloads, and `Chat.svelte` reloads its view on the same event (trackers move the clock and
presence). Its Threads section lists open threads, a collapsed unheard rumour (seed) and
closed ones, all editable by hand. The rail summarises the same `TrackerView` (`Chat.svelte` loads it on `trackers.updated` and binds it to the rail, and the Trackers tab hands back its view after hand edits through `onview`): a "Story state" block with the player, the last update and up to three open threads, and a one-line mood/closeness peek under each present character, opened out by its chevron (`StatePeek.svelte`). Editing stays in the Trackers tab, whose item actions show on hover. `chat.state` events with `background: true` are the tracker pass: they set a
"tracking" hint and must never set the composer busy. `trackers.ts` formats a pass's delta.
`Activity.svelte` is the Activity tab listing background steps; its tab shows a dot while
work runs and a red one after a failure (`ChatRail` listens to `activity.updated` for it).
`Memory.svelte` is the Memory tab: events with filters and inline editing, suggestions (a
person opens `DraftCast` with `bringIn={false}`), the recall debug query, and options. It
reloads on `memory.updated`. `dice.ts` splits roll lines (written by Go, starting `[🎲 `) out
of message text so `Message.svelte` and `Chat.svelte` show them as chips, and hides a half-
streamed marker. `TurnPanels.svelte` shows the pending roll panel (modifier parts, odds, Roll / Back
off), the arc's tag offers and the manual roll popover (also `/roll <action>`, parsed in
`Chat.svelte`). `BeginPanel.svelte` is "Begin the story"; what it holds lives in `Chat.svelte`
(`beginDraft`), so a failed opening, which hides and shows it again, keeps it. Keyboard shortcuts live in `shortcuts.ts` (`shortcutOf`: Alt+key by physical `code`,
never with Ctrl, since AltGr is Ctrl+Alt on Windows and types characters; F1 or Ctrl+/ for
the list; Esc), handled by `Chat.svelte`'s window listener, which stands aside while another
dialog is open; `ShortcutsHelp.svelte` lists `SHORTCUT_GROUPS`, and buttons show their key in
the title (`withKey`). ↑ in an empty composer opens the last player message's editor
(`Message.startEdit`); Alt+S calls `Stage.toggle`. `Lore.svelte` is the Lore tab: books
on the left with import and an activation test, the selected book's settings and entries on
the right. A card with an embedded book offers "Add it to the world's lore" in its editor. Each entry
offers "Make a character" (`LoreCharacter.svelte`, opened in the entry's place like the editor),
or shows "→ name" once a character holds it. Under the import, "Read the lorebooks now"
(`LoreService.ReadAll`) shows what is left to read and its progress (`lore.reading`). The Map tab
has the "Grow from lore" toggle and the place-reading status; `map.updated` reloads the map
and shows a passing "Added to the map" note in the chat's status row. `tokens.ts` mirrors `llm.Estimate` so the preset meter agrees with Go. `Chat.svelte` owns the transcript (the latest messages from the view plus older pages
loaded on scroll; `apply` keeps them only while the latest window has not moved, and follows
the end only when the user was there) and the composer, and listens to `chat.state` / `chat.stream`, dropping events
for other worlds. `Message.svelte` draws one entry with flat props, because the reply being
streamed is not a stored message yet. `Prose.svelte`/`prose.ts`, `Avatar`, `PortraitPicker`
and the portrait cache survive from `main`. Shared `.btn`, `.icon-btn` and `.input` styles
live in `public/style.css`.

**Never use the browser's `confirm()`.** `ask()` / `askCheck()` (`asking.svelte.ts`) open the one
confirmation (`Confirm.svelte`, mounted in `App.svelte`) beside the button that was pressed, always
inside the window; it owns the keyboard while open. Settings opens as a panel over the current
screen (`App.svelte`), and `ModelChip.svelte` shows the connection (`connection.svelte.ts`, probed on
start and when Settings closes, never on a timer). `ConnectCard.svelte` shows a new player how to get
a model while none answers, and only it looks again every few seconds (`Answering`, not a probe). On a first launch `main.ts` takes the system's language
(`i18n/system.ts`) and saves it; Go sends an empty `uiLang` only when none is saved and there are no
worlds, so an install already in use never changes language.

**A helper read in a template must never write `$state`.** Svelte 5 throws
`state_unsafe_mutation` on a write during a template expression or `$derived`, and the
component stops rendering: a lazy "load on first read" flag in `capture.svelte.ts` once made
the chat drop its messages after the first reply. Load in the module body, an `$effect`, or a
promise callback (`portraits.svelte.ts`, `colours.svelte.ts` defer their writes that way).

**Every visible string goes through `t()`**, and the catalogs are `frontend/src/lib/i18n/*.json`.
`internal/i18n/catalog_test.go` enforces three things across *every* file in that directory:
identical key sets to `en.json`, an `err.<CODE>` entry for each `apperr` code, and no empty
values. Adding a UI string therefore means adding it to `en.json` **and** `es.json`, and adding
a language means one JSON file plus a line in `LOCALES`.
A count takes its plural inside the string: `{n|# change|# changes}` is the first form when
`Intl.PluralRules` says one, else the second, `#` the number (`i18n/plural.ts`); write the
whole phrase in each form, since Spanish agrees more words than English ("{n|Leída # entrada|Leídas
# entradas}"). `plural.test.ts` checks every catalog's forms are whole and name the same
placeholder as English.
