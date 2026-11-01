# internal/store

SQLite (`modernc.org/sqlite`, pure Go); `migrations/*.sql` are embedded and applied in numeric
order.

The four catalogs `internal/rules` keeps disjoint in Go share ONE `tags` table here, so
several rules that read like engine rules are really schema rules — those are in this file.

## Load-bearing constraints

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
- **`ApplyEffects` returns what LANDED, not what was proposed.** Adding an already-active tag is
  a no-op, so a referee answering `wounded` on three consecutive misses proposes three wounds and
  applies one — and a Narrator handed all three writes a fresh injury each time for somebody
  whose state never moved. The consequence block is built from the returned slice, so the prose
  describes the same world the tags do. `internal/rules` still decides what SHOULD change; the
  store is the only thing that knows what did.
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
- **World notes are not the brief, and not on `Campaign`.** Migration 018 adds `world_notes` with
  `store.WorldNotes`/`SetWorldNotes` beside it, never reachable from `Campaign()` — that row is
  read on **every turn** for the language and the turn counter, and eight thousand runes of world
  bible would ride along on all of it to be thrown away. The `brief` stays what it is: one or two
  lines injected into every prompt. The notes reach a model on one button press and never during
  play.
- **FTS needs stopwords.** Retrieval matched an unrelated memory on the word "the", which
  would then occupy an NPC's digest budget and invite them to bring it up. `stopwords` in
  `internal/store/chronicle.go` covers English and Spanish; extend it with any new language.
- **Migration 028 adds two columns for one feature, and the second is a column rather than a tag
  on purpose.** `campaigns.register` selects which slice of the catalogs and the move list a model
  is offered; `npc_state.closeness` (0..3, clamped in `SetNPCState` beside the disposition clamp)
  is how far past strangers an NPC and the player are.
  Closeness could not be a row in `tags`, and the reason is the least obvious rule in the engine:
  **a target's tags invert**, so a `lover` tag at +1 on an NPC would make every roll aimed at them
  HARDER. A relationship is not an obstacle. That is the same argument that already keeps
  `disposition` off that table, and it is why this is the second scalar on `npc_state` rather than
  a fifth catalog.
  It has no `closeness_reason` beside `disposition_reason`: nothing writes one. Go raises it from
  a resolved roll and the sheet edits it, and inventing prose for either would mean writing it in
  the campaign's narrative language, which Go does nowhere in this app.
  Neither column has a CHECK. SQLite cannot alter one, so `rules.ValidRegisters` is the vocabulary
  — `023_scene_pace.sql`'s precedent, taken from `006_walk_ons.sql`. Both default to today's
  behaviour, so every row written before the migration behaves identically after it; verified
  against a real 70-turn campaign database rather than only against a fresh one.

- **A check that has been asked for and not yet rolled is a ROW, and one per campaign.**
  `pending_checks` (migration 029) exists because `session.Queue.Run` holds its slot for the
  whole of a job and refuses rather than blocks: waiting for a click inside one would leave a
  campaign permanently busy the first time somebody closed the app mid-question. The UNIQUE on
  `campaign_id` is the state the feature rests on — this campaign is waiting for exactly one
  answer — and `SetPendingCheck` REPLACES rather than failing on it, so a row that should not
  exist cannot strand a campaign behind a question nobody can answer. Three columns are written
  down rather than derived, each for its own reason. **`at_turn`**, because rolls come from
  `(seed, turn)` with no persisted generator, so the dice are fixed the moment the question is
  asked — and the live counter cannot stand in for it, since `AppendTurn` moves the counter and
  `Travel` appends a turn. **`plan_json`**, the referee's answer verbatim: it is a ~6s
  generation, and re-asking for it after the player has seen the odds would mean a referee that
  has seen them too, which is the pre-commit rule broken by the back door. **`preview_json`**,
  so the panel cannot drift from the plan it was built from. The row is DELETED on either
  answer rather than flagged, unlike a proposal — a proposal keeps its history because a model
  re-suggesting the same tavern every scene should be visibly doing that, whereas this is one
  question whose answer is already in the transcript, as a roll on the turn or as a beat in
  which the character did not go through with it.

- **A scene has a PLAN, and it is the third table shaped like `objectives`.** `scene_plans`,
  `plan_steps` and `plan_log` (migration 030) hold an intent, an ends-when, up to four steps and
  an audit trail — the same shape `014_objectives.sql` and `024_threats.sql` already settled,
  down to the `active | blocked | achieved | abandoned` vocabulary, because a fifth list of four
  words meaning the same four things is a list that drifts. `blocked` earns its place rather than
  being a synonym for abandoned: a step whose actor walked out of the room is resumable, and
  `stepHandles` offers it again the moment they are back.
  **One plan per scene, enforced by a UNIQUE**, and a revision REPLACES rather than adding: two
  plans would be two opinions about what the scene is for and nothing downstream could choose
  between them. `revision` carries forward across the replacement, so a plan rewritten three
  times says so. Spent steps are lost on a revision deliberately — what they DID is in the
  transcript, on `turns.plan_step`, which is the record that outlives the plan.
  What is deliberately absent is as load-bearing as what is there: **no pre-committed
  consequences** (the referee prices a check at the dice, from tags as they are then), **no beat
  schedule** (it would compete with `AllowedMovesFor` and `PatienceLimit`, and when two systems
  decide pacing one wins silently), and **no clock or progress ladder** — `objectives` and
  `threats` already are "an intention with a ladder" read from the player's side and the world's,
  and a third would be the two-words-for-one-state failure this schema has committed once
  already with `fights`.
  `turns.plan_step` is `turns.move`'s column one system over and for its two reasons: `Retry`
  reuses a beat verbatim rather than re-deciding it, and after a plan has been revised out from
  under a scene the transcript is the only place left that says what each beat was building
  toward. A VOICED move puts its step on the character's row rather than the narration's,
  exactly as the move itself does.

- **The campaign has a SPINE, and it CITES rather than restates.** `story_arcs` and
  `arc_stages` (migration 031) hold a premise and the stretches a campaign moves through. A
  stage has **no clock, no ladder and no counters** — `objectives` and `threats` are already an
  intention with a ladder read from the player's side and the world's, and a third would give
  this schema two words for one state, which is the failure it committed once with `fights`. A
  stage's `intent` names them; they move on their own, and the stage is the sentence saying what
  their moving amounts to.
  `current_stage_id` is what makes an arc LIVE, and it is the column every reader keys on: a
  spine with none tells the planner nothing, which is exactly the state of every campaign written
  before this. `SetArc` REPLACES — `SetPlan`'s reason — and lands the campaign in the first
  stage, because a stage list nobody has entered is one nothing can read a current stage from.
  `AdvanceArc` closes the stage and moves on in ONE transaction, since a stage closed without the
  campaign moving would be a spine with nothing live in it; reaching the end closes the ARC and
  invents no further stage.
  Migration 031 also **rebuilds `proposals`** — 026's precedent and its safety argument, nothing
  references that table — for two new kinds. `quest` is an objective that does not exist yet, and
  it is distinct from `objective`, which only ever CLOSES one. `stage` is the spine moving on,
  and it is a proposal and never an application: `ObjectiveService.Close`'s rule one level up,
  because advancing the arc is the largest claim anything here can make about a campaign.

## Architecture

**Schema changes go in a new migration file.** `internal/store/migrations/NNN_name.sql`,
applied in numeric order and recorded in `schema_migrations`. Never edit `001_init.sql`:
databases that already ran it will not see the change. Connection PRAGMAs live in `Open`, not
in a migration, because `journal_mode` cannot run inside the transaction each migration uses.
