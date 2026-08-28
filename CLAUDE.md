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

- **GBNF `{m,n}` repetition works on 1.119, and only `premise.go` uses it.** Verified with a
  rule admitting exactly one string, because the failure mode is silent: an unsupported bound
  would be a grammar KoboldCpp discards, leaving generation completely unconstrained. Worth
  knowing before hand-rolling another length guard in Go.
- **Grammars are compact — no whitespace rule — except the plot checker and the loremaster's
  RULES pass.** A permissive `ws ::= [ 	
]*` lets the model pretty-print, and every space is a
  generated token: removing it cut a skill check from 208 tokens to 145. Both exceptions are the
  SAME failure, and it is not about tokens: straight after `[` the cheapest continuation is `]`,
  so a compact grammar around a big array biases the model into answering nothing. Compact, the
  plot checker reported zero problems on a blatant contradiction three runs out of three
  (`plotcheck.go`), and `BuildRulesGrammar` answered `{"rules":[]}` to a full page of world notes
  — 0, 0, 0 rules against 8, 8, 8 with `ws` at the array boundary, and 392ms once the prompt was
  cached, which is what an instant refusal looks like from behind a stopwatch. Two limits are
  measured and worth keeping. Space the ARRAY BOUNDARY only: spacing every field of every rule as
  well measured 8, 7, 8 and no faster. And the fix is not "drop the grammar" — with none at all,
  three runs out of three came back unparseable (`apply` as a string, `on_partial` as an object).
  The loremaster's other two passes stay compact and are fine on the same model, which says this
  is about the size of the shape after the bracket rather than the bracket: a faction is six flat
  fields, a rule is four nested lists with a rider hanging off it.
- **Prose rules require a leading alphanumeric.** `"\"" [chars]* "\""` accepts `""` and `","`,
  and a real tick once returned an event of exactly `,`.
- **GBNF failures are SILENT.** A grammar KoboldCpp cannot parse is discarded and generation
  proceeds completely unconstrained, with no error. An escaped backslash in a character class
  (`[^"\]`) triggers exactly this — use `[^"]` or a positive class. Because of it, agent
  output is parsed as untrusted text every time, whatever grammar was sent.
- **Name the player in prompts; never write "them".** Measured: with an anonymous pronoun a
  model aimed an NPC's hatred at whichever character the *reason text* mentioned rather than
  at the person in front of it, because "you" meaning the player and "you" meaning the NPC
  collide. Naming them, and repeating the name, fixed refusals outright.
- **Feelings are rendered as words, not numbers.** "you distrust them" drives behaviour;
  "-2" does not. Same for faction standing.
- **The catalog overrules the model on tag semantics.** `internal/rules/tags/*.json` holds
  canonical polarity, scope and localized labels. Measured: a real model proposed `wounded`
  as polarity **+1**, scope **exchange** — a wound as a benefit that expires immediately.
  Structure it gets right; meaning it does not. English defines mechanics, other languages
  translate only.
- **Agents use `/v1/chat/completions`, never `/api/v1/generate`.** Measured against 1.119
  with an instruct model, raw completion returned an **empty string** for a plain
  instruction: it bypasses the model's chat template, so the model sees a shape it was never
  tuned on and emits EOS immediately. The chat endpoint applies the template (jinja), honours
  `grammar`, and streams. `Generate`/`Stream` are kept for base models but agents must not use
  them. Chat stream frames differ: `{"choices":[{"delta":{"content":...}}]}` ending in `[DONE]`.
- **KoboldCpp serves one model and generates sequentially.** The four agents are one model
  wearing four hats, differentiated by system prompt, samplers, and GBNF grammar. Nothing runs
  in parallel, so LLM calls per turn are a budget and background work never runs during a turn.
- **Go rolls the dice, the LLM only classifies and narrates.** All dice math lives in
  `internal/rules` — pure, deterministic, seeded per campaign, testable with zero LLM calls.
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
- **Objectives reach the prose agents and never the referee.** `## What <Name> is working on`
  goes to the Narrator and the Opening as WANTS rather than instructions, with the closing line
  saying to put the world in the way of them — handed a bare list a model reports it back, the
  same finding as the pressure block's. The skill check gets none of it, and that is the
  load-bearing half: the referee is already choosing consequences for all three bands, so a
  referee that knows the player needs this roll to succeed will decide that it does. Only OPEN
  objectives are rendered — a finished quest is not a want and an abandoned one is the opposite
  of one. Progress is a four-rung ladder shown as **words** (`just begun / underway / nearly
  there / done`), for the reason dispositions are words: "nearly there" drives prose and "2"
  does not, and a percentage invites arithmetic on a story. The status vocabulary is
  `npc_state`'s and `factions`' verbatim; a fifth list meaning the same four things is how a
  codebase acquires two words for one state.
- **Completing a quest is a player action, and every movement is logged.** `objective_log`
  records what was proposed beside what landed with a `source` of `player` or `chronicler`,
  because a quest that quietly advanced two rungs is invisible and by the time it matters the
  scene that moved it is twenty turns back — the same argument as `chronicle_log`, harder.
  Progress is CLAMPED rather than refused (asking for a fifth rung means "as far as it goes",
  and refusing loses a movement that was directionally right), and reaching the top rung does
  not close anything: `Close` is its own method with no path from an agent to it. When the
  chronicler is wired in it will propose `achieved` and `abandoned` rather than apply them.
- **An item's mechanical arm is a DERIVED tag, composed at read time and never written.** The
  reason is two lines of `001_init.sql`: `idx_tags_active_unique` allows one active `armed` per
  owner, and `AddTag` returns the existing row for a duplicate rather than erroring — so two
  swords writing tags would share one, and dropping the first would retire the tag the second
  was relying on. A wrong modifier on every roll afterwards, with nothing in the data to show
  where it went. `store.GrantedTags` composes them, `EffectiveTags` is written-plus-granted
  with a **written tag winning** (a wound somebody rolled for is a fact about them), and
  `AllEffectiveTags` does the whole cast in two queries for the three callers that want
  everyone at once. Five call sites read effective rather than active: the actor and the
  target list in `resolveCheck`, `buildInput`, `openScene`, and the play screen's rail. The
  **character sheet deliberately does not** — a granted tag cannot be cleared on its own, so
  listing one beside a "clear this condition" button offers an action that cannot work; the
  sheet shows what an item grants against the item. `internal/rules` never learns the word
  "item". `GrantedTags` also suppresses anything **`held`** while `disarmed` is on the owner:
  keyed on that flag rather than on a notion of "weapon", because the schema has no such notion
  and a signet ring goes on working when the sword is on the floor.
- **"You have to be wearing it" and "you have to be holding it" are two flags, and for one
  milestone they were one.** 013 gave items `needs_equipped` and `GrantedTags` used it for two
  jobs: gating the grant on `equipped`, and deciding whether `disarmed` suppresses it. For a
  sword those are the same question and the conflation never showed. An outfit is where it
  shows, immediately and both ways round: mail has to be worn to count, so the flag must be on
  — and having a blade knocked away would then strip the armour off with it; leave it off and
  taking the mail off would not stop it granting. Migration 022 adds **`held`** and backfills
  `held = needs_equipped`, which is the whole safety argument — every row written before it
  behaves identically after, and the split is visible only on rows written since. A default of 0
  with no backfill would have un-suppressed every sword in every campaign at once, which is a
  wrong ±1 on every roll with nothing in the data to explain it. The two are deliberately **not
  constrained to imply each other**: `held` without `needs_equipped` is coherent (a thing
  strapped on that counts until your hands are taken), and a CHECK forbidding it would be that
  table having an opinion about gear it has no way to hold.
- **A grant comes from the condition catalog or it is not a grant.** `normalizeGrant` resolves
  the slug through `rules.Canonical` and takes the polarity from there; an invented slug is
  dropped, not kept. Unlike a condition a missed roll writes, which expires, a grant applies to
  every roll for as long as the thing is carried — so a strength nobody agreed on is the
  difficulty of the rest of the campaign, set by whoever happened to type the row. **No unique
  index on `(owner_id, slug)`**: two daggers are two rows, because they are two things and are
  dropped separately. Resources fall out of the same row — the grant applies while `qty > 0`
  and `empty_slug` applies at zero, so one `rations` row with `empty_slug: exhausted` is supply
  pressure with nothing new invented. Money is `kind='money'` with grants forced empty: it buys
  things, it does not modify rolls.
- **What a thing DOES is its grant; what has HAPPENED to it is a state, and states are a FOURTH
  catalog.** `internal/rules/items/*.json` holds them — broken, blunt, rusted, filthy, dirty,
  bloodstained, frayed, scorched — and `internal/rules/item.go` is the whole public surface.
  They are stored as ordinary rows in `tags` whose owner is the **item**, exactly as a place's
  conditions are rows owned by the room, so there is **no new table**. And the index that forced
  grants to be derived is the same one that makes states safe to write: `idx_tags_active_unique`
  is per OWNER, and the owner is the item, so two daggers are two owners and each breaks on its
  own. Migration 013's argument runs in reverse — the grant is derived because the index is
  per-owner, and the state is written for the same reason. Had a state gone on the CARRIER
  instead, one `broken` would have covered everything they were holding.
- **Every item state is campaign-scoped and negative, and both rules are load-bearing.** Scope
  first, for the place catalog's reason: `ExpireBoundary` retires every scene-scoped tag in the
  campaign when *any* scene ends, so a sword that un-broke because a conversation two miles away
  finished is the `crowded` tavern bug with a worse blast radius. Note this is **stricter than
  places**, which give a referee-written condition `ScopeScene` so the scene that tipped the
  brazier puts the fire out — that reasoning does not carry to a thing. A room recovers on its
  own; the fire burns out, the crowd disperses, somebody who lives there relights the lamp. A
  snapped strap does not. **Repair is an action, not a boundary.** And every entry is negative
  because a positive one would be a second way to make a thing better, competing with the grant
  and stacking with it.
- **A state either SUPPRESSES the grant or it is prose, and the catalog carries that judgement.**
  `suppresses` is the entire mechanical arm, one bit wide, and a suppressing state routes through
  the branch `Item.grants` already took at `qty == 0` — so a broken thing with an `empty_slug`
  gives that and one without gives nothing. One existing rule reused rather than a fifth path to
  the dice: `Modifier.Source` has four values and item states are deliberately not a fifth, since
  every source is somewhere a ±1 can hide. A non-suppressing state is inventory display and
  prose, never arithmetic. The vocabulary is built in **pairs** so that judgement reads as
  deliberate rather than arbitrary — `dirty`/`filthy` and `frayed`/`broken` are one axis at two
  intensities, and a coat can be dirty and still be a coat. `suppresses` shares `catalogEntry`
  with the other three catalogs because there is one loader, and `TestOnlyItemStatesSuppress`
  pins that it is set nowhere else: the risk is somebody copying an entry between files and
  giving the flag a second meaning nothing implements.
- **`NormalizeItemState` refuses an invented slug outright, which is stricter than every other
  normalizer here.** Even the authored place path lets somebody coin "flooded" for their own
  cellar. Two reasons, and the second decides it: a coined state would have a coined
  `suppresses` and there is nowhere to put one — the flag lives in the catalog, so an invented
  slug would sit in the inventory looking exactly like a state that does something, and half a
  vocabulary silently inert is worse than a smaller vocabulary. And unlike a place condition a
  referee coins, which the scene ends, this **never expires**, so the whole cost of getting it
  wrong is paid for the rest of the campaign. `DeleteItem` retires an item's states in the same
  transaction — a grant needs no cleanup because it is derived, but a state is a real row owned
  by an id that is about to stop existing. Retired rather than deleted: `removed_turn` is how
  this schema says something stopped being true.
- **The referee may ruin what you carry, and the whole vocabulary is in the grammar.**
  `SkillCheckInput.Items` offers the player's things as handles (`i1`), exactly as entities are
  offered as `t1`, and `buildSkillCheckGrammar` enumerates them into the `owner` rule **for that
  one call** — the discipline `AllowedMoves` established, so breaking a sword nobody carries is
  unemittable rather than discouraged. Carrying nothing yields the grammar this agent has always
  had, so the common turn costs nothing. Handles become real ids inside `agents`
  (`resolveItemOwners`), the `SceneEntity.ID` pattern, so `internal/rules` still never learns the
  word "item" — it sees an entity id like any other. An **unresolvable handle is dropped**,
  because `resolveOwner`'s default treats an unrecognised owner as a literal id and `i9` would
  otherwise write a state onto an owner nothing holds; the grammar makes that unemittable and
  the drop is what holds when KoboldCpp silently discards a grammar. `normalizeOps` gains a
  fourth branch — the owner decides the catalog — and `dropRelief` gains the item catalog, which
  covers every repair a miss could ask for since all those entries are negative. Handles are
  the **player's only** and capped at `MaxItemHandles` (4) against `RailLimit`'s 8: this is the
  shortest prompt in the app with no screen behind it that has to agree, walk-ons have no item
  rows at all, and the cost of leaving a thing out is that it cannot break this turn against a
  referee that breaks the wrong person's sword. Measured on a 26B Q4, three runs each: forcing a
  lock put the picks at risk **3/3** with `broken` on the MISS band every time and `dirty` on the
  partial twice, nothing on a full success, and a conversation touched gear **0/3**.
- **`consequencesOf` had to learn about things, or the break reached the prose by no route at
  all.** `nameOf` returns `""` for an owner it cannot name and the effect is then dropped — so
  without an item branch a state the engine had committed to the database would never be
  narrated. That is exactly the defect `turns.effects` exists to fix, one owner kind later. An
  item is named by **its own name** rather than its owner's possessive, because an item name is
  already a description: "a plain sword is now broken" reads and "Kell's a plain sword" does not.
- **A place's conditions are a THIRD catalog, and the scope split is what lets a roll change a
  room.** Tag expiry is campaign-wide and scope-driven: `ExpireBoundary` retires every
  scene-scoped tag in the campaign when *any* scene ends, and `ExpireExchange` clears every
  exchange-scoped one when *any* check resolves. Correct for the cast, who were in that scene;
  wrong for a room, which was not party to a conversation two miles away — a `crowded` tavern
  would empty because someone finished an argument in a cellar. Discipline at the call site
  cannot fix it, because `NormalizeOp` overrides scope from the catalog, so the catalog is the
  fix: `internal/rules/places/*.json` mirrors the trait split one for one, and both entry
  points refuse any slug the condition **or** trait catalogs know — a `wounded` tavern would
  carry an until-healed tag no healing path reaches. **There is no sixth scope**: five are
  baked into a CHECK, `ValidScopes`, `ExpiresAt` and the sheet. What differs is WHO is asking.
  `NormalizePlaceCondition` is the authored path: `ScopeCampaign`, which `ExpiresAt` never
  clears, and free to coin a slug, because a person typing "flooded" into the Places tab has
  decided something about their own world once, deliberately.
  `NormalizePlaceConditionInPlay` is the referee's: **`ScopeScene`**, so the scene that tipped
  a brazier over is the scene that puts it out, and an **invented slug is refused** — the
  catalog's nine entries are the whole of what a roll may do to a room, because a coined slug
  with a coined polarity is a model setting the difficulty of every roll made there. That
  refusal cannot live in the grammar: its `slug` rule is one character class shared by every
  op, so splitting it by owner would mean two. It is enforced in Go, with the prompt listing
  the vocabulary as a request — the same shape as `dropRelief`.
- **`owner: "scene"` now means the room, and for thirteen milestones it meant nothing.**
  `rules.OwnerScene` has been in the rider vocabulary since M0 and the loremaster's grammar has
  always been able to emit it, but `resolveOwner` returned the literal string `"scene"` — which
  is not an id anything holds, so the tag was written onto an owner no read ever looked at. It
  resolves to `Request.PlaceID` now, empty is rejected exactly as an absent target is, and the
  referee's `owner` rule offers it alongside `actor` and `target`. Which catalog corrects an op
  is decided **by its owner**, in `normalizeOps`, and that one branch is the whole of what keeps
  the catalogs disjoint at this boundary. `dropRelief` had to learn the place catalog too: a
  miss that puts the fire out or lights the dark cellar is the same defect one rung wider,
  because a place condition sits on *every* roll made there. `consequencesOf` names the room so
  the aftermath block can say what changed — the Narrator already has the place by name from
  `PlaceBlock`, and a beat told "is now on fire" with nobody it is true of attaches the fire to
  a person.
- **A room is good for one thing and bad for another, and for thirteen milestones it was a flat
  tax.** `PlaceRiders` built every rider with `Predicate{Always: true}`, so a place condition was
  ±1 on EVERY roll made there: a burning building made conversation exactly as hard as running
  through it, and `defensible` helped you pick a lock. A room that taxes everything equally
  cannot change what the player decides to try, which is the whole of what a room is for. The fix
  was one line and no new machinery — `Predicate.ActionKind` has existed since M0 and the referee
  has reported a real kind since that vocabulary stopped being dead. The catalog now carries
  **`hinders` and `helps`**, and a condition naming either becomes up to TWO rules: the kinds it
  hurts at its own polarity, and the kinds it helps at the opposite one. Both empty keeps the
  always-true form, so an entry with no opinion — including a slug an author coined for their own
  world, which has no catalog entry at all — behaves exactly as it always did. **`Always` must be
  false on a kind-scoped rider**: `Predicate.Matches` returns true on its first line when it is
  set and never reads `ActionKind`, the trap `loremaster.go` calls the single most dangerous
  thing in that file. Here it would be silent and total — every room straight back to a flat tax,
  with a kind list beside it in the catalog saying otherwise — so a test walks the whole catalog
  and asserts it. The opposite sign rather than a second stored polarity: what a room is good for
  is the other face of what it is bad for, and two numbers would drift apart with nothing saying
  they were ever one thing.
- **`hinders`/`helps` are the place catalog's alone, and `catalogEntry` is shared by all four.**
  Conditions, traits and item states all decode the fields happily and nothing reads them, which
  is exactly `suppresses`' situation one field over — so the loader panics on kinds outside
  `places/`, and `TestOnlyPlacesNameActionKinds` says why in a place somebody reads. It also
  panics on a kind that is not one, and on a kind in both lists, which would be an entry claiming
  a room is simultaneously better and worse for the same thing. `KindOther` is unnamable: it is
  the fallback box, and gating a room on "anything else" means nothing.
- **A place condition says it came from the room now, which needed a fifth `Modifier.Source`.**
  It rendered as `roll.from.rider` — "world rule" — indistinguishable from authored canon, and
  two separate doc comments (`place.go`, `StateRail.svelte`) claimed `FiredRules` told the screen
  otherwise when `rules.Detail` has never carried that field. `internal/rules/item.go` argues
  against a fifth source because *"every source is somewhere a ±1 can hide"*; **the argument runs
  the other way here**, because a place rider is a ±1 that was already hiding inside a label that
  named the wrong thing. It matters more now than before: while every room was a flat tax a
  player could learn the number once, and a modifier that appears when you run and not when you
  talk has to say where it came from or it reads as the engine being inconsistent. `SourceRoom`
  is keyed off `PlaceRiderID`'s existing prefix rather than a new flag, because a second field is
  a thing that can disagree with the first.
- **The place vocabulary doubled, and the collision surface is what shaped it.** Nine entries to
  nineteen, in pairs at two intensities — the argument `internal/rules/items` records. The four
  catalogs must stay disjoint: `NormalizePlaceCondition` refuses any slug the condition or trait
  catalogs know, so a collision is refused at the door with the picker still offering it and
  nothing on screen saying why. **`exposed`, `high-ground` and `in-cover` are already
  conditions**, which rules out the obvious opposites for several pairs —
  `sheltered`/`exposed` and `high-ground`/`low-ground` are both unavailable, and
  `open-ground` is what `defensible`'s opposite had to become.
  `TestNoSlugAppearsInTwoCatalogs` checks every pair, where the older
  `TestTheFourCatalogsAreDisjoint` only checked item states against the rest.
- **A proposed place arrives usable, which reverses a documented decision.** The chronicler
  emitted a bare NAME and the comment said a description would be *"a paragraph in every future
  prompt written by an agent nobody reviewed"*. That premise stopped being true: the
  CARTOGRAPHER already emitted descriptions and conditions for an authored map and
  `AcceptPlaces` wrote both, through a review with a checkbox per row — so neither path is
  unreviewed, and what actually changed is that the two stopped disagreeing about what a
  proposed place is worth. `places` is now `{name, description, conditions}` with the
  conditions enumerated into the grammar from `PlaceConditionSlugs()`, so an off-catalog slug is
  unemittable; `ChroniclerGrammar` became `BuildChroniclerGrammar` for that reason, since a
  catalog lives in Go. **MEASURED, 26B Q4**: three usable places out of three on a scene set
  somewhere new — *"A low-ceilinged room filled with ankle-deep water and the smell of mould"*,
  carrying `pitch-dark`, `waterlogged` and `cramped` — and **zero of three** on a scene in a room
  the map already held. Discrimination rather than a rate, the cartographer's argument: a scene
  set somewhere new *should* propose every time, so a ratio measures nothing. **It costs +22% on
  the close: ~18s to ~22s** (20.6, 23.6, 23.7 against 17.3–18.0), `MaxTokens` 900 → 980. That is
  the same trade this file already took for the first three arrays and recorded the same way —
  +22% for making everything the story invents usable does not buy dropping it.
- **A place reaches the dice as a RIDER, never as tags on a participant.** `rules.PlaceRiders`
  builds one always-true `WorldRule` per condition, id `place:<slug>`, appended after the
  authored riders in `resolveCheck`. Put on the actor, a room's conditions are *optional* —
  the referee has to notice and name them, and a small model listing its own modifiers drops
  half of them. Put on both sides they cancel exactly, because a target's tags invert. As a
  rider it applies once, in Go, whether or not any agent mentions it, and `FiredRules` gives
  the roll box `place:pitch-dark` to explain the modifier with. Nothing in `internal/rules`
  needed changing to support it, which is the argument that it is the right shape.
- **The referee gets the room's SLUGS and never its name.** `SkillCheckInput.PlaceConditions`
  is slugs only, and a place must never appear in `SkillCheckInput.Scene`: an entity list is
  a list of things that can be swung at, and a referee offered "the Copper Kettle (id: t3)"
  attacks the building. The prompt also says outright that they already affect the roll,
  because a model handed a list of slugs otherwise copies them into `actor_tags`, where they
  match nothing on the actor and land in `IgnoredSlugs`.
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
- **Staying put had to become a HANDLE, and that is this app's empty-list bias arriving from
  the other side.** The first draft made it the empty alternative — `dest ::= "" | "p1" | "p2"`
  — reasoning from `premise.go` that the cheapest continuation after a key is the shortest one,
  and that here the bias pointed the safe way. It pointed too far, and the failure was
  *invisible in the aggregate*: every beat that merely mentioned a place was refused correctly,
  which reads like success. So was most of the truth. A beat going down a stair into a named
  cellar came back "still in the taproom" on half its runs, and one that crossed a day of road
  and rode in through a gate on **five out of five** — an agent that can only answer "nothing
  happened", at the cost of a call. `StayHandle` (`p0`) is the fix `premise.go` landed on for
  the same bias: **remove the cheap alternative rather than argue with it in words.** Every
  answer now costs the same two characters and the model chooses between places instead of
  deciding whether to refuse. Three more things were measured and none is guessable.
  `wayfinderRule` is rendered **LAST**, under the list it rules on — the same words above the
  candidates read that arrival as "still in the taproom" 3/3, the finding that moved
  `OutcomeBlock` down beside the aftermath. `p0` must read as *"where they started, **or
  anywhere else these do not name**"*: worded only as where they started, a beat leaving the
  player on a ridge looking at a keep a day off made every option false — they are plainly not
  in the taproom any more — and the model took the only other one, 5/5, where the clause makes
  it 5/5 correct. And the candidate list carries each place's **description**, because a beat
  and a map need not use the same word for the same room. Eight cases, five runs each, on a 26B
  Q4: **0 wrong in 40**, 15 answers moving the scene. Change this prompt only with
  `IPG_WAY_RUNS=5` and the live test running; at n=3 the same prompt measured 3, 4 and 5 wrong
  out of 18 on consecutive passes.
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
- **Propose-then-accept is one table, and every kind still needs its own validator.** A walk-on
  and the card reader were two hand-rolled instances of the same rule with nothing in common,
  and places, items, objectives and fights would have made six. `proposals` (migration 011) is
  the shared spine: an agent writes a row, only a player turns one into a thing. The payload is
  **immutable**, and the review that accepts one is **editable** — those two together are the
  audit trail, exactly as `chronicle_log` is, because the row that says what the model wanted
  and the row that says what landed are both needed to diagnose a bad pass. Resolving is
  one-way from `pending`, so accepting twice cannot create the place twice.
  `agents.ProposedName` **cannot be reused** for any of the four: it exists to refuse
  descriptions, which is right for a person and wrong for everything else — an item IS a
  description ("a rusted iron key" is the name), and a place keeps its article ("The Drowned
  Crow"). `ProposedPlaceName`, `ProposedItemName` and `ProposedObjectiveTitle` share only what
  they refuse. The failure they guard against is not a crash but a campaign slowly filling with
  a place called "none", an item called "the item" and an objective called "TBD".
- **The chronicler proposes places, items and quest movement in ONE pass, and the arrays are
  last.** Three systems emerged from play and none of them bought a call: the chronicler
  already reads the whole transcript and already validates names against the cast, so
  `places`, `items` and `objectives` were appended to a grammar that was already running.
  Their position is the risk. Being last in the root rule, a truncated answer loses the title,
  the summary and every fact ALONG WITH them — the failure is total rather than partial, which
  is the opposite of how the rest of the chronicler degrades. Two defences, both needed:
  `MaxTokens` went 700 → 820, and `agents.closeJSON` (`jsonrepair.go`) drops back to the last
  point where a complete value had been written and closes what was open **at that point**,
  not at the end of the input — `{"a":1,"b":[` opens a bracket the usable text has no room
  for. It repairs truncation and nothing else: garbage comes back unchanged so the unmarshal
  after it fails exactly as it would have, because a repair that invented valid JSON out of
  nonsense would be far worse than a clean failure. **Measured, and they stay.** On a 26B Q4,
  `TestLiveChroniclerArrayCost` freezes the pre-arrays prompt, grammar and 700-token cap beside
  the current ones and runs both three times: **10.1s → 12.4s, +2.2s, +22%**, with the title
  and the summary surviving every run. The whole scene close is **17.9s** for the eight-turn
  fixture in `endscene_live_test.go`, against the ~15s this file recorded before. `items` was
  the array to drop if it regressed, and +22% for three systems that cost no extra call does
  not buy dropping it. Freezing BOTH halves of the "before" is what makes the number mean
  anything: driven by the current prompt, which asks for keys it cannot emit, the old grammar
  pads the keys it does have until it hits the cap — 35s and 2360 characters against 12s and
  830 — which measures the cost of a prompt/grammar mismatch and not the cost of the arrays.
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
- **Neither the referee nor the chronicler is shown canon, and the two reasons are different
  sizes.** Both had a `Canon` field that was declared, rendered by the prompt, and never set by
  `sessionservice.go` for thirteen milestones; both are now deleted, with a negative assertion
  in each agent's prompt test so they cannot come back by accident. For the **skill check** it
  is redundancy: an authored world rule carries a rider, `ActiveRiders` feeds `rules.Resolve`,
  and the modifier applies whether or not any agent has read the sentence behind it — so the
  block would be 600 tokens restating an enforced rule on the shortest prompt in the app. For
  the **chronicler** it would be actively harmful. It records what HAPPENED and the plot
  checker then weighs those facts against canon; a chronicler that can see canon while it
  writes will conform the scene to it, and the contradiction the checker exists to find is
  laundered before the checker ever runs. Canon reaches that pass afterwards, through
  `checkCanon`, or not at all.
- **The skill check is offered the CAST, not the tag owners.** `resolveCheck` once built its
  list of possible targets by grouping `AllActiveTags` by owner, so an NPC with no tags yet
  never appeared — and `resolveOps` drops any op owned by `target` when there is no target.
  An unmarked enemy could never take its first wound, which meant none ever did. Three faults
  compounded: the list omitted them, the prompt showed a store id rather than a name, and
  `parsePlan` ran the answer through `NormalizeSlug`, rewriting `chr_9f2c…` into `chr-9f2c…`
  — while the grammar's `name` class excluded the underscore, so a correct id was unemittable
  anyway. Entities are now offered as `Name (id: t1)` and `resolveTarget` maps the answer
  back; a target matching nobody present resolves to none rather than to a ghost.
- **The transcript reaches every prose agent with NAMES on it, and for thirteen milestones it
  did not.** `store.Turn.Speaker` has existed since M0 — it is why reopening a campaign does not
  turn every past NPC line anonymous — and it stopped at the edge of the prompt: `buildInput`
  built `agents.Exchange{Role, Content}` and dropped it, and both message builders then
  collapsed everything that was not the player into `RoleAssistant`. So a scene with a cast in
  it arrived as an undifferentiated run of assistant messages: the Narrator's beats, one
  character's dialogue, another's, and the engine's own travel lines, identical in shape with
  no owner on any of them. `agents.transcriptMessages` puts the name in front of every line
  that is not the reading agent's own. **MEASURED, 26B Q4, five runs per arm**
  (`attribution_live_test.go`): asked which of two present characters had said a thing, the
  anonymous arm answered with somebody who was never in the scene — "the boy", "the woodcutter"
  — or claimed it itself, **5/5**; named, **0/5 wrong**. The failure was not picking the wrong
  one of two: with nothing saying who said what there was no question there to get wrong, so it
  INVENTED a witness. **The reader's own lines stay bare, and that is the load-bearing half** —
  naming every line including theirs would put the cue in front of the pattern about to be
  continued, which is `personReminder`'s finding one layer down. It measured 0 leaks in 30
  generations, so `cueStripper` — which takes a copied cue back off the front of a reply, never
  a stop sequence, since the cue arrives first and would truncate the reply to nothing — is
  insurance rather than load-bearing. A rising leak count means something started labelling the
  reader's own lines. A **system turn gets no label**, nobody having said it. The chronicler had
  the same hole and worse: `renderTranscript` labelled every character `NPC:`, so the one pass
  whose job is attributing facts to the people who witnessed them could not tell two characters
  apart — and its cast whitelist catches an invented person while a real one credited with
  somebody else's line goes straight into the wrong digest. The guard is at the seam, in
  `attribution_test.go`, for `pacing_test.go`'s reason: the store's tests asserted the speaker
  came back out of the database and the agents' fed themselves hand-built `Exchange` values, so
  both packages were right on their own terms and the gap was between them.
- **The transcript is written in the *actions* / "dialogue" convention, and parsing it is
  best-effort by design.** The directive comes in three variants, one per audience:
  `agents.ProseFormat` for the scene opening, `ProseFormatNarration` for the Narrator, who may
  not speak for anyone, and `ProseFormatNPC(name)` for a character speaking as themselves, where
  the person splits at the quotation mark — third person and named outside it, their own voice
  inside. `frontend/src/lib/prose.ts` splits a line into action / speech / plain runs
  that a palette colours. The parser is **lossless or nothing**: an unclosed marker, a nested
  one, a model that ignores the format, and every turn recorded before the convention existed
  all fall back to `plain`, which is an ordinary reading colour rather than an error. Nothing
  downstream may depend on the markers being present. `npm test` runs the parser's tests under
  node's own runner — no test-runner dependency, so `.npmrc`'s release-age gate is not in play.
- **Palette colours are hex-only, and that is a boundary not a preference.** The three values
  are written into CSS custom properties on the document element, so a string that is not a
  colour is markup handed to the browser. `internal/theme` accepts `#rgb`/`#rrggbb` and
  nothing else — not named colours, not `rgb()`, not `var()` — and `ThemeService` validates
  again on the way *out* of storage, because a palette written before a rule existed must not
  reach `style.setProperty`. Built-ins cannot be edited or deleted, only duplicated: a palette
  named Ink that is not Ink would make every description of the app's own defaults wrong.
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
- **The referee names the KIND of action, and riders depend on it.** For all of M0–M8
  `resolveCheck` passed the literal `"check"` as `rules.Request.Kind`, so every rider gated on
  an action kind was inert — silently, while `RuleEditor.svelte` went on inviting authors to
  type "attack, cast" and the README advertised "Magic is chaotic" as a working example. The
  vocabulary is now `rules.ActionKinds()`: closed, English, language-neutral for the same
  reason slugs are (a rider authored in a Spanish campaign must fire on Spanish rolls), fed to
  the referee's grammar by `buildSkillCheckGrammar` rather than copied into it, and offered in
  the rule editor as a picker because a typo used to be an invisible no-op. `kind` comes first
  in the JSON: a model that has already written the consequences argues for a classification
  that fits them.
- **Disposition is banded to ±1 on the dice; standing is not.** Both fields existed on
  `rules.Request` from the first milestone and neither was ever set, so a stranger, a friend
  and someone who hates you rolled identically. They are treated differently on purpose:
  standing is AUTHORED, so its size is a deliberate statement and applies verbatim, while
  disposition MOVES IN PLAY and a few warm scenes becoming a permanent +3 on every roll would
  be an answer rather than a modifier. `rules.Band3` is the fold, and it is deliberately dead
  between -1 and 1.
- **A roll moves how the target feels, and no model is asked about it.** For every milestone up
  to this one the only thing that ever moved a disposition was the chronicler, at scene end —
  so an NPC talked round in the second turn of a scene felt exactly the same in the twentieth,
  and the modifier the player had just earned did not exist until the scene closed.
  `rules.DispositionShift` decides it in Go from the kind and the band, two answers that already
  exist by then: the referee classified the action and `Resolve` found the band, so this is
  arithmetic rather than a judgement anybody needs a generation for, and it replays with the roll
  that produced it. Three kinds speak, each for its own reason — `persuade` is the kind whose
  subject IS how somebody feels (full +1, miss -1); `mend` is a favour, and only a clean success
  counts, because charging for a failed attempt makes offering to help a risk nobody takes
  twice; `attack` costs goodwill on EVERY band including a miss, since swinging at somebody is
  the part they remember. One rung, where the chronicler is allowed two — the `objective_log`
  asymmetry again, a nudge applied and a verdict proposed. Guarded on the **player** being the
  actor, because the schema holds one feeling per NPC and it is their feeling about the player:
  an NPC healing another NPC has no row this could be. The **reason is left alone deliberately**
  — it is prose, `memory.dispositionLine` renders it into that character's own digest, and it
  would have to be in the campaign's narrative language, which is not something Go writes
  anywhere in this app.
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
- **A miss may take an advantage away and never a penalty, and that is enforced in Go.** Asked
  to fill in all three bands for a heal, a real model put `remove wounded` on the MISS band in
  two runs out of three — a roll that cannot be failed, which makes the dice decoration.
  `dropRelief` drops a removal on the miss band when the CATALOG says the slug is negative;
  removing a positive one survives, because a snapped lockpick is a real cost of missing. The
  prompt says it as well, and the prompt is a request.
- **A mend does NOT invert the target's tags, and it is the one exception.** Inversion reads the
  target from the actor's point of view and assumes the two are opposed. A patient is not an
  obstacle: measured on the first live NPC heal, `2d6=6 +wounded +badly-wounded = 8` — a healer
  given +2 for how badly hurt the person in front of her was, and since a mend is only ever
  attempted on somebody with something wrong with them, that was every heal rather than an edge
  case. `rules.Resolve` keys the sign on `req.Kind`, because the kind is exactly the question of
  whether this is being done TO somebody or FOR them, and the referee already answers it.
- **A target's tags invert.** They are read from the actor's point of view, so `wounded(-1)`
  on a bandit gives the attacker **+1** and `armoured(+1)` gives **-1**. This is the single
  least obvious rule in the engine; see `TestTargetTagsInvert`.
- **An exchange has to be ended by someone.** `ScopeExchange` expires at `BoundaryExchange`,
  but for a long time nothing ever passed that boundary — `ExpireBoundary` was only ever
  called at scene end — so an exchange tag behaved exactly like a scene one and a `flanking`
  bonus earned three turns earlier was still being added to the roll. `resolveCheck` now calls
  `ExpireExchange` after applying effects, filtered to `created_turn < turn` so a tag is not
  retired by the very check that created it.
- **A request is a check, even though the player spoke.** Asking somebody present to DO
  something whose outcome is in doubt — tend a wound, mend a blade, force a door — routes to
  `skill_check` rather than `npc_talk`, and the caveat is repeated INSIDE the `npc_talk`
  paragraph because that is the rule it competes with. Asking ABOUT a thing is still dialogue:
  "can you close this wound?" checks, "how did you learn to heal?" talks. Measured 18/18 on the
  reported line and with no regression across the existing cases over two full passes. A check
  turn is narrated by the Narrator, so the NPC's no-roll rule is untouched — the Director's
  existing `mayVoice` path is what gives them a line afterwards, and the alternation that
  produces is easy to misread as a routing failure.
- **Routing is measured, not reasoned about.** `router_live_test.go` holds real player lines,
  including the ones that misrouted, and runs each three times. Distinguishing an action from
  the ANNOUNCEMENT of one is the hard part: "I hold my sword tight" plus "I'm ready to fight"
  drew dice for an attack that was never made. Listing the stance verbs — bracing, squaring
  up, staring down — together with an explicit "if they speak while doing it, npc_talk;
  if they say nothing, narrate" fixed it. Putting those verbs in the *action-and-speech*
  paragraph instead made a silent "I draw my sword" route to npc_talk. Change this prompt only
  with the live test running.
- **Riders never cascade.** Predicates see only the participants' applied tags, never modifiers
  another rider added — otherwise results would depend on rule ordering.
- **Rolls derive from `(seed, turn)`**, so no RNG state is persisted and any campaign replays
  identically. Never introduce a running generator.
- **Traits and conditions are two catalogs, and merging them would let a failed roll make a
  character permanently a coward.** `internal/rules/tags` holds conditions; `internal/rules/traits`
  holds permanent traits. The catalog is not a vocabulary, it is an authority that overrides
  scope: `CatalogSlugs()` feeds the skill check, the model picks a slug for `on_miss`, and
  `NormalizeOp` then applies `op.Scope = c.Scope`. A permanent entry in the condition catalog
  would therefore be writable by a missed roll — and filtering `CatalogSlugs()` does not help,
  because `NormalizeOp` reads the map directly. Keeping the maps disjoint leaves `Canonical`,
  `Normalize`, `NormalizeOp` and `CatalogSlugs` untouched. `NormalizeTrait` always forces
  `ScopePermanent` and refuses any slug the condition catalog knows: a wound is what happened
  to someone an hour ago, and a permanent one could never be healed. The split went on to four:
  `places/` and `items/` are the other two, each disjoint from these and from each other, and
  `normalizeOps` picks between all four by the op's OWNER.
- **The four catalogs are disjoint in Go and share ONE table in SQLite, so the referee's
  vocabulary is a QUERY and not a list.** A place's conditions are rows in `tags` owned by the
  room, an item's states are rows owned by the thing, and a character's traits are rows owned
  by them exactly as their conditions are — the whole argument `internal/rules/item.go` makes
  for why a state is written and a grant is derived. `store.TagVocabulary` is the one read that
  crosses all four, and for thirteen milestones its own doc said in capitals that nothing called
  it and that anything which did must filter first. Something did: `SessionService.vocabulary`
  merged the raw list with `rules.CatalogSlugs()` and handed it to the referee as "Known tag
  slugs", so a campaign that had ever had a dark cellar or a snapped strap offered `pitch-dark`
  and `rusted` **for a person**. Not a wasted proposal either — `NormalizeOp` KEEPS a slug the
  condition catalog does not know, taking the model's own polarity and `DefaultScope`, so
  reaching for one wrote a scene-scoped ±1 with a sign nobody agreed on. It takes **two** clauses
  and the second is the one that is not guessable: the JOIN onto `characters` removes places and
  items, but a trait has the same owner as a condition, so only `scope <> 'permanent'` can tell
  those apart — sound precisely because `NormalizeTrait` forces `ScopePermanent` and no
  condition-catalog entry carries it, which is the same disjointness that stops a missed roll
  writing a permanent `cowardly`. A join rather than a `chr_` prefix test: the prefix is a
  convention for reading logs, and a row whose owner no longer exists is not vocabulary either.
  What survives is what the function is for — catalog conditions plus the ones a referee coined
  for a person in this campaign, which is the half no catalog can supply.
- **The card is skipped per field, never truncated, under a sub-budget.** `memory.CardBudget`
  (220) sits inside `DefaultBudget` (700) so a rich card and a long memory cannot starve each
  other, and a field that does not fit is skipped while the scan continues — canon's rule and
  canon's reason: half a description of a person is a mis-description of them. The field ORDER
  is a parameter, because the priority genuinely inverts: appearance leads for the Narrator,
  who describes people. It sat LAST for an NPC for twelve milestones, on the reasoning that a
  character has no use for a description of their own face — sound while the unspoken half of
  their line was written in the first person, and false the moment `ProseFormatNPC` moved that
  half into the third person and named them in it. A sentence written from outside has to
  describe somebody, so appearance is now second, behind manner: at the bottom of a 220-token
  sub-budget it is the field most likely to be the one that does not fit, and a character whose
  scar moves between turns is worse than one who is never described.
  **Secrets, voice and speech never reach the Narrator** — a secret in its window is
  in its prose within a few turns, and speech samples are the tool for breaking "never speak
  for the player".
- **A rich player card makes the Narrator perform.** Measured over five turns: with only a name
  and a one-line persona it quoted the player 0 times out of 5; given a card it quoted them 5
  out of 5, inventing "Out of the way." on their behalf. `agents.silenceRule` names the player
  (a pronoun collides with the "you" of the instructions) and forbids *dialogue* specifically
  rather than narration generally, because everyone else speaking is wanted. With it: 0 of 5.
  A raw quote count cannot measure this — it cannot tell an NPC speaking from the player being
  spoken for — so `card_live_test.go` reports the count and fails only on an attribution that
  reads one way.
- **A world with no wants in it can only react.** The Narrator knew the player's goal and
  nobody else's — every other character's goals, next steps and disposition went to that
  character's own digest — so it answered the player and stopped. `memory.Pressures` gives it
  one line per present character, in the third person with the player NAMED in each (three
  people are in the sentence, so the pronoun collision is worse here than anywhere). The
  framing carries the weight: handed a list with no instruction the Narrator *reports* it
  ("Sera still wants the ledger"), which is a status update, so `pressureBlock` says press
  with these, not report them. There is **no presence model** — `store.NPCs` is the whole
  cast — so presence is approximated as whoever spoke in this scene or was named by it,
  capped at `MaxPressures` (4) to keep the format and language directives at the end of the
  prompt where a small model weights them.
- **Go decides whether the world may press; the model only decides how.** The Director
  (`internal/agents/director.go`) picks one move per narrated beat, but `agents.AllowedMoves`
  computes the legal set FIRST, in Go, from the roll's band and the last few beats — a miss
  allows only hard moves, a full success allows none, two hard beats in a row buy relief
  everywhere except on a miss (where the dice have already promised a cost), and three soft
  beats with no dice at all unlock one (`PatienceLimit`), because otherwise a scene where
  nobody rolls is a scene where nothing can go wrong. The allowed set is then **enumerated
  into the grammar for that one call**, so a disallowed move is unemittable rather than merely
  discouraged. The Narrator is handed the move's GLOSS and never its slug: a model given
  `take-away-their-footing` writes about footing. The move is stored on the turn
  (`turns.move`) because the pacing rule reads it back and because `Retry` reuses it verbatim,
  exactly as it reuses the roll. Failure of any kind falls back to a move derived from
  `(seed, turn)` — an unreachable model must not make a campaign unreplayable.
- **The pacing rule reads BEATS, and for one milestone it read turn rows and therefore
  nothing.** `store.RecentMoves` returned the `move` column of every turn in the window,
  blanks included, on the documented reasoning that a beat nobody chose a move for breaks a
  run and dropping it would join two runs that were never consecutive. True of a beat, and
  the rows were not beats: `Submit` appends the player's line BEFORE the Director runs, so
  `recent[0]` was an empty string on every turn in the game, and `agents.runOf` stops at the
  first slug it does not recognise. Every run was length zero. `patient`, `twoHard` and
  `twoQuiet` were **unconditionally false** — `PatienceLimit` never fired once, in any
  campaign, and the four moves that actually take something away (`inflict-a-cost`,
  `separate-them`, `take-away-their-footing`, `turn-their-move-back-on-them`) are
  miss/partial-only, so on a turn with no dice they were unreachable. Of the two hard moves
  surviving on band `none`, `put-someone-in-a-spot` is voiced and `WorldMoves` strips it
  whenever nobody may answer, leaving `make-them-choose` as the whole of what the Director
  could ever see. **Measured on a real 32-turn campaign: two rolls, seven moves, every one of
  them soft, `show-a-sign-of-an-approaching-threat` five times** — a world that could
  foreshadow and never land anything, which is the exact complaint `PatienceLimit` was written
  to answer. An NPC reply is skipped now for the stronger version of the same argument: the
  fuse exists so a scene where nobody rolls can still go wrong, and a scene carried by
  dialogue IS that scene, so counting each reply as a run-breaker disarmed the rule precisely
  where it was needed. `RecentBeats` is counted in **beats** for the same reason — six TURNS
  of a talking scene held one beat, so filtering alone would not have lit the fuse either.
  Neither package's tests caught it and both were right on their own terms: the store's
  asserted the blanks came back, the agent's fed `AllowedMoves` a hand-built list that had
  none. The guard is at the seam, in `pacing_test.go`, where the store writes rows and the
  agent reads them.
- **The BAND reaches the Narrator as a sentence, because as a token nothing read it.** For
  every milestone up to this one the whole of what the Narrator knew about a roll was
  `rules.Readout` — `2d6=7  -disposition  = 6 -> MISS` — under the header "Resolved outcome to
  describe". The band is the only part of that line which decides what happens in the beat, and
  it sat as one word at the end of a sum, in the position a model skims. Measured with an attack
  as the input and a grammar-constrained judge reading each paragraph back
  (`internal/agents/outcome_live_test.go`): a MISS was narrated as a blow that wounded the
  target in **16 of 20** beats. Not weighed against the fiction and lost — **not read**. The
  reported symptom was a player swinging at a guard, the engine recording a failed attack that
  cost the *attacker* a wound, and the prose describing a clean hit on the *defender*: both
  halves inverted in one sentence. `agents.OutcomeBlock` renders the verdict in words above the
  arithmetic, and `NarratorInput.Band` and `.Target` carry it — from `res.Detail` on a check and
  from the stored `turns.roll` on a retry, never parsed back out of the readout. **3 of 20**
  afterwards. This is the same defect this file already records three times: dispositions are
  words because "-2" does not drive behaviour, faction standing is words, objective progress is
  "nearly there" rather than 2. The roll was the last mechanical value still crossing to a prose
  agent as a token. Three details are load-bearing and each was measured: the verdict LEADS and
  the sum follows; a miss NAMES who was spared (`Bran is not hurt, moved or swayed by it` — every
  residual failure was a paragraph where blood appeared and the sentence never settled whose it
  was, and naming the target took it from 3/12 to 1/12); and the block moved to the END of the
  prompt beside the aftermath, where a small model weights hardest. Attempts to sharpen PARTIAL
  and FULL the same way made PARTIAL **worse** — pressing on "the price is the half that goes
  missing" turned half successes into failures, 5/8 to 8/8 on the cost half — and were reverted.
  The wording that is there is the wording that measured.
- **The roll is told twice more: what it WAS and what it DID.** `turns.outcome` is
  `rules.Readout` — dice, modifiers, total, band — and for every milestone up to this one it was
  the only thing the Narrator got about a check. The consequences the referee pre-committed and
  Go applied reached the prompt by no route at all. The reported symptom was a player asking why
  they were carrying `wounded`: the answer was an ambush three turns back that missed by one, and
  the beat describing it has a blade glancing off a gambeson and a guard stumbling clear —
  accurate about the miss, silent about the price. The engine was right the whole way down; the
  sentence had no idea. `turns.effects` (migration 016) now holds `agents.AftermathBlock`'s line
  beside the readout, and neither is recoverable from the other. Three things make it work:
  it is **stored**, because `Retry` reuses the outcome verbatim rather than re-resolving and
  would otherwise omit the wound exactly as the beat it replaces did; it carries **names**
  resolved at the time, the `turns.speaker` argument, since the walk-on it names may be pruned
  before anyone reads it back; and it is rendered **last of the situation blocks**, because
  measured beside the readout one consequence of two was shown and the other dropped — a beat
  has a move and a roll competing for two to four sentences, and this is the block describing
  something already committed to the database. The framing says twice that it has already
  happened ("already written down", "without softening it") plus the scene opening's ban on
  naming game terms. The same framing used to appear on the enemies' round block, for the
  identical reason, and went out with it.
- **`ApplyEffects` returns what LANDED, not what was proposed.** Adding an already-active tag is
  a no-op, so a referee answering `wounded` on three consecutive misses proposes three wounds and
  applies one — and a Narrator handed all three writes a fresh injury each time for somebody
  whose state never moved. The consequence block is built from the returned slice, so the prose
  describes the same world the tags do. `internal/rules` still decides what SHOULD change; the
  store is the only thing that knows what did.
- **The Narrator is told what the player is carrying, and the STATES are why — but only once the
  break has scrolled out of the window.** Tags already reach this prompt and a grant is one of
  them, so the Narrator has always known the player was `armed`; the moment a suppressing state
  lands, that tag simply *disappears* from the list, and a beat told nothing about why writes the
  sword working. `agents.GearBlock` renders names plus states beside the tags — situation, like
  where they are, rather than instruction, so it does not compete with the verdict and the
  aftermath at the bottom where those were measured. `MaxGearShown` is 6 against the referee's 4,
  this prompt being the long one, and `CarriedItem` has no id, no grant and no quantity: the
  grant is already here as a tag, and a handle is for the agent that may RUIN one, which this
  agent may not. **The framing is the load-bearing part** and it is the pressure block's finding
  again — handed a bare list a model *reports* it, so the block says to reach for these and not
  to take stock of them, and the state line is separate and blunt because a model told only
  "reach for these" reaches for the broken picks. **Measured, ten runs per arm on a 26B Q4**: a
  beat narrated the broken picks working **7/10** without the block and **0/10** with it, while
  the control — a conversation, same broken picks in the block — took stock of the character's
  possessions **0/10 in both arms**, which is the number that decides the framing is safe. The
  scope of the win is a real limit and is recorded on the function: the FIRST fixture measured
  1/5 against 1/5 and proved nothing, because its history contained the pick shearing off, so
  the bare arm read the break out of the transcript. **While the break is still in the verbatim
  window this block is redundant.** It earns itself afterwards, and an item state is
  campaign-scoped precisely so it outlives the window. At n=5 the corrected fixture gave 0/5
  against 2/5 — same direction, far too soft to decide on; raise `IPG_GEAR_RUNS` before
  believing a number from that file, which is what `TestLiveBandFidelity` learned the hard way.
- **The scene opening gets the same block, and it buys something different there.** Continuity is
  thinnest at a scene change — the transcript has just been cleared, which is why `Present`
  already carries everyone's tags — and a suppressed grant is *invisible* among what is left:
  `armoured` does not appear as a negative, it simply is not there, which reads exactly like
  never having owned any mail. **Measured, ten runs per arm on a 26B Q4, two fixtures**, and the
  first one is the reason there are two: on an ORDINARY opening the mail went unmentioned
  **10/10 in both arms**, because this agent describes place and mood and does not take stock of
  anybody's kit — a single-fixture test would have reported that as a pass and justified
  nothing. Where the PLACE puts the gear in frame ("her kit is spread on the boards") the bare
  arm still mentioned the mail **0/10** while the gear arm mentioned it **10/10 and called it
  sound 0 times**. So the effect here is not the Narrator's: there the beat was already going to
  reach for the picks and the block kept it honest, whereas here the beat does not mention the
  thing at all without it. The damage arrives as scenery — *"a single broken link in her mail
  shirt glints dully"* — and the inventory control was **0/10 in every arm**. A 10/10 mention
  rate is what the inventorying failure would look like from behind a counter, so read the
  paragraphs: the live test logs each one whole for exactly that reason.
- **The Narrator does not play the cast, and whoever holds the digest holds the mouth.** For
  all of M0–M12 `silenceRule` said "Other people may speak, and should", and the Narrator
  obliged: one turn came back as a single `Narrator:` block holding the room, three people's
  actions and two people's dialogue. Not a presentation bug — the *Who is told what* table
  denies the Narrator every NPC's card, secrets, voice and memory ON PURPOSE, so each of those
  lines came from the one agent that cannot know what the character knows. `castRule` now
  forbids writing anyone's dialogue or deciding what a named character does, and a **second
  generation** gives the answer its own `RoleNPC` row, its own face and its own 700-token
  digest. State is still allowed and has to be — a scene where nobody may be described is a
  scene with nobody in it — so the line is drawn at **choice**: "the guard is still on the
  landing" is where somebody is, "the guard steps down to block the stair" is theirs to do.
  The rule stops at CHOICE rather than at action, and that boundary moved when fights were
  removed. While a fight was a board, enemy actions arrived pre-decided and `RoundBlock` carried
  its own exemption from this rule; with the board gone and the old wording ("never decide what
  a named character **does**") left standing, nobody could make an attacked guard swing back —
  the Narrator was forbidden and the guard's own turn is dialogue. So it now reads **wants,
  feels, or sets out to do**, and explicitly permits answering what just happened, in the same
  moment and **in deeds only**. Dialogue stays forbidden outright: two people's invented
  dialogue in one narrated block is what produced the rule. The remaining exemption is the
  **scene opening**, which keeps `othersMaySpeak` because it has no responder behind it: one
  establishing beat over an empty transcript, raised before any turn loop exists to hand
  anybody a line. **The pressure block had to be re-aimed, not just de-voiced.** Rewritten to
  press with scenery — "a closed road, a summons, a price, a noise in the next room" — it
  measured WORSE than what it replaced: across five turns with two people in the scene wanting
  things, the Narrator mentioned neither, twice in three runs. Every example was a thing rather
  than a person, and under a rule saying the cast is not yours to play that reads as "leave them
  out". A world of doors and weather is not the fix for a world that could only react. The
  examples are people again, kept inside castRule by being about STATE rather than choice —
  where somebody stands, what they are watching, what they have not let go of. 0/5, 0/5, 3/5
  became 5/5, 4/5, 5/5, with no dialogue returning.
- **An NPC is written in the third person and by NAME, and the instruction that achieves it is
  the only one in the app outside a system prompt.** `ProseFormatNPC` splits the person at the
  quotation mark — outside it the character is named and described from outside like anybody
  else in the story, inside it they speak in their own voice, because that is what speech is.
  The **scope clause is the load-bearing half**: third-person prose is the NARRATOR's voice, so
  an agent handed it reaches for the room and everybody in it, which `npcSystem` forbids in
  general terms several paragraphs above where the format is defined. Naming the room, the
  weather and everybody else as forbidden *inside the format block* puts the prohibition beside
  the example that would otherwise invite breaking it. Measured over 30 beats per arm on a 26B
  Q4, the control did not move at all — third person did not turn the cast into Narrators — and
  what the directive actually buys is **identity rather than person**: left alone the model
  wrote the first person in only 3 of 30 runs and the NAME in 0 of 30, so the defect was an
  unnamed "he" beside an unnamed "you" in a room with two people in it.
  **`personReminder` is the part that is not guessable.** The directive alone holds 10/10 over a
  clean transcript and **0/10** over one whose earlier NPC lines are written the old way — which
  is not an edge case but every campaign already in progress, since `History` is this scene's
  turns. Adding a clause telling the model to ignore how earlier replies are written changed
  **nothing**: still 0/10. A model continues the pattern in front of it, and that pattern sits
  four messages closer to the point of generation than any system prompt can. So the rule is
  repeated *after* the transcript, riding on the last user message — 10/10, with the
  parenthetical appearing in **0 of 60** generated lines. It is `StayHandle`'s finding one layer
  up: **remove the cheap alternative rather than argue with it in words**, and when the cheap
  alternative is a pattern rather than a grammar rule, "removing" it means speaking last. It
  rides on the player's message rather than a trailing system one because the request must end
  on a user turn — the same constraint that puts `Happening` in the system prompt.
- **A character may describe their own state and dress, and `WornBlock` is `GearBlock` with the
  opposite instruction.** Same data, same two reads against a different owner, and they are two
  functions because the one line that differs is the whole point: the Narrator is told to reach
  for these and **not to take stock of them**, since a beat that becomes an inventory is worse
  than a Narrator who never knew what anybody carried, while a character is told to **let it
  show in how they stand and move**. Bounding it to motion is what keeps the second from
  becoming the first — a model obeys "let it show" in half a clause and "describe what they are
  wearing" with a paragraph. The state line is `GearBlock`'s verbatim, for its reason: a marked
  thing beside a request to let it show otherwise gets shown working. Most calls find nothing,
  a walk-on having no item rows at all.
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
- **The pacing rule reads across scene boundaries, and for thirteen milestones it stopped at
  the curtain.** `store.RecentMoves` is scene-scoped, correctly — it feeds the Director's prompt,
  which says "already made in this scene" and means it — and `AllowedMoves` was reading the same
  window. So `patient` was false on the FIRST BEAT OF EVERY SCENE, and `patient` is the only
  route by which `inflict-a-cost`, `separate-them`, `take-away-their-footing` and
  `turn-their-move-back-on-them` reach a turn with no dice in it. A scene rarely holds
  `PatienceLimit` beats before it ends, so those four were unreachable at the start of every
  scene in the game and a threat built up across several was forgotten at each boundary. The
  reported symptom was a monster lurking for three scenes without once acting — which is
  `PatienceLimit`'s own founding complaint, one level up, and it could not fix itself because
  the fuse it lights is scene-scoped. `store.PacingMoves` is the same query without the scene
  clause, and the two windows sit one line apart in `direct()` with the prompt keeping the
  narrow one. The guard is in `pacing_test.go`, where the store writes rows across a close and
  the agent reads them back.
- **A scene has a PACE, Go picks it from the rhythm, and it moves two thresholds rather than
  filtering anything.** `scenes.pace` (migration 023) is `calm` | `even` | `pressing`, and
  `agents.AllowedMoves` takes it as a third argument. All it does is choose `patienceFor` (calm
  5, even `PatienceLimit`, pressing 1) and `reliefAfter` (calm 1, even `ReliefLimit`, pressing
  4). **That shape is what keeps a bad roll costly at every pace, by construction rather than by
  a special case**: `patient` is consulted only on band `none` and the relief rule already
  carries `band != bandMiss`, so neither lever can touch what a miss costs — a calm scene that
  could make a miss harmless would make the dice decoration, which is `dropRelief`'s argument
  one system over. `even` is byte-for-byte today's behaviour, and the proof is the diff: every
  existing test in `moves_test.go` gained an argument and changed no assertion. The vocabulary
  lives in Go (`agents.ValidPaces`) with **no CHECK on the column**, `006_walk_ons.sql`'s
  precedent — three values is a judgement about pacing rather than a fact about the world, and a
  fourth should cost a line of Go rather than rebuilding a table two others hold keys into.
  `NormalizePace` answers `even` for anything it does not know, which is what makes the
  migration's hardcoded default harmless if it ever drifts. `agents.NextPace` picks the next
  scene's from the closed ones, **derived from the record rather than from an RNG**, so it
  survives a restart and replays identically: a pressing scene is paid for by a calm one, and
  `PaceFuse` (3) scenes without pressure buy a pressing one. From a fresh campaign the first
  three scenes are even — a campaign with nothing behind it has no quiet scenes to its name —
  and the period thereafter is four. It is set by `setNextPace` in `EndScene`, **outside the
  queue slot and before `openScene`**, because openScene is skipped entirely when no model is
  reachable and a pace decided there would be silently lost on exactly the closes where the app
  is already degraded.
- **The Director is not told the pace; the Opening is, and it is the only prompt that is.**
  `DirectorGrammar` is built from the allowed set, so a move a calm scene disallows is
  unemittable rather than discouraged — telling the model as well would be the prompt competing
  with the grammar, which is the discipline `AllowedMoves` and `StayHandle` established. No
  grammar can express what KIND of scene to raise a curtain on, so `openingPaceRule` is a
  request, and it is measured. It renders to **nothing** at `even`, so the ordinary opening
  prompt is unchanged and every measurement taken on it still stands. The pressing arm lifts
  `openingSystem`'s "do not spring a disaster" **by naming it** — an exemption belongs beside
  the rule it competes with, and the end of the prompt is where a small model weights hardest,
  and naming is the cheap way to be in both places. The calm arm asks for something rather than
  forbidding something, the pressure block's finding: "nothing happens" is not a thing a model
  can write. **MEASURED, 26B Q4, ten runs per arm, two fixtures**: on a room with nothing in it,
  a pressing opening opened in motion **9/10 against 0/10** at even and calm. The control is
  what decided it ships — naming one prohibition to lift it does not loosen the three beside it:
  nothing took the player's turn at any pace on the quiet fixture, and on a loaded one the
  **even** arm did it 7/10 against pressing's 6/10, so the live test asserts a comparison
  against the even arm rather than a threshold. Unpredicted and worth knowing: the calm arm
  measured **0/10** there, so asking for a breath suppresses an overreach that prompt has by
  default.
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
- **The chronicler proposes threats, and it took a fourth array plus a rebuilt CHECK.** The
  reported monster was invented by the Narrator, in prose, and there was no route from a thing
  the story made up to a thing the engine could advance. The chronicler already reads the whole
  transcript, so `threats` was appended to its grammar — **LAST in the root rule, and that
  position is the design**: a truncated answer loses everything after where it stopped, and of
  the four arrays this is the one that can afford it, because a threat the pass missed is one the
  next close notices again while the thing is still circling. `MaxTokens` went 820 → 900.
  `proposals.kind` needed a fourth value and SQLite cannot alter a CHECK, so migration 026
  **rebuilds the table** — safe precisely because nothing references it, no foreign key points at
  it and every read is "what is waiting for this campaign"; `'fight'` stays in the list because
  removing it would make the migration refuse to apply to any campaign played before 020. A
  proposed threat arrives with **no clock and no entity**: setting the clock would be a model
  deciding how many scenes the campaign has left, the arithmetic argument that keeps a grant off
  a proposed item, and pointing one at a character promotes that character permanently.
  `ChronicleInput.Coming` is the already-looming names — `KnownPlaces`' argument, sharper,
  because a threat is by definition still looming and a model asked every close will answer with
  the same monster forever. **MEASURED, 26B Q4, three runs per fixture**: three of three on a
  scene where something was circling, **zero of three** on a conversation about the price of a
  rivet. That discrimination is what is asserted, the cartographer's argument — a ratio cannot
  measure this, since a scene that really is building towards something *should* propose every
  time. **And one thing was not guessable**: the first version scored the same 3/0 with every
  `detail` carrying JSON wreckage — `"…watching the village.','salience':3}"` — because the
  threats bullet was last in the prompt with *"Salience is 1 for a detail…"* directly under it,
  so the model tried to emit a field it had no slot for and the `prose` class admits commas,
  colons, quotes and digits, which let it write that field INSIDE the string. Scoping the
  sentence to facts and episodes fixed it outright. What a bullet is adjacent to is part of what
  it says. The whole close still measures **18.0s** against the 17.3–17.9s before.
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
- **A hard move may cost something, but only on a beat with no dice in it.** A turn without a
  check could not change anything mechanically: the referee is the only thing that writes a
  condition and the referee only runs on a check, so a conversation could run a dozen turns
  while the world pressed in prose and the sheet never moved. `Move.Condition` (the catalog's
  optional `condition`) is what a hard beat is finally allowed to cost, and every part of it is
  narrow on purpose. Only a **hard** move may carry one, because a soft move that costs a tag is
  not soft. Only a move whose gloss already names something mechanical carries one at all — two
  of eleven, `separate-them` → `cornered` and `take-away-their-footing` → `exposed` — because a
  generic "something is lost" has no slug that is honest for it. The slug is checked against the
  **condition catalog at load** and `loadMoves` panics on an unknown one or a non-negative one,
  alongside the existing hardness and voice panics: this file is embedded in the binary, so a
  bad entry is a build mistake, and a silently dropped arm would be a beat that presses in prose
  and quietly costs nothing. And it fires **only when `!rolled`** — on a check the referee has
  already pre-committed a consequence for every band and `resolveCheck` has already applied it,
  so charging again would make one missed roll cost twice for a reason nothing on screen
  explains. `PatienceLimit` is what lets a hard move be chosen on a dice-less beat in the first
  place, so the arm fires exactly when patience ran out. Applied AFTER the narration, because
  the gloss is what drove the prose and putting the tag on first would only mean the aftermath
  block claiming the dice decided something they had no part in.
- **A move goes to whoever can enact it, and two of them need a mouth.** Once the Narrator
  stopped writing dialogue, `offer-a-deal-with-a-price` and `put-someone-in-a-spot` became
  unmakeable by it — an offer with a price is a sentence somebody says. `Move.Voiced` (the
  catalog's `voice: world|person`, explicit and panicking like `hardness`) routes those to the
  answering character as their instruction, and the Narrator gets none that beat. `WorldMoves`
  narrows the allowed set whenever nobody may answer, so an unmakeable beat is **unemittable**
  rather than merely unlikely — the pacing rule's discipline exactly. The slug is stored on the
  turn that ENACTED it (`moveOf`), because the pacing rule reads moves back out of the
  transcript and a voiced move filed against the narration would claim the world pressed in a
  paragraph where nothing pressed.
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
- **The roll is stored twice, as a sentence and as a structure, and neither replaces the
  other.** `turns.outcome` (migration 005) is `rules.Readout` — one compact line of slugs, and
  what the Narrator's prompt receives, because a prompt wants a sentence. `turns.roll`
  (migration 010) is a `rules.Detail` as JSON, and what the screen receives. The readout could
  never say which SIDE a modifier came from, so the one rule the player most needs to see —
  that a target's tags invert — was the one thing the arithmetic on screen could not explain;
  and recovering the band by parsing it back would pin a display string as a format nobody may
  change. Both are written in the same breath from the same `Result`, so they cannot drift.
  `Detail` is deliberately not `Result`: effects, rejected ops and ignored slugs are the log's
  business, and putting the model's mistakes on screen is not showing the player the engine.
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
- **Editing a turn edits the words. It does not edit history.** `store.UpdateTurn` writes
  `content` and nothing else: `idx` is the `(seed, turn)` point the dice came from and what
  every tag lifetime is measured against, `role` and `speaker` are what the transcript
  remembers once the session that knew is gone, and `outcome`, `move` and `roll` are the record
  of what the engine already decided and already applied. Deleting a turn does not rewind
  `turn_counter` either, for the reason `DeleteTurn` has always documented. So a check that
  wounded a bandit wounded them, whatever happens to the sentence describing it — and the UI
  says exactly that, in both catalogs, because a control that looks like an undo and is not is
  worse than no control. Both refuse with `ERR_BUSY` while the queue is running: a turn in
  flight is reading this transcript to build its prompt.
- **An import maps three fields and composes the other five.** SillyTavern has `description`,
  `personality` and `mes_example` where this app has eight, so the direct mapping necessarily
  leaves Appearance, Beliefs, Fears, Relationships and Secrets empty and puts the whole
  description in Background. `cards.Imported.Notes` carries the same prose back, labelled
  (`sourceNotes`) — the labels are most of the signal, since an unlabelled manner list reads as
  background — and one click on **Structure from notes** files it properly: measured, 3 of 8
  fields became 8 of 8 with the appearance and the estranged daughter pulled out of the
  paragraph. The direct mapping still happens, so an import with **no model reachable is
  exactly as useful as it was before**. Notes are assembled from the same three fields the
  mapping uses and no others, and `TestDangerousAndIrrelevantFieldsNeverSurvive` asserts over
  `Notes` too: it is the one field built rather than copied, so it is the one place a dropped
  field could creep back, and a system prompt smuggled in as an author's note is the same
  system prompt.
- **Imported cards drop `system_prompt`, `post_history_instructions`, `character_book` and
  `tags`.** An imported card is untrusted third-party text on its way into a system prompt, and
  the first two are fields whose literal purpose is to override the instructions this app gives
  its own agents. `character_book` is a lorebook and this app has canon — but canon is authored,
  not imported. `tags` is gallery metadata, and mapping it would bypass propose-then-accept.
  `internal/cards` walks PNG chunks by hand rather than decoding the image, and bounds every
  length before the allocation it guards.
- **The cartographer is the safest of the three composers, and the catalog is why.**
  `internal/agents/cartographer.go` files a gazetteer into places, their conditions, their
  parents and the roads between them, in ONE pass — places, conditions and links are one nested
  shape, and splitting them would mean resolving link targets across two generations that had
  not seen each other. A place's entire mechanical surface is `rules.PlaceConditionSlugs()`:
  nine entries, campaign-scoped by catalog rule, polarity fixed in the JSON. Enumerated into
  the grammar by `BuildPlacesGrammar`, those are the only things a room can be, so the failure
  the loremaster needed guarding against — a model inventing arithmetic — is structurally
  unavailable. Measured over three runs: the cellar no lamp stays lit in came back `pitch-dark`
  every time, the forge floor of broken slate `treacherous-footing` every time, and a counting
  house described as "a door and a clerk" came back bare every time. That discrimination is
  what the live test asserts; a ratio cannot measure it, because a document where every
  location says something mechanical *should* tag every location.
- **A place is identified article-insensitively, and slug comparison alone was not enough.**
  `ProposedPlaceName` keeps the article — "The Drowned Crow" is the tavern's name — so
  `NormalizeSlug` makes it a different place from "Drowned Crow", and a second pass created the
  inn twice. `agents.PlaceKey` is `SameName`'s comparison in a form that can key a map, and both
  the proposing and the accepting path use it. Accepting is TWO sweeps: places first, then
  parents and links, because a link may point forward at somewhere later in the same batch —
  and a link to a place the author did not tick is skipped, so accepting a subset of a map
  produces a map rather than a set of dangling roads. Accepted places are created **ephemeral**,
  exactly as a proposal-table place is: the campaign commits to one by editing it, which is the
  same rule that promotes a walk-on.
- **A model given a gazetteer over-decomposes, and the fix is a checkbox not code.** Notes
  saying a forge floor is all broken slate reliably produce a place called "The Floor Of The
  Forge". The prompt says outright that a part of a room is not a place, with the measurement in
  it; that removed "The Levy Road" and not the floor. It is one row the author unticks, and
  hunting it with a name filter would be whack-a-mole against a model that is only slightly
  wrong.
- **Inventing is forbidden in one pass and IS THE JOB in another, and for one milestone one
  sentence in a shared preamble decided both.** `loreSystem` said "Write what the notes SAY. Do
  not invent laws, factions or history the author did not write", and both passes read it. Right
  for rules, where an invented law arrives with a rider on every matching roll for the rest of
  the campaign; wrong for factions, which carry **no mechanics at all** — `AcceptCanon` creates
  one with standing 0 and goals that are prose, so a wrong guess is a sentence the author
  retypes. And notes do not name their organisations: measured on a real campaign, *"four reigns
  try to accumulate most of the relics"* is four factions written down without one name among
  them, and the honest answer to that prompt was the empty list it returned. Thirty-two turns ran
  with `factions` empty, so `AdvanceWorld` had nobody off-screen to move. The clause now lives in
  `loreRulesTask` and the factions task carries the opposite licence in as many words. Measured
  on a 26B Q4 against those notes: **four factions, each with an ideology and both goals, in
  22.8s**. The split is the general rule — a model may invent where a wrong guess is prose and
  may not where it is arithmetic — and it is the same line `AcceptCanon` draws when it refuses a
  proposed item a grant.
- **A composed faction that wants nothing is a faction that can never act, and `""` was the
  cheapest thing to write.** `FactionsGrammar` had `g ::= "\"\"" | prose` on ideology and both
  goals — the empty-field bias `premise.go` measured eating whichever field came first 3/3 and
  that `composer.go` removed from its grammar rather than arguing with in words. It is worse than
  a thin card here, because it is load-bearing twice over: `tickTargets` **skips** a faction whose
  long- and short-term goals are both empty, and `AdvanceWorld` walking that list is the whole of
  the world's off-screen motion. So the empty alternative is gone, along with the prompt line
  inviting it — the other half of `premise.go`'s finding, that telling a model it may leave a
  field empty empties *everything*.
- **Objectives are composed from the world's notes, in a third pass, and they are the one thing
  that button proposes which is not canon.** An objective is a handhold INTO a world, and the
  notes saying what the world is are the notes saying what there is to do in it — so
  `Loremaster.ReadObjectives` reads the same document and writes to `objectives`, owned by the
  player, active and at progress zero. A third pass rather than a third array, for the reason
  there were already two: the chronicler's arrays are last in its root rule and a truncated
  answer loses them whole. All three share ONE queue slot, as the character composer's two do,
  because a slot per pass lets a player's turn land between the readings. Only the FIRST pass may
  fail the whole call, being the only one with nothing before it worth keeping;
  `ObjectivesErrorCode` reports a later one, beside `FactionsErrorCode`. `MaxObjectives` is **4**,
  the smallest of the three caps, because `ObjectiveBlock` renders every open objective into the
  Narrator's prompt on every turn and six wants is a character with none. The grammar's `title`
  class is **narrower than `prose` and deliberately a strict subset of what
  `ProposedObjectiveTitle` accepts** — that validator refuses commas, colons and brackets, so a
  prose title would mean generating objectives the parser then silently threw away. Measured on a
  26B Q4 against the same notes: **four finishable objectives with a concrete first move each, in
  11.0s**.
- **The loremaster is the ONE agent allowed to propose mechanics, and `always` is the reason it
  nearly was not.** `internal/agents/loremaster.go` files a world's notes into canon in TWO
  passes inside one queue slot — world rules with their riders, then factions with their tenets
  — because one grammar emitting both arrays is the chronicler's truncation failure with twice
  as much to lose. Everywhere else a model is refused mechanical authority on purpose (a
  proposed item arrives with no grant), and a rider is broader than a grant: it modifies every
  matching roll for the rest of the campaign. What makes it survivable is that every closed
  vocabulary — rule kinds, action kinds, owners, ops, polarity — is **enumerated into the
  grammar** by `BuildRulesGrammar`, so the invisible no-op a typo used to cause is unemittable;
  `rider` can be `null`, so a premise is not forced to grow one; and the catalog overrules the
  model on what every tag means, exactly as it does for a skill check.
  **The measured danger was none of those.** `Predicate.Matches` returns true on its first line
  when `Always` is set and never looks at `ActionKind` at all, so `{always:true,
  action_kind:["cast"]}` reads as a rule about spellcasting and behaves as a flat modifier on
  every roll in the game. It was the model's commonest output by a distance — five of six riders
  across three runs — and nothing caught it, because the shape is perfectly legal.
  `normalizeRider` now **clears `Always` whenever real conditions were named**: a rider that
  named them has said what it meant. What survives with `Always` still set is genuinely global,
  and `GlobalModifier` badges it rather than refusing it, because a dying world really can be
  harder at everything and that is the author's call.
- **An inert rider is dropped and the prose kept.** `store.validateRider` refuses a rider with
  no conditions or no effects at the door, which for a batch of eight proposals would mean one
  bad rider losing the other seven — and an author watching a rule appear has no way to tell it
  does nothing. `normalizeRider` drops it instead, sets `RiderDropped`, and says so in the
  review; `AcceptCanon` retries a refused row without its rider for the same reason. A rule
  whose mechanics were nonsense is still a true sentence about the world.
- **The sentence is ticked by default and the arithmetic is not.** Measured against a real
  model, the prose canon is reliably good and the riders are roughly two-thirds right — wrong
  polarity, a debt rule filed under `attack`, three identical consequence bands. So the review
  panel ticks every rule's TEXT and leaves its rider unticked beside it, rendered as English by
  `agents.RiderSummary` (`on cast rolls: -1 chaotic; on a miss, gives actor exhausted`) because
  nobody reads consequences out of a predicate and three bands of tag ops at a glance. One click
  per rider, having read it. Changing that default is one line in `World.svelte`; the reason not
  to is that a wrong ±1 nobody looked at is the difficulty of the rest of the campaign.
- **World notes are not the brief, and not on `Campaign`.** Migration 018 adds `world_notes` with
  `store.WorldNotes`/`SetWorldNotes` beside it, never reachable from `Campaign()` — that row is
  read on **every turn** for the language and the turn counter, and eight thousand runes of world
  bible would ride along on all of it to be thrown away. The `brief` stays what it is: one or two
  lines injected into every prompt. The notes reach a model on one button press and never during
  play.
- **A campaign can be started from notes, and its grammar is where three separate empty-field
  biases were found.** `internal/agents/premise.go` turns the two note boxes on the new-campaign
  form into the four fields beside them — title, brief, character name, persona — in ONE call of
  about 4.7s, proposed into the form itself, which is the review: nothing is written until the
  author presses Create. `CampaignService` borrows settings and the queue for it and queues under
  the **empty campaign id**, because there is no campaign yet; that queue serialises pre-creation
  drafting against itself and its `TurnState` carries an empty id, which every play screen
  already drops. On Create the notes are saved to `world_notes` and the player character's
  `notes`, so the World tab's canon composer and the character sheet's "structure from notes"
  open already loaded — without that the author retypes paragraphs that are visible on screen.
  **Three things about the grammar, each measured, and none of them guessable:**
  (1) `name` is generated **LAST**. Asked for first it came back `""` twelve times out of twelve
  across two phrasings, two prompt orderings and both grammars — a title is a COMPRESSION of the
  premise, and generated before the premise exists it has nothing to compress. Moved after
  `brief`: three out of three. Key order in a grammar is generation order.
  (2) The `""` alternative is the **cheapest continuation straight after a key**, which is the
  empty-list bias this file already records for arrays, arriving one level down at a string. In a
  two-key shape it ate whichever field came first, three out of three, both times the order
  changed. `title` and `brief` therefore have no empty alternative at all — nobody writes a title
  in their notes, and a campaign with any notes has a premise — while `character_name` and
  `persona` keep theirs, because a form with no character notes must not acquire a character.
  (3) Telling the model to leave a field empty makes it empty **everything**: six runs across two
  phrasings and both orderings returned all four keys blank on a form with half its notes
  present. No rewording survived, including putting the positive clause last. The fix was to
  remove the keys — `premiseWorldOnlyGrammar` has no character keys in it — so the prompt never
  has to mention emptiness, which is what actually mattered. Same discipline as `AllowedMoves`.
  **This is the only grammar in the app using `{m,n}` repetition**, for length bounds, and it was
  PROBED before being relied on: unbounded, the model wrote the same clause until the token cap
  and produced a 1400-character "title". A grammar KoboldCpp cannot parse is discarded silently,
  so an unsupported bound would have removed every constraint here at once rather than failing —
  verified honoured against 1.119.
- **Notes are composed into a card, and the notes themselves are not part of it.** A character
  is eight named fields because that is what the prompts rank and budget; nobody invents one
  that way. `internal/agents/composer.go` files a freeform sketch into all of them plus name,
  summary, voice, goals and disposition, and `CharacterService.Compose` then runs the **existing
  reader** over the result for traits — two calls inside **one** queue slot, because two slots
  would let a turn land between the composition and the reading of it. The notes live in their
  own column (017) and deliberately **not** on `store.Card`: `Card.Empty()` is what stops a
  blank card being sent to the reader, and `(*Card).Fields()` is walked by the prompt renderer,
  so notes inside either one would reach a prompt during play. They are read by one agent on one
  button press and by nothing else. Key order **is** truncation order (`secrets` and `speech`
  last), and unlike the chronicler a truncated composition degrades field by field: `closeJSON`
  closes at the last complete value and the missing keys unmarshal to empty strings.
- **The composer FINISHES a character, and for twelve milestones it refused to.** Every key in
  the grammar could be `""` and the prompt said an invented detail was worse than a blank field,
  because it reads as authored. That missed where the reading happens: nothing the composer
  returns is ever written. Every field lands in the draft as a `current → proposed` row the
  author ticks, so an invention is a suggestion in front of the one person who would otherwise
  have had to write it — while a blank field is a button that did nothing, which is the reported
  symptom that reversed this. The fix is **structural, not a reworded prompt**: `""` is the
  cheapest continuation straight after a key, the bias `premise.go` measured eating whichever
  field came first 3/3, so the alternative was REMOVED from the grammar rather than argued out
  of it — `AllowedMoves` and `StayHandle` arriving at a string. Removing it also contains the
  other half of that finding, that telling a model it may leave a field empty empties
  *everything*: the one prompt line still mentioning `""` names the one key where the grammar
  allows it, so the bias has nowhere to spread. **`disposition` is that exception, and it is the
  whole of it.** It reaches `rules.Request.Disposition` and is banded to ±1 on every roll against
  that character, so a model inventing how somebody feels about the player has invented a
  modifier — the argument that keeps a grant off a proposed item. It keeps "0 unless the notes
  say", and measured over six live compositions it came back 0 every time. **MEASURED**, 26B Q4,
  three runs per arm with both halves of the "before" frozen: a thin sketch went **4.3/13 fields
  filled at 5.5s → 13.0/13 at 16.8s**, a fuller one **6.0/13 at 9.0s → 13.0/13 at 12.4s**, and
  the whole click ~13-15s → ~20-25s. Note the inversion: the THIN sketch is now the slow one,
  because the less the notes say the more there is to invent. `repaired` was **0 of 12**, which
  is what says `composerMaxTokens` (900) still has headroom — watch it if the field list grows,
  since a truncated tail now loses real content rather than keys that were going to be `""`.
- **The composer is asked for goals too, and its answer beats the reader's.** The reader only
  ever sees the eight card fields and **none of them is a want**, so notes ending "wants the
  forge back" produced a card with no trace of it and a reading with no goal — measured, in a
  button whose whole promise is that nothing written goes missing. Both agents now answer and
  the composer wins, because it read what the author actually wrote. The composer is
  correspondingly **not** shown the current card: handed it a model refines and echoes, handed
  only the notes it files the notes, and reconciling the two is the review panel's job.
- **Composing proposes into a draft; only the trait half touches the database.** Field rows land
  in `CharacterCard.svelte`'s local draft and the parent's form (`onmeta`), so nothing is written
  until Save — and every row shows `current → proposed` so replacing something the author typed
  is never silent. A character with no row yet is the commonest case, so accepted traits and
  goals are handed up through `onpending` and committed by `Cast.svelte` the moment `Save`
  creates one, in the same block that already commits an imported card and portrait. A failed
  reader pass sets `Proposals.ErrorCode` and **keeps the fields**: a minute of generation must
  not be lost because the cheap call after it timed out.
- **There are no stats.** A character IS its tags: permanent ones are traits, everything else
  is a condition picked up in play. The sheet splits on `Scope`, and the engine needed no
  change to support it.
- **Tags are the shared world state**, not decoration. Flat ±1, explicit lifetime scope, and a
  language-neutral `slug` that mechanics key on plus a localized `label` for display. Never
  match on `label`.
- **Summaries fold into a pyramid, and the layering is a correctness rule rather than a
  refinement.** `store.LevelSession` and `store.LevelArc` were declared in M0, accepted by the
  store's validator, and written by nothing — a test asserted `LevelArc` came back empty. So the
  whole of a campaign's memory behind `HistoryTurns` was the last six SCENE summaries, which is a
  memory of six scenes however long it ran: scene thirty could not know what scene three was
  about. `internal/agents/historian.go` folds `SessionEvery` (5) scenes into a chapter and
  `ArcEvery` (4) chapters into an arc. Three things carry the design. **The turn range IS the
  record of what was consumed** — `SummariesAfter` finds what is pending at a level by asking for
  everything starting past the newest summary of the level above, so a fold is idempotent with no
  `folded` column and the sentinel is **-1, not 0**, because turn zero is a real turn and `> 0`
  would silently drop the first scene of every campaign. **`storySoFar` reads each level only
  from where the level above stops**: handing the Narrator a chapter AND the five scene summaries
  inside it says the same events twice at two levels of detail, which is worse than either alone,
  because a model reading a compressed account beside its own source treats them as two separate
  stretches of history. And the **cost is a budget**: a fold is a generation on a close that
  already runs ~18s, so it fires on one close in five rather than on all of them, and 3+3+6
  bounds the story block at up to eighty-one scenes' worth in about the tokens six used to take.
  It is the **one best-effort step at scene end allowed to fail silently** — a failed chronicle
  loses a scene permanently, which is why the player is told, but a failed fold loses nothing:
  every summary is still stored, still reaches the prompt, and still meets the threshold at the
  next close, so the pass retries itself.
- **Canon is budgeted.** `CanonBudget` (600 tokens) caps the always-injected block. Entries
  that do not fit are **skipped, never truncated** — half a world rule reads as a
  contradiction of itself — and the authoring UI shows the overflow count, because canon the
  model never sees is worse than no canon.
- **The chronicler is the riskiest thing here.** It rewrites world state unattended at scene
  end, so: entity names are validated against the real cast (it WILL invent people),
  disposition deltas are capped at ±2 per scene, salience is clamped, updates targeting the
  player character are skipped, and every pass writes to `chronicle_log` with what was
  proposed beside what landed. Without that audit trail a bad pass is undiagnosable.
- **Off-screen events are witnessed by the entity, not the player.** That is the whole point
  of `AdvanceWorld`: the world changes unobserved and the player learns of it by asking
  someone who was there. The UI hides the event list behind a deliberate reveal for the same
  reason.
- **A tick must be told what was already tried.** Measured: without prior attempts, five
  consecutive ticks produced the same beat five times. With them, four ticks produced a chain
  of distinct escalating beats. `recentAttempts` in `worldtick.go` feeds it.
- **Contradictions are suggestions, never actions.** The plot checker must cite a real rule
  id or its finding is discarded, and nothing is ever rewritten or blocked on its say-so.
- **FTS needs stopwords.** Retrieval matched an unrelated memory on the word "the", which
  would then occupy an NPC's digest budget and invite them to bring it up. `stopwords` in
  `internal/store/chronicle.go` covers English and Spanish; extend it with any new language.
- **Canon vs chronicle.** `world_rules` / `factions` are authored and never decay or get
  summarised away; `facts` / `episodes` / `summaries` are extracted from play and do.
- **Go returns error codes, never prose.** See `internal/apperr`; the frontend translates.
  Every code needs an `err.<CODE>` key in both catalogs — enforced by a test.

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
speaking, moving, chronicling, summarising, opening), `turn.roll` (a `rules.Detail` as JSON, empty string for no roll) and
`turn.speaker` (the answering NPC's name, empty for the Narrator).

The two campaign-scoped payloads are structs for one reason: **one queue set serves every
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
| CampaignService | `campaignservice.go` | creating, listing and opening campaigns, and drafting a new one from its notes |
| CanonService | `canonservice.go`, `canoncompose.go` | world rules, factions, tenets, the budgeted canon block, and composing all three from a world's notes |
| CastService | `castservice.go` | NPCs, their state, factions and the digest inspector |
| CharacterService | `characterservice.go`, `characterread.go`, `charactercompose.go`, `cardimport.go`, `charactertraits.go` | the player and NPC sheets, cards, traits, and the reader's propose-then-accept |
| PortraitService | `portraitservice.go` | portrait upload and normalisation |
| ThemeService | `themeservice.go` | transcript palettes, validated again on the way out of storage |
| PlaceService | `placeservice.go`, `placecompose.go` | places, their conditions and links, travel, and composing a map from notes |
| ItemService | `itemservice.go` | what characters carry, and what it grants them |
| ObjectiveService | `objectiveservice.go` | what the player is working on, and the log of what moved it |
| ThreatService | `threatservice.go` | what is coming for the player, its clock, and the log of what wound it |
| ProposalService | `proposalservice.go` | the shared review: what an agent suggested, and what a player accepted |
| SessionService | fourteen files, below | the turn loop, retry, scene end, the journal |

**A service is a struct, not a file, and three of them are spread over several.** Wails binds
`(service struct, exported method name)` and is entirely file-agnostic — proven by
`canoncompose.go`, whose methods land in `canonservice.ts`, and by `worldtick.go`, whose
`AdvanceWorld` lands in `sessionservice.ts`. So splitting a service across files is free, and
`SessionService` is split across **fourteen**, because one file had reached 3547 lines:

| File | Holds |
|---|---|
| `sessionservice.go` | the struct, the queue, and the events it emits |
| `playview.go` | `View`, the rail, `Journal` — what the play screen reads |
| `turnloop.go` | `Submit` and everything one turn does |
| `wayfind.go` | following the prose when it walks the player somewhere else |
| `retry.go` | rewriting the last reply without re-running the turn behind it |
| `prompts.go` | `buildInput`, `npcInput` and the situation blocks they assemble |
| `beats.go` | the Director's move, and who answers out loud |
| `presence.go` | who is in the room, and cast lookup by name or id |
| `sceneclose.go` | `EndScene`, `openScene`, the pace of the next one |
| `chronicling.go` | the scene-end passes and what they change |
| `checkturn.go` | `resolveCheck` and what a roll makes true |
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

`CanonService` borrows `SettingsService` so token counts use the loaded model's own tokeniser,
which is why settings must start first; and `CanonService`, `CharacterService`,
`PlaceService` and `SessionService` are handed the *same* `modelQueues` (`queues.go`), because a card reading, a
world reading and a player's turn are all model calls and KoboldCpp does one thing at a time.

**Schema changes go in a new migration file.** `internal/store/migrations/NNN_name.sql`,
applied in numeric order and recorded in `schema_migrations`. Never edit `001_init.sql`:
databases that already ran it will not see the change. Connection PRAGMAs live in `Open`, not
in a migration, because `journal_mode` cannot run inside the transaction each migration uses.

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

**Who is told what.** Sixteen agents share one model, and most defects in this app are an agent
being told something it should not have been, or not told something it needed. Changing what an
agent receives means changing this table.

| Agent | Receives | Must NOT receive |
|---|---|---|
| Narrator | canon, brief, scene summaries, the player's name / persona / card block / long-term goal / tags, the resolved roll, this scene's turns **with every other speaker named** (`agents.transcriptMessages`; its own beats stay bare), **where the scene is** (name, description and condition labels, `agents.PlaceBlock`), **what the player is working on** (open objectives, progress as words, `agents.ObjectiveBlock`), and **what up to four present characters want** — short-term goal, next step and disposition in words (`memory.Pressures`), **what they have to hand** (item names and their states, `agents.GearBlock`, beside the tags), the roll's **verdict in words** and who it was aimed at (`agents.OutcomeBlock`) AND **what that roll changed** (`agents.AftermathBlock`) — those two last, in that order | the player's **secrets, voice and speech samples** — see `memory.narratorCardOrder`; and any NPC's card, secrets or voice: a pressure line is one sentence about a want, not a character to inhabit. It also may not WRITE any of them: no dialogue for anyone ever, and no deciding what a named character **wants, feels or sets out to do** — see `castRule`. It MAY write how somebody answers what just happened, in deeds; that half opened up when fights stopped supplying enemy actions |
| Opening | the same, plus the closed scene's summary, **the scene's PACE** and **any threat that has just arrived** (`Arrival` — a name and a line of prose, never the clock's count) (`openingPaceRule` — the only prompt in the app told it, since the Director's grammar already enforces it), and **each present character's live tags**; its place is inherited, so a scene change moves time and not the room. It gets the **gear block** too, for the reason it gets everyone's tags: the transcript has just been cleared, so nothing else here remembers the mail was split | the same three — but it KEEPS the licence to write other people's dialogue (`othersMaySpeak`), being the one prose beat with no responder behind it |
| NPC | canon, their own 700-token digest — identity, card *including their secrets*, goals, disposition in words, faction code + standing + rank, tags, witnessed memories — the player's name, this scene's turns **with everybody else named and their own lines bare**, plus **the beat they are answering into** when the Narrator just wrote one (`Happening`, in the system prompt: the transcript is a strict alternation ending in the player's line, so a second assistant message would leave the request ending on an assistant turn) and **the Director's move as a gloss** when it was a voiced one (`Beat`), plus **what they are wearing and carrying** with its states (`agents.WornBlock`) — the same data the Narrator's `GearBlock` carries under the opposite instruction, since this block exists so a character's own dress and state reach the prose | the resolved roll: `NPCInput` has no Outcome field, so an NPC who speaks on a check turn does not know what the dice did. It also may not narrate: `ProseFormatNPC` confines the asterisks to this one person, never the room, the weather or anybody else |
| Skill check | the PLAYER's name and tags **as slugs** under the handle `actor` — they are the default actor and now also a possible target — the others present as short handles (`t1`) with their tags, the condition vocabulary — the catalog plus the CONDITION slugs this campaign has used, narrowed in `store.TagVocabulary`'s own query — the room's conditions **as slugs**, labelled as already counted, and **the player's things as handles** (`i1`, at most `MaxItemHandles`, equipped first) with the item vocabulary | store ids, personas, digests, any **trait** slug, **place condition** or **item state** — all four catalogs are written into one `tags` table, so the vocabulary query is what keeps them apart — a place's NAME or description (a referee offered a building will target it), **anyone else's gear** (walk-ons have no item rows, and a wider list means breaking the wrong person's sword), **the player's objectives** (a referee that knows the roll matters will decide it succeeds), and **canon** |
| Chronicler | the scene's transcript **with each line attributed by name**, the cast's names **as a whitelist**, the places already known by name, the **PLACE condition catalog** (so somewhere it proposes arrives with what the scene showed, enumerated into the grammar so an invented slug is unemittable), the **names of what is already coming** (so it proposes a monster once rather than at every close), and the open objectives as handles (`o1`) with their progress in words | anything else, **canon most of all**, and **how close any threat is** — the question it is asked is "is this already known", and a chronicler shown a clock would write the scene towards it; every entity it names is checked against that list, and every handle against that list |
| Historian | several summaries at one level, oldest first, plus the campaign's name, brief and the player's NAME | canon — a fold that could see the world's rules would tidy the account towards them, the chronicler's reason one level up; the transcript, the cast, and anything mechanical. It has no arrays and no entity list to validate against, because there is nowhere for a name it invents to land |
| Plot checker | active world rules with their ids, the new facts, the summary | everything else — it must cite a real rule id or its finding is discarded |
| Reader | one card rendered at `ReaderBudget`, the traits already held, the **trait** vocabulary | the condition vocabulary, which would invite a permanent `wounded` |
| Cartographer | the map's freeform notes (capped at `store.MaxPlaceNotes`), the campaign name and brief, the places already on the map by name, and the PLACE condition catalog | the condition and trait catalogs — this is the third catalog precisely so a room cannot be `wounded`, carrying an until-healed tag no healing path reaches; and anything from play |
| Loremaster | the world's freeform notes (capped at `store.MaxWorldNotes`), the campaign name and brief, the canon already written, and the condition + trait slugs a rider may name. Runs THREE passes over that one input — rules, factions, objectives | the transcript, the cast, and anything from play — it reads an authored document, not a game in progress. Its closed vocabularies are in the GRAMMAR rather than only the prompt. Also the objectives the campaign already holds: that block is the canon already written, offered so a pass adds rather than restates, and a loremaster shown a list of somebody's errands starts writing the world around them — a restated objective is caught on the way out, by `Existing` |
| Premiser | the new-campaign form's two note boxes, labelled separately, and the narrative language | anything else — there is no campaign yet. It runs BEFORE any row exists, which is also why it queues under the empty campaign id rather than a real one |
| Composer | the author's freeform notes (capped at `store.MaxNotes`, and an import's own prose arrives as exactly that) and the name the editor already has | the current card — handed it, a model refines and echoes rather than files; the trait vocabulary, which is the reader's pass and not this one; and anything from play |
| Tick | one entity's goals and description, plus what was already tried | the player: `tickTargets` filters `kind='npc'`, pinned by a test |
| Router | the player's line and the names present | everything else; it answers one word |
| Director | the allowed moves with their glosses, who is present, what they want, the roll's band and readout, the last few beats, and — only when `mayVoice` allowed it — the question of **who answers out loud** | the moves Go did not allow — they are absent from both the prompt and the grammar, as is the speaker field itself when nobody may answer; and the transcript beyond a few turns: it chooses a beat, it does not write one |
| Wayfinder | the player's NAME, the room the beat started in, the beat itself, the line the player typed, and the places either of them NAMES — at most four, offered as handles (`p1`) with a trimmed description each | every other place on the map: a destination neither text mentions is unemittable rather than merely unlikely. Also the transcript, the cast, the roll and the objectives — it reads one finished paragraph and answers one question about it |

Three of those rows are load-bearing rather than tidy: the Narrator's withholdings, the skill
check's, and the reader's. Each is a case where handing over the extra information does not
fail — it produces prose or dice that are quietly wrong several turns later.

**Slices cross the boundary as `T[] | null`.** Go's nil slice becomes JS `null`, so every
generated binding that returns a slice is typed nullable even when the Go path always returns
an empty one. Call sites use `?? []`.

**Expected failures are returned as data, not errors.** `ConnectionStatus.errorCode` is the
pattern: an unreachable server is a state the UI renders. Reserve Go `error` returns for cases
the user cannot act on, and note they reach JS as an exception whose message carries the code —
`frontend/src/lib/errors.ts` extracts it.

**The frontend has no libraries and no router.** Svelte 5 runes only: `App.svelte` switches on
a `view` string and a `campaignTab` string, and three module-level runes — the palette in
`lib/theme.svelte.ts`, the cache in `lib/portraits.svelte.ts` and the locale inside
`lib/i18n/index.svelte.ts` — are the whole of the app's shared state. `.svelte.ts` is what makes
a rune legal outside a component — renaming one to `.ts` breaks it silently at build time.

The play screen is four components, not one: `Play.svelte` owns the campaign's state and the
events, `Turn.svelte` draws one entry in the transcript, `Roll.svelte` takes a roll apart and
`StateRail.svelte` shows the engine beside the prose. `Turn.svelte` takes flat props rather
than a `store.Turn`, because the line currently streaming is not a `Turn` yet — it has a role,
a speaker and text — and a second copy of that markup for the live case is how the two drift.

**Every visible string goes through `t()`**, and the catalogs are `frontend/src/lib/i18n/*.json`.
`internal/i18n/catalog_test.go` enforces three things across *every* file in that directory:
identical key sets to `en.json`, an `err.<CODE>` entry for each `apperr` code, and no empty
values. Adding a UI string therefore means adding it to `en.json` **and** `es.json`, and adding
a language means one JSON file plus a line in `LOCALES`.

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

- **A miss still reads as a hit about one beat in seven.** `OutcomeBlock` took it from 16 of 20
  to 3 of 20 and the wording is at the end of what prompt changes buy: sharpening it further made
  PARTIAL worse, and one of three misses in an end-to-end run still had a blade going into the
  target's forearm on a turn where the engine recorded no harm at all. The measurement is noisy
  at n=8 (1/12 and 2/8 on identical prompts), so treat ~15% as the figure and re-measure with
  `IPG_BAND_RUNS` before believing any single run. What is left is structural rather than verbal:
  a validation pass that re-narrated a beat contradicting the roll would cost a second generation
  on the most common turn in the game, which is the trade nobody has taken yet.
- **An authored rider cannot gate on a room's condition.** A place rider's slug never enters
  `inPlay` (`resolve.go:105`, populated at `:114` and `:146`, with the rider loop at `:167`), so
  `any_tag: ["pitch-dark"]` on a world rule matches nothing. Fixing it would mean riders keying
  off other riders, which the engine forbids by design so a result cannot depend on evaluation
  order — the same reason `Predicate` has no actor/target axis. Deliberate, and worth knowing
  before somebody authors a rule that silently never fires.
- **Nothing checks the total prompt against `Info.MaxContext`.** `CanonBudget` 600 and
  `memory.DefaultBudget` 700 are compile-time constants unrelated to what the server reports,
  and `HistoryTurns` and the summary count are limited by number, not by tokens. The estimator
  errs high, so the drift is in the safe direction, but nothing measures the sum. It has now
  been measured ONCE, by hand, against a real campaign and the loaded model's own tokeniser, to
  size `HistoryTurns` (see its doc): the Narrator's prompt is **2722 tokens** with everything
  but the transcript in it and canon at its budget, the NPC's **2190**, and a turn is **58**
  tokens on average with a p90 of 93. So a fat Narrator turn at `HistoryTurns` 40 lands near
  **6800**, which fits 8192. That is a snapshot, not a check — the numbers move with the
  catalogs, the card and the story pyramid, and nothing recomputes them. The fix is still the
  one nobody has taken: read `Info.MaxContext` and size the windows against it.
- **`remove` on a GRANTED tag is a silent no-op, and the outfit conditions made it reachable.**
  `ApplyEffects`' `OpRemove` UPDATEs `tags`, and a granted tag has no row there — so it affects
  zero rows, never reaches `landed`, and the aftermath block stays honest and says nothing. The
  referee now sees `armoured` and `well-dressed` in the actor's slugs and will reach for
  `remove` on a miss; `dropRelief` does not stop it, correctly, because removing a POSITIVE tag
  is a real cost of missing. The op that actually works is `add filthy` on the item's handle,
  and the prompt says so, but **which one the model reaches for has not been measured**. The
  failure is quiet rather than wrong: a proposal that lands nowhere, on a turn where the prose
  is free to describe a coat being ruined that the sheet still calls clean.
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
