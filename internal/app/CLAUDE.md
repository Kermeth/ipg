# internal/app

The thirteen bound services and the 45 tests that cover them — the ONLY package that may
import every other one, and the only one Wails looks at.

Adapters: it owns no rules, no prompts and no SQL, and every method here should read as
"load some rows, call something under `internal/`, return". The turn loop, scene close,
presence, travel and retry live here; what the agents are *told* is
`internal/agents/CLAUDE.md`.

## Load-bearing constraints

- **The spine is composed with the world and advanced only by a player.** `CanonService`
  gained a fourth loremaster pass and three methods, and the arc rides on `CanonView` because it
  IS canon: authored, never decaying, edited in the tab it sits in. `AcceptCanon` writes it LAST
  and only when it has stages, so an unticked arc is skipped — which is what makes "take the
  rules but not the shape" possible — and it REPLACES rather than adds, which the review says
  out loud by defaulting the checkbox to unticked when a campaign already has one.
  Three readers see three different amounts, and the differences are the design. The **World
  tab** sees the whole of it, because that is the screen where knowing what comes next is the
  point. The **planner** sees the premise and the CURRENT stage only: shown the stages after it
  a planner plans them, which is the campaign's spine being spent by an agent asked about one
  scene. The **chronicler** sees the current stage and what would end it, and is asked one
  yes/no — never the stretches to come, because the pass that records what happened must not be
  shown what was supposed to happen, which is the canon argument one table over.
  `ProposalService.Accept` gained two branches. A **quest** creates an objective at NO progress
  and no place, the proposed item's rule in different clothes — a model deciding a quest was
  already half done would have decided the shape of the next three scenes. A **stage** calls
  `AdvanceArc`, and it is the only path there apart from `CanonService.AdvanceStage`, the
  player's own button — which exists because `stageQuestion` is biased hard toward "not yet" on
  purpose, and a spine that could only move when a model noticed would stall.
- **The world rolls on the beats where the player did not, and the trigger cost no model call.**
  A step marked `attempt` with a PRESENT actor, advanced by the Director on a beat with no
  player dice in it, becomes a real check — `initiativeFrom`'s four guards, each removing a case
  rather than arguing with it. The Director already runs on every narrated beat and its answer is
  already read mechanically by Go (`MoveWinds` winds a clock off it, `MoveCondition` charges a tag
  off it); this reads the step off the same answer. **`!rolled` is doing two jobs**: it is the
  one-roll-per-beat invariant — a beat has a move and a roll competing for two to four sentences,
  and `beatTrailer` puts ONE verdict last — and it is what keeps the turn inside thirty seconds.
  One cut, two problems.
  `resolveCheck`'s four functions take an `attempt{Actor, Text, Pin}` now. **`Pin` is the half
  that matters**: unpinned, the referee may still hand the roll to somebody else, which is what
  makes "close this wound for me" the healer's check; pinned, the actor is not its to choose and
  `checkRequest` re-asserts that in Go because a grammar KoboldCpp cannot parse is discarded
  silently. Nothing downstream needed a branch — `agents.OutcomeBlock` already names who was
  spared and `rules.Detail.Actor` is already "empty when it was the player", so the roll box shows
  the guard's dice with the guard's name on them the day this ships.
  **The world's dice are deliberately NOT two-phased.** A Roll button on a guard's attempt is a
  click with no decision behind it; the player finds out by reading the beat, which is how they
  found out about every roll before checks learned to stop and ask.
  **Only CLOSENESS carries when somebody acts on the player**, and the other two are left at zero
  on purpose. `npc_state.closeness` is a property of the pair, so it is as true of her reaching
  for him as of him reaching for her. `Request.Disposition` means *how the TARGET feels about the
  actor*, and what the schema holds is how the NPC feels about the PLAYER — the other direction.
  Carried across, a guard who loathes the player would take **-1 on hitting them**, which is not
  a smaller version of the right answer but the wrong sign, and a modifier with the wrong sign is
  worse than a missing one.
- **The scene's plan is written at the close and moved for free during the turn.** `planScene`
  runs in `EndScene`, in its own queue slot with its own `StagePlanning`, **after `openScene`** —
  the opening streams, so the player reads a paragraph while the planner generates, and putting
  it before would make those seconds the one moment in the app when nothing at all is on screen.
  Silent on failure, `tickWorldAtClose`'s contract rather than the chronicler's, and the
  difference is what the player loses: a scene that was not remembered is gone and they must be
  told, whereas a scene with no plan is byte-for-byte the game this was before plans existed.
  It does **not** retry itself within the scene — `shouldReplan` refuses a plan that does not
  exist, because the alternative is a generation every `PlanCooldown` beats forever in a campaign
  whose model is unreachable. The retry is the next close.
  **Moving the plan is free and revising it is not**, which is `placesNamedIn`'s split: Go decides
  whether the question is worth asking. `advanceStep` reads the Director's own answer, exactly as
  `MoveWinds` reads the catalog off that same answer; `blockAbsentSteps` reads the cast the turn
  already loaded; `blockPlanOnMove` fires off `followPlace`. Only `replan` costs a generation, on
  a fuse — every step spent, or the plan blocked by a move of place, or `PlanPatience` (3)
  narrated beats advancing nothing — with `PlanCooldown` (3) over all three routes. Every input to
  that fuse is **derived from rows**, `rollUp`'s and `worldtick`'s property: there is no counter to
  drift and nothing to migrate. It runs LAST in the beat, after `followPlace`, for that call's own
  reason — nothing waits on it, so the cost lands after the player has everything to read.
  `beatsSinceStep` counts **beats and not turns** (`RecentBeats`' finding: nine turns of talk is
  one beat) but resets on a step advanced on **any** row, because a voiced move stamps its step on
  the character's line.
- **`PlayView.Plan` carries the intent and never the steps.** `TickReport.Events`' argument: a
  rail saying "Sera Vane will name a price you cannot meet" is a spoiler with none of the details
  filed off. What the player gets is a name for what the scene is about — which a scene has never
  had — plus a spent/total count that says the scene is moving without saying what moved, the
  line a threat's `filled/segments` already walks two blocks up on the same rail.
- **A check is TWO calls with a player's decision between them, and `resolveCheck` is now four
  functions because of it.** `gatherCheck` reads (no model, no writes), `planCheck` asks the
  referee and walks on a target nobody holds, `checkRequest` builds the `rules.Request`, and
  `applyCheck` rolls and writes. The split is at the one place it can be: `rules.Resolve`
  assembles every modifier and sums them *before* it rolls, so above that line is model work
  and SQL and below it is arithmetic and writes. **`checkRequest` is called by both halves** —
  once to preview, once to resolve — which is what guarantees the numbers on screen are the
  numbers the dice use; a second builder would be a second chance to disagree. It takes
  `atTurn` as a parameter rather than reading the campaign, which is the load-bearing detail:
  the counter moves whenever a turn is appended, and the question may sit on screen for
  minutes.
  `Submit` ends at the question. `Roll` and `Decline` finish the beat, and all three go through
  **`finishBeat`** — the Director, the prose, the move cost, the threat clock, the voices and
  the wayfinder — which is one function precisely so those cannot drift into three copies. It
  must not be able to tell its callers apart beyond what `beatOutcome` carries. Two guards fall
  out unchanged and that is the argument the shape is right: `applyMoveCost`'s `!rolled` still
  stops a missed roll costing twice, and a WITHDRAWN check reaches it as a beat with no dice in
  it, so the world is entitled to press on one. **`dropAnsweredLine`** exists because the
  player's line is recorded before the referee is asked, so the second half's `buildInput` reads
  it into the history *and* receives it again as the thing being attempted — `Retry`'s problem,
  for `Retry`'s reason, with `Retry`'s fix.
  **`refuseWhilePending` is a free function** because `PlaceService.Travel` needs it too, and
  everything that writes into a beat has to call it: the queue cannot catch this state, since
  nothing is running and the campaign looks idle by every measure it has. It is checked BEFORE
  the model client in `Submit` and `Retry` — both are true when an endpoint goes away
  mid-check, and only this one describes something the player can act on.
- **`PlayView.Pending` is an assembled entry, not the stored row.** `PendingView` parses the
  plan and the preview in Go so the panel renders the same `rules.Modifier` the roll box does,
  rather than picking apart a JSON string in Svelte — in the one panel whose whole promise is
  that its numbers are the engine's. `Waiting` is a field rather than an inference from an empty
  `Kind`, because an action the referee could not classify is `KindOther` and renders as
  nothing, which is not the same as no question. It is best-effort throughout: a row whose JSON
  will not parse reports nothing pending rather than failing the view, since a screen that will
  not load is a campaign nobody can reach — and `Roll` clears the unreadable row when it hits
  the same failure.
- **A threat that lands becomes a CHARACTER, and it happens twice over.** `embody.go` holds the
  pass and the writer; `ThreatService.Embody` is the reviewed half and `embodyArrivalAtClose` the
  automatic one, and both end in the same `writeBody`. Three things about the write are
  load-bearing. The character is created with `CreateNPC` and therefore **not ephemeral** — a
  walk-on is what `ForgetWalkOns` deletes at the next close, and a monster the campaign just
  spent a generation building must not evaporate because the scene it arrived in was quiet. The
  traits are re-validated through `rules.NormalizeTrait` **at the write**, not trusted from the
  panel, because the review lets the player edit them and a trait is a permanent ±1 on every roll
  aimed at the thing for the rest of the campaign — `AcceptPlaces`' rule exactly. And the
  **`entity_id` link is written LAST**, because it is the column that says "this threat has a
  body": set before the body exists, it would leave a threat pointing at nothing.
- **The automatic pass runs BEFORE the opening beat, and that ordering is the point.**
  `openScene` builds `agents.Arrival`, so a body made after it would introduce a monster the app
  knows nothing about and put the character in the cast a scene late, having missed its own
  entrance. It takes its own queue slot and its own `StageEmbodying`, following
  `tickWorldAtClose` on both counts: two generations with two failure modes, and *any long
  backend step needs its own visible state*. It is **silent on failure** for that function's
  reason too — a scene must always be closable — and it retries itself for free, because
  `ArrivedThreat` is driven by the gap between `arrived_turn` and `announced_turn`, so a threat
  whose opening never ran is picked up again at the next close and this runs on that pass as
  well. Three gates stop a body that must not be made: no model; a threat that already has an
  `entity_id`, since that is one column and a second body would silently orphan the first
  character; and a threat already ANNOUNCED, whose scene has been and gone.
- **`arrivalOf` decides what the entrance may say, and what it withholds is the design.** The
  persona and the POSITIVE permanent tags go to the Narrator; the negative ones go under
  `arrivalBody`'s fence, never as a fact to state. Conditions are filtered out entirely — the
  opening already carries everyone's live tags through `Presence`, and what belongs here is what
  the thing IS. The character's own name beats the threat's where they differ, because the threat
  is often the description ("the thing in the flooded levels") and the cast holds what it is
  actually called.
- **`adversaryName` runs both name validators and neither alone is right.** `ProposedName` first,
  since it strips articles and title-cases, so "the Serpent Lord" and "Serpent Lord" are one
  character rather than two. But it refuses descriptions on purpose, and `ThreatService.Save`
  documents why a threat is *allowed* to be one — so `ProposedItemName` is the fallback, keeping
  the author's own casing. Refusing outright where `ProposedName` does would be the wrong trade:
  its strictness stands between free-text AGENT output and a permanent row, and this name was
  typed by the player in the World tab or already survived that gate as a proposal plus a click.
  A consequence worth knowing rather than fixing: a threat called "the guild's deadline" gets a
  character called "Guild's Deadline", which reads oddly and is still the honest thing to do —
  the app has exactly one concept for "something with tags the dice can reach".
- **The story may invent characters; they are ephemeral until something keeps them.** A
  bandit the Narrator describes exists only in prose, and prose cannot carry a wound. When
  the referee names a target nobody holds, or the player speaks to someone outside the cast,
  a **walk-on** is created — a normal NPC with `ephemeral = 1`. Neither path costs an extra
  LLM call: both reuse an answer an agent was already giving. At scene end, after the
  chronicler has run, walk-ons with no witnessed fact, no episode and no goal or disposition
  are forgotten, and `SceneReport.Forgotten` tells the player who left. Pruning is **skipped
  when the chronicle pass failed**: with no record written every walk-on looks forgettable,
  and an unreachable model must not quietly empty the cast. `agents.ProposedName` is the only
  thing between free text and a permanent row — it strips articles so "the bandit" and
  "Bandit" are one character, and refuses descriptions, placeholders and non-names.
- **`consequencesOf` had to learn about things, or the break reached the prose by no route at
  all.** `nameOf` returns `""` for an owner it cannot name and the effect is then dropped — so
  without an item branch a state the engine had committed to the database would never be
  narrated. That is exactly the defect `turns.effects` exists to fix, one owner kind later. An
  item is named by **its own name** rather than its owner's possessive, because an item name is
  already a description: "a plain sword is now broken" reads and "Kell's a plain sword" does not.
- **A scene inherits its place, and travel is a player action with no model call.** The
  inheritance lives in `store.CurrentScene`, not in `EndScene`, so it holds on every path that
  opens a scene — including the one where the model was unreachable and no opening beat was
  written. `PlaceService.Travel` repoints the scene and appends a **`RoleSystem`** turn, which
  the Narrator then reads as history like anything else that happened; attributing that line
  to the Narrator would put words in an agent's mouth that no model generated. **There is no
  reachability check**: `place_links.travel` is prose, never a number, and a missing link
  means "reachable, tell me how" rather than a wall — turning links into a graph the player
  must satisfy would make authoring one mandatory before anybody could walk anywhere.
- **The rail follows the prose, and a free Go scan decides whether that costs a call.** Travel
  was the ONLY thing that could ever change `scenes.place_id`, so a Narrator that walked the
  player down a stair left the rail in the taproom — and, worse than the rail, left that room's
  conditions riding on every roll through `rules.PlaceRiders`. Nothing in a narrated beat
  carries structure to read the move out of: the Narrator streams prose, and the Director runs
  BEFORE it, so it cannot report where the paragraph ended. Somebody has to read the finished
  text. `placesNamedIn` reads it first — `agents.Mentions`, the same whole-word boundary rule
  that decides who is in the room — and on the great majority of beats it finds nothing and
  **no model is asked anything at all**. Only a beat naming somewhere else runs
  `agents.Wayfinder` (~0.83s), and only for the half a scan cannot do: a place in the prose is
  not a place they went, and *"nobody's been down to the Salt Cellar since the flood"* names a
  room nobody entered. Same split as `AllowedMoves` and `mayVoice` — Go decides whether the
  question is worth asking, the model only answers it. It runs only when the NARRATOR answered
  (an NPC's turn is a line they say), only against places the map already holds — a room the
  story invents arrives the way it always has, through the chronicler's proposals at scene end
  — and it writes **no system turn**, unlike `Travel`: a click leaves no trace in the
  transcript and needs one, whereas here the paragraph the player just read IS the record.
  `Retry` does not re-ask, the scene's place not being the last row's to own.
- **The scan is loose on purpose, and prose is why.** Prose does not repeat proper nouns. Sent
  down into the Salt Cellar, a real Narrator wrote *"the basement air is thick with the stench
  of rotting cabbage"* — a paragraph unmistakably set in that room which contains neither its
  name nor any word of its name, and an exact-name scan asked nothing at all, which is the
  original defect reintroduced by the gate in front of it. Two widenings, both cheap. A single
  word of a name stands in for the whole of it at `MinPlaceWord` (**5**) runes or more: four
  would admit `keep`, `gate`, `road`, `hall` and `well`, which are ordinary English words
  before they are places, and a campaign with a keep in it would pay a call every time somebody
  was told to keep quiet. And the scan reads the **player's line as well as the beat**, which
  is what catches the synonym case — they said "salt cellar" even though the Narrator wrote
  "basement". That line reaches the model too, as `WayfinderInput.Said`, labelled as intent and
  overruled in the same breath (*"That is what they meant to do, not what happened. The
  paragraph decides."*), because a model handed an intention honours it and every "I set out
  for the keep" would arrive — measured, and it does not. Whole-name matches are offered before
  single-word ones, since the cap is a prompt budget and the place the beat actually named must
  not be the one that falls off the end of it. A false positive costs one call answering "still
  here"; a false negative costs the whole feature on that beat, silently.
- **A nudge is applied and a close is proposed, and the asymmetry is the point.** An objective
  `move` of ±1 lands immediately through `UpdateObjective` with `MovedByChronicler`, because it
  is one clamped rung, it is logged in `objective_log` beside what was proposed, and it is
  reversible in a click. `achieved` and `abandoned` are downgraded to a `proposals` row:
  completing a quest is the payload of the whole system, a model firing it unattended will fire
  it wrong, and unlike a disposition swing the player cannot undo it in their head. Objectives
  are offered to the chronicler as handles (`o1`), exactly as the skill check offers entities as
  `t1`, and a handle matching nothing resolves to none rather than to a ghost. A proposed item
  arrives with **no grant and no quantity** — a model that decides an item is worth +1 has
  decided the difficulty of every future roll — and a proposed place is created `ephemeral`,
  promoted by editing it, exactly as a walk-on is. `ProposalService.Accept` writes the real row
  FIRST and resolves the proposal second, so a refused write leaves the suggestion in the
  review rather than consuming it.
- **The skill check is offered the CAST, not the tag owners.** `resolveCheck` once built its
  list of possible targets by grouping `AllActiveTags` by owner, so an NPC with no tags yet
  never appeared — and `resolveOps` drops any op owned by `target` when there is no target.
  An unmarked enemy could never take its first wound, which meant none ever did. Three faults
  compounded: the list omitted them, the prompt showed a store id rather than a name, and
  `parsePlan` ran the answer through `NormalizeSlug`, rewriting `chr_9f2c…` into `chr-9f2c…`
  — while the grammar's `name` class excluded the underscore, so a correct id was unemittable
  anyway. Entities are now offered as `Name (id: t1)` and `resolveTarget` maps the answer
  back; a target matching nobody present resolves to none rather than to a ghost.
- **A scene is the unit the player reads and the model is prompted with.** The transcript and
  `buildInput`'s history both come from `SceneTurns`, not `RecentTurns`. Campaign-wide reads
  meant ending a scene left the same turns on screen — the button visibly did nothing — and
  the Narrator kept answering a situation the player had already left, despite the summary
  that exists precisely to replace it. `RecentTurns` survives for the two callers that really
  do mean "the last thing that happened", chiefly `Retry` finding the reply to rewrite. And a
  scene has to FIT, which for thirteen milestones it did not: `HistoryTurns` was 12 rows on an
  unmeasured guess, one row is not one beat, and a scene in a real campaign ran to 25 — so the
  window clipped the middle of the thing on screen, and what fell off was not summarised but
  simply gone, the summary being written at scene END. It is 40 now, sized against measured
  turn lengths rather than against a feeling about the context window; the arithmetic is on the
  constant.
- **Ending a scene is a transition, not a stop.** `EndScene` chronicles, expires, prunes
  walk-ons, closes, and then has the Narrator *open the next scene* with a streamed beat
  (`Narrator.Open`, `internal/agents/opening.go`). Without it the player is handed a blank
  transcript and a cursor. The opening prompt spends more words on prohibitions than
  instructions — no fight, no disaster, no deciding what the player does — because a model
  asked to "open a scene" will otherwise resolve one. It is best-effort like the chronicle,
  with its own `SceneReport.OpenErrorCode`: "the scene was not remembered" and "the next scene
  has no opening" are different failures with different consequences.
- **An NPC can be the one attempting something, and nothing could heal anybody until it was.**
  The reported symptom was a healer who never rolled: the player asked her to tend a wound, she
  answered in prose that she would, and `wounded` stayed on him for twenty-eight turns and two
  scenes while the fiction described him mending. THREE independent things had to be true for
  that, and each was invisible behind the other two.
  (1) The **referee could only ever ADD**. The `op` rule had no op kind in it and `normalizeOps`
  hardcoded `OpAdd` with a comment saying so, while `store.ApplyEffects`, `resolveOps` and the
  loremaster's rider grammar had all supported removal the whole time. `wounded` is
  until-healed, which `ExpiresAt` never clears, so the only path that could lift one was the
  character sheet's manual button. Healing, curing, calming and sobering were structurally
  impossible in play — not rare, impossible.
  (2) The **actor was hardcoded to the player**. `rules.Resolve` has always taken participants
  either way round (the removed tactics code resolved every enemy attack with the NPC as actor)
  and nothing in the turn loop ever built one, so the best roll constructible for "she tends my
  wound" was the player tending it himself.
  (3) The **router sent it to dialogue**, because the player had spoken.
  All three are fixed: `CheckPlan.Actor` names who is attempting it (a handle, defaulting to the
  player, resolved by the same function that resolves the target — the player answers to
  `actor`, which is the handle `owner` already uses); `op` is in the grammar with `opkind ::=
  "add" | "remove"`; and the router routes a REQUEST for something to be done to the referee.
  `rules.KindMend` is the kind, so a rider can gate on healing at all. Measured 3/3 on a real
  model: `kind=mend`, the healer named as actor, `remove wounded` on the success bands — and
  end to end she now fails sometimes, which is the point.
- **An exchange has to be ended by someone.** `ScopeExchange` expires at `BoundaryExchange`,
  but for a long time nothing ever passed that boundary — `ExpireBoundary` was only ever
  called at scene end — so an exchange tag behaved exactly like a scene one and a `flanking`
  bonus earned three turns earlier was still being added to the roll. `resolveCheck` now calls
  `ExpireExchange` after applying effects, filtered to `created_turn < turn` so a tag is not
  retired by the very check that created it.
- **A room with three people in it had one mouth, and the fix is two Go rules rather than an
  agent.** Only ever one character could answer a beat. On a NARRATED beat the Director names at
  most one speaker; on a DIALOGUE turn it was worse than a limit — addressing somebody routes the
  turn straight to them and the Director is skipped, so nothing in the loop could ask whether
  anybody else had something to say, and a player talking to one of two characters could go a
  whole scene without hearing the other. `voiceSlots` replaces the old `mayVoice` boolean with a
  budget counted per BEAT (`MaxVoices` 2, minus whatever the previous beat spent), and
  `SessionService.answerBack` fills it. **The model was asked first and could not answer.** The
  first version was an agent — one grammar-constrained call handed the line and the wants, asking
  whether anybody had a reason to speak into it. Measured on a 26B Q4 against a charged line and a
  dull one, five runs each: the shipping prompt answered nobody **5/5 on the charged line and
  somebody 4/5 on the dull one** — inverted, which is what noise looks like wearing a judgement's
  clothes — and two looser phrasings answered somebody 5/5 on both. Giving it a `nobody` handle in
  the grammar, `StayHandle`'s fix, changed nothing; the Director's own `speaker` came back empty
  **6/6** on the same scene. The question is not one this model can answer at any prompt. So the
  agent was **deleted rather than tuned**, and what replaced it reads facts: `namedIn` is the cue
  (whoever a character NAMED may answer them, via `agents.MentionsPerson`) and `silentTooLong` is
  the fuse (`SilenceLimit` 3 beats, `PatienceLimit`'s shape one system over — that rule exists
  because a scene where nobody rolls is a scene where nothing can go wrong, this one because a
  scene where the player talks to one person is a scene where the other never speaks). **Both are
  needed**: names alone measured 1 of 6 on one pass and 0 of 6 on the next, because prose does not
  repeat proper nouns — the wayfinder's finding about places, arriving at people, and the reason
  `MentionsPerson` lets any part of a name at `MinNameWord` (4) stand in for the whole. On a scene
  shaped like the actual complaint the silent character cut in on beat three and the next reply
  named him back, which is the fuse starting it and the cue carrying it. Speaking RESETS the fuse,
  so no one person can fire it twice running, and the budget caps the beat regardless.
- **A threat is an objective the WORLD holds, and the move that teased it for three scenes is
  what loads it.** `show-a-sign-of-an-approaching-threat` is soft, cheap, available on three of
  four bands, and its gloss says outright *"Not its arrival"* — and nothing recorded that it had
  ever fired, so it could foreshadow forever and the thing it foreshadowed never became
  anything. `threats` (migration 024) is `014_objectives.sql` read from the other side: a named
  intention, a coarse ladder, a status, an audit log. **The status vocabulary is `npc_state`'s
  and `objectives`' verbatim** — `active` is gathering, `blocked` is the player having stalled it
  (and a blocked threat does not wind, which is what makes stalling one worth doing), `achieved`
  is the world getting what it wanted, `abandoned` is averted. "Achieved" reads oddly for a
  monster until you read it from the monster's side; the label is an i18n key and says *Arrived*.
  What the four cannot say is "it landed and no opening has said so yet", and that is **two
  nullable turn columns rather than a fifth word** — `arrived_turn` and `announced_turn`, `*int`
  because turn zero is a real turn. The gap between them is what makes the announcement **retry
  itself**: the opening is best-effort with its own `OpenErrorCode`, so a clock that filled on a
  close with no model reachable is picked up at the next one. Three things wind it, all decided
  in Go: a **`winds`** move (an eighth load-time panic, `Condition`'s rule inverted — only a SOFT
  move may carry it, because a hard move has already charged for the beat), **every scene close**,
  and **two on a calm one**, which is what stops a breather being free. Winding is deliberately
  **not** inside the `!rolled` guard `MoveCondition` uses: that guard stops a missed roll costing
  twice, and a clock is not a charge on the player. The **nearest** threat is wound, never all of
  them — spreading it leaves four things three-quarters ready forever, which is the complaint with
  more bookkeeping. On arrival the next scene is forced `pressing` and `OpeningInput.Arrival`
  reaches `openingPaceRule`, which overrides the disaster ban by name; **no system turn is
  written**, Go writing no narrative prose anywhere, so the opening beat the player reads IS the
  record. `ThreatService` is the thirteenth service rather than an arm of `CanonService`, and the
  reason is that file's own hard line — canon is authored and never decays, while a threat is
  authored AND moves in play unattended. It is the first thing in the app that is both.
- **The world moves on its own now, on one scene close in `TickEvery` (3).** `AdvanceWorld` was
  the only off-screen motion in the app and it was 100% manual — a button, no timer anywhere in
  the repo — so the world moved exactly as often as the player remembered to move it. It is
  budgeted like the historian's fold and **its trigger is derived rather than counted**:
  `LastWorldTick` plus `ClosedScenesSince` answer "how many closes since the last pass that
  actually ran", so there is no counter to drift and nothing to migrate — `rollUp`'s property and
  its reason. `world_tick_log` (migration 025) does two jobs, which is why it is a table: it is
  the audit trail an unattended goal-rewrite needs, and it is the counter. **`error_code` is what
  makes it self-correcting** — a close with no model reachable writes a row for the record and
  does NOT move the counter, so the next close fires. **The queue hazard is the load-bearing
  detail**: `session.Queue.Run` REFUSES rather than blocks, returning `ERR_BUSY` immediately, so
  `advanceWorld` was split out of `AdvanceWorld` (the exported one takes a slot; the pass a close
  calls does not). Calling the exported one from inside `EndScene` would have been refused on
  every close, silently, forever. `AutoTicksPerClose` is **1** against the button's 4, and the
  arithmetic is the argument: the fold is 0.2 generations per close, one entity every third close
  is 0.33, four would be 1.33 and most of what the pass is doing. It runs **after `ForgetWalkOns`**
  — that step runs before `store.EndScene`, and ticking a walk-on about to be deleted spends a
  call and writes an episode onto an owner that stops existing — and **before the opening**, which
  is the curtain on a world that has already moved. Silent on failure, the fold's precedent, and
  it adds **no events and no count to `SceneReport`**: `TickReport.Events` is hidden behind a
  deliberate reveal for the whole feature's reason, and "three things happened while you were
  away" is that spoiler with the details filed off. It gets `StageAdvancing`, because a close
  that takes a few seconds longer for no visible reason reads as a hang.
- **Go decides whether anyone may answer; the Director decides who.** A spontaneous line is a
  second ~5s generation on a sequential server, so how OFTEN one may happen is a budget, not a
  judgement about a sentence — the same split as `AllowedMoves` and `scenes.pace`. `voiceSlots` is that budget: a
  beat may hold `MaxVoices` (2) character lines, less whatever the previous beat spent, so a
  chorus buys silence and a quiet beat buys a room (a cast that answers everything doubles every
  turn in the game, and speaking up stops meaning anything when it is not a choice). It was a
  boolean allowing exactly one until the entry above. There was a second rule suppressing answers during a fight, back when a fight was a
  board the engine resolved a round of every turn; a fight turn is an ordinary turn now and
  there is nothing left to except. If the player wants
  a conversation they address someone: `npc_talk` costs nothing extra. The *who* rides on the
  Director's existing call as a `speaker` field — it already has the pressures and the cast in
  front of it — and the field is **absent from the grammar** when nobody may answer, because a
  question whose only correct answer is "nobody" is one a small model answers wrongly. The
  prompt spends most of its words arguing for silence for the same reason.
- **Retry rewrites the last row, not the beat.** One player input is no longer one reply, so
  the old rule — last two turns must be a player line then a reply — found the answer sitting
  behind the narration and refused to retry anything at all. `lastBeat` walks back to the
  player line and hands the narration between them to the character as `Happening`. Only the
  final row is replaced: re-running the whole beat would destroy a narration the player was
  happy with to get a different reply out of it, which is the argument the edit and delete
  catalogs already make.
- **The Director runs only when the Narrator answers.** An NPC already knows what they want
  from their digest, and handing them a "move" pushes them into narrating the world, which
  `npc.go:47` forbids outright. It also keeps the extra second off dialogue turns, which are
  the most common kind.
- **The digest inspector is built from the same reads as the turn, and the one thing it cannot
  reproduce is the query.** `CastService.member` used to build its digest from `ActiveTags`
  with no episodes and no facts, while `npcInput` built the real one from `EffectiveTags` with
  both — so the one screen whose whole promise is that it does not lie about what an NPC knows
  showed a digest missing the memory half and every tag the character's gear granted them, and
  an author looking for a memory that was there concluded memory was broken. It now makes the
  same reads. It still cannot match exactly: on a turn, `FactsKnownBy` narrows the witnessed
  set by FTS against the line the player just typed, and a roster has no such line, so the
  inspector passes an empty query and shows the unfiltered pool that narrowing draws from.
  `cast.digestHint` says that rather than claiming the text is exact. `CastMember.Tags` stays
  the WRITTEN set, because it feeds the sheet and a granted tag has no row to clear.
- **The play rail shows the room and the wants, and both had to be added to `PlayView` first.**
  It carried a bare `store.Place`, so the rail could name the room and not say what was true of
  it — while those conditions were riding on every roll made there. `PlayView.Place` is the
  assembled `PlaceEntry` now (conditions, ways out, `ParentName`), and `CastEntry` carries
  `ShortTermGoal`, `NextStep` and `DispositionReason` — deliberately the same three fields
  `memory.Pressures` hands the Narrator, on the reasoning that already made `Present` the
  pressures' own approximation: a rail disagreeing with the prompt about what the world wants
  from the player is worse than no rail. They cost nothing to carry, since `castOf` already read
  `store.NPCState` for the disposition and threw the rest of the row away. A place condition is
  rendered with its **scope** when it is not campaign-scoped, which is how an authored fact about
  the room reads differently from one a roll just made.
- **`PlayView.Review` is why the scene-end passes are visible from the play screen.** Everything
  the chronicler and the plot checker produce lands in a tab the player is not looking at — the
  proposals in the journal, the continuity notes in the world — so a scene that suggested three
  places and a finished quest looked, from Play, exactly like one that suggested nothing.
  `ReviewCounts` rides on the view rather than being fetched, because this screen already
  refreshes on precisely the schedule those numbers change on: every turn, and at scene end,
  where `EndScene` returns a `PlayView` of its own. `SceneReview.svelte` unfolds `Proposals.svelte`
  **verbatim** and unfolds itself only on a scene end, never on an ordinary turn. Contradictions
  are **counted and not ruled on there**: one cites a rule id and means nothing without the rule,
  so a dismiss button with that rule off screen would be a control whose only use is clearing a
  warning unread — it links to the World tab instead. `ProposalService.Count` was deleted; its
  doc said it existed for this badge and nothing ever called it.
- **The rail and the prompt must agree about who is in the room.** `presentIn` answers "who is
  here" once — whoever spoke in this scene, plus whoever its prose named — and both
  `memory.Pressures` and `PlayView.Cast` are built from it. They take different amounts:
  `MaxPressures` (4) is a prompt budget, keeping the format directives at the end where a small
  model weights them, and `RailLimit` (8) is a screen with no such constraint. A second rule
  for the screen would mean the player and the Narrator looking at different casts. It is still
  an approximation — **there is no presence model** — and places replace it.
- **A MENTION is not a summons, and for thirteen milestones the two agents that decide who can
  be acted on were handed the whole cast.** The rail and the pressure block were built from
  `presentIn`; the router's "Characters present" list and the referee's "Others present" list
  were both `store.NPCs`, which is every character the campaign has ever held. So a guard the
  player robbed three scenes ago, in another district, was a name the router could route into
  conversation and a handle the referee could pick as a target — and the reported symptom was
  exactly that: a line RECOUNTING the theft came back as dice against the man it was about, in
  a room he was not in. Both lists are `presentAmong` now (the pure half of `presentIn`, so
  `resolveCheck` reuses the cast it has already loaded rather than querying again), at
  `RailLimit` rather than `MaxPressures` — the pressure block is a budget for what four people
  *want*, but this list decides what may be acted on at all and must not be narrower than the
  faces the player can click. **Narrowing the list alone buys nothing**, which is the part that
  is not guessable: `walkOn` deduplicates by name precisely so "the bandit" and "Bandit" are one
  character, so the referee answering the bare word "guard" finds the row that was left out of
  the prompt on purpose and hands it straight back. `offstage` is the guard on both walk-on
  paths and on the router's answer — a name **nobody** holds is a person the Narrator just
  introduced and still becomes a walk-on, a name the cast holds but the scene does not is
  somebody who is elsewhere. An offstage routing decision drops to `narrate`, the router's own
  documented fallback, which also skips a ~6s referee call; an offstage referee target resolves
  to none, exactly as an action on nobody in particular always has. The **addressee path is
  deliberately not filtered**: the player clicking a face is a fact rather than a guess, and the
  rail already shows them who is present. The router prompt learns the tense as well, because a
  guard nobody has created yet is not in the cast to be filtered out — recounting a settled
  outcome is narration, and a person named inside a memory is not being spoken to, so `target`
  is whoever is being TOLD. **Both halves were measured and both earn their place.** Against a
  26B Q4, five runs per line, with the guard in the list: the old prompt routed *"slipping the
  map out of the guard's satchel while he argued with the carter"* to `skill_check` at that
  guard **5/5**, and *"The Gate Guard had it in his satchel"*, said to somebody else entirely,
  to `npc_talk` at the guard **5/5**. The paragraph alone takes both to the right answer 5/5,
  with the third line correctly targeting the person being told. Which is to say the prompt
  fixes the judgement and the presence filter makes the wrong answer unemittable — the same
  division of labour as `AllowedMoves` and `StayHandle`, where the cheap wrong alternative is
  removed rather than argued with. The live test keeps `The Gate Guard` in its `present` list
  deliberately: filter him out and the recounting cases stop testing anything.
- **The player can correct who is in the room, and the correction beats the scan.** The
  presence approximation has one failure the person playing can see and the engine cannot:
  somebody who walked out three beats ago is still NAMED in the transcript, so `presentAmong`
  keeps finding them — they stay in the rail, go on pressing the Narrator with what they want,
  and go on being reachable by the router and the referee. `scene_absences` (migration 021) is
  the fix and `SessionService.SetPresence` is the one way in. The row is applied **inside** the
  scan rather than over its result, so a person sent out does not occupy one of the `limit`
  places and push out somebody who is actually there — with `MaxPressures` at 4 that would cost
  a pressure line for a character standing in front of the player. It is scoped to the SCENE,
  because presence is: a new scene recomputes from an empty transcript, so the rows stop
  applying rather than needing clearing, and what is left is a record of who was sent out and
  when. **No system turn is written for it, unlike `PlaceService.Travel`.** That line would have
  to say "X leaves" in the campaign's narrative language, and Go writes no narrative prose
  anywhere in this app — the same reason the chronicler's disposition reason is left alone. This
  is the player correcting what the ENGINE believes about the room, not narrating a departure;
  if they want the story to say she left, they type it. `CastEntry.SentOut` is a separate flag
  from `Present` because the rail needs to tell "somebody deliberately removed them" from "this
  scene has not been about them", which is the ordinary state of most of the cast: without it
  the way back would have to be drawn against everyone the campaign has ever held. The undo
  DELETES the row rather than flagging it, so the scan genuinely decides again — a control that
  looks like an undo and is not is worse than no control — and the player character is refused
  outright rather than merely left out of the UI, since a row saying they are absent would empty
  the pressure block and take the actor out of their own skill checks.
- **Composing proposes into a draft; only the trait half touches the database.** Field rows land
  in `CharacterCard.svelte`'s local draft and the parent's form (`onmeta`), so nothing is written
  until Save — and every row shows `current → proposed` so replacing something the author typed
  is never silent. A character with no row yet is the commonest case, so accepted traits and
  goals are handed up through `onpending` and committed by `Cast.svelte` the moment `Save`
  creates one, in the same block that already commits an imported card and portrait. A failed
  reader pass sets `Proposals.ErrorCode` and **keeps the fields**: a minute of generation must
  not be lost because the cheap call after it timed out.
- **Off-screen events are witnessed by the entity, not the player.** That is the whole point
  of `AdvanceWorld`: the world changes unobserved and the player learns of it by asking
  someone who was there. The UI hides the event list behind a deliberate reveal for the same
  reason.
- **A tick must be told what was already tried.** Measured: without prior attempts, five
  consecutive ticks produced the same beat five times. With them, four ticks produced a chain
  of distinct escalating beats. `recentAttempts` in `worldtick.go` feeds it.
- **A campaign has a REGISTER, and it decides what a model is offered rather than what the engine
  accepts.** `campaigns.register` (migration 028) is `standard` | `intimate`, defaulting to
  standard, and it reaches four places from `internal/app`: the referee's condition vocabulary
  (`s.vocabulary`, which narrows the built-in half only — slugs a campaign has actually USED come
  back whatever the register says, since they are already on rows and withholding them would
  leave the referee unable to name a condition it can see on the sheet), the reader's trait
  vocabulary (`readRequest.register`), `agents.AllowedMoves` in `direct()`, and the three prose
  prompts as `agents.registerDirective`. Unlike `narrative_lang` it is freely changeable: a
  language decides what memory is WRITTEN in and switching leaves the store bilingual, whereas
  this only decides what is offered next turn.
- **Closeness moves in the turn loop and nothing unattended brings it down.** `feelingsToward`
  returns it beside standing and disposition (as a `feelings` struct — three bare `int` returns
  in a row are three chances to transpose two of them); `rules.BondRiders(closeness)` is appended
  next to `PlaceRiders` in `resolveCheck`, so it reaches the dice as one kind-scoped rider worth
  at most +1; and `Resolve` reports `Result.ClosenessShift` beside `Result.DispositionShift`,
  which `store.AdjustFeelings` writes in ONE upsert after `ApplyEffects`.
  **The engine owns WHEN a feeling moves and this package owns WHERE it lands**, which is the
  whole shape of the thing. `Resolve` applies the "somebody on the other side of it, and not
  yourself" guard to both axes at once, so nothing here restates it; `resolveCheck`'s own
  `actorID == pc.ID && plan.Target != "" && plan.Target != pc.ID` asks a different question — is
  this a row we may write at all, given the schema holds one feeling per NPC and it is their
  feeling about the PLAYER. Best-effort for its reason: a relationship that fails to move must
  not cost the player the roll it came from. The arithmetic is in `internal/rules` and not here,
  because that is the half that has to be pure and replay identically from `(seed, turn)`.
  **The chronicler deliberately does NOT move it**, which is the one thing left undone. Its
  `updates` array would be a fifth thing on the riskiest agent in the app, whose arrays are last
  in its root rule and cost a measured +22% each — so Go raises it from a clean advance and
  `CastService.Save` is the only thing that can lower it, by hand, on the sheet.

## Architecture

**A service is a struct, not a file, and three of them are spread over several.** Wails binds
`(service struct, exported method name)` and is entirely file-agnostic — proven by
`canoncompose.go`, whose methods land in `canonservice.ts`, and by `worldtick.go`, whose
`AdvanceWorld` lands in `sessionservice.ts`. So splitting a service across files is free, and
`SessionService` is split across **seventeen**, because one file had reached 3547 lines:

| File | Holds |
|---|---|
| `sessionservice.go` | the struct, the queue, and the events it emits |
| `playview.go` | `View`, the rail, `Journal` — what the play screen reads |
| `turnloop.go` | `Submit`: the first half of a turn, up to the question a check asks |
| `wayfind.go` | following the prose when it walks the player somewhere else |
| `retry.go` | rewriting the last reply without re-running the turn behind it |
| `prompts.go` | `buildInput`, `npcInput` and the situation blocks they assemble |
| `beats.go` | the Director's move, and who answers out loud |
| `presence.go` | who is in the room, and cast lookup by name or id |
| `sceneclose.go` | `EndScene`, `openScene`, the pace of the next one |
| `chronicling.go` | the scene-end passes and what they change |
| `checkturn.go` | what the referee is asked, and what a roll makes true |
| `plan.go` | what the scene is for: writing it, offering it, and moving it |
| `initiative.go` | when the world rolls its own dice, and who holds them |
| `roll.go` | the question a check asks, and the half of a beat that runs once it is answered |
| `transcript.go` | editing the record after the fact |
| `worldtick.go` | the world moving off-screen |
| `rollup.go` | the summary pyramid |

`CharacterService` is split the same way and for the same reason — 769 lines holding four
jobs with nothing in common but the receiver: `characterread.go` (the reader's one call and its
accept path), `charactercompose.go` (notes into the eight card fields, plus the notes column
itself), `cardimport.go` (the hostile-input path, where a SillyTavern card's
`system_prompt` and `post_history_instructions` are dropped) and `charactertraits.go`. What is
left in `characterservice.go` is the struct and the plain sheet reads and writes.

The boundaries are the ones the TEST files already drew — `follow_test.go`, `voice_test.go`,
`presence_test.go`, `rail_test.go` — which is the evidence they are real rather than tidy. Two
are worth knowing because position had disguised them: `findByID`/`findByName` sat among the
skill check and are generic cast lookup used from four places, and
`gearBlock`/`wornBlock`/`carriedBy` sat there too while serving `buildInput`, `openScene` and
`npcInput`. Only `itemHandles` was ever the check's.

**The length had a measurable cost, and it was doc comments.** FIVE times, a helper was
inserted between a doc block and the function it described, leaving the doc on the wrong
function and the right one undocumented — `applyMoveCost`, `openScene`, `resolveCheck`,
`pressures` and `findByName`. Nobody scrolling 3500 lines noticed. That is the argument for
keeping these files at a few hundred lines each, and it is why the split is worth its diff.

`CanonService` borrows `SettingsService` for the model client its composer needs, which is why
settings must start first. It once borrowed it to count canon tokens with the loaded model's own
tokeniser, and that is deliberately gone: the play path builds canon under `canon.Estimate`, so a
preview counting any other way was exact about tokens and wrong about the only question the
preview is asked — whether this canon will fit. Estimate errs high, so the screen said eight rules
fit while the turn sent six and the omitted count said nothing was dropped. and `CanonService`, `CharacterService`,
`PlaceService` and `SessionService` are handed the *same* `modelQueues` (`queues.go`), because a card reading, a
world reading and a player's turn are all model calls and KoboldCpp does one thing at a time.
