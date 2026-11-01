# internal/rules

THE game engine: dice, tags, riders. Pure — no I/O, no clock, no global randomness. Nothing
else in the app may compute dice or tag arithmetic.

FOUR disjoint catalogs live here: `tags/` (conditions, reachable from a roll), `traits/`
(permanent, reachable only from the reader), `places/` (campaign-scoped, reachable from a roll
aimed at the room) and `items/` (campaign-scoped and all negative, reachable from a roll aimed
at a thing — the only one with a `suppresses` flag).

The root `CLAUDE.md` holds the invariants that bind every package: rolls derive from
`(seed, turn)`, a target's tags invert, tags are the shared world state.

## Load-bearing constraints

- **The catalog overrules the model on tag semantics.** `internal/rules/tags/*.json` holds
  canonical polarity, scope and localized labels. Measured: a real model proposed `wounded`
  as polarity **+1**, scope **exchange** — a wound as a benefit that expires immediately.
  Structure it gets right; meaning it does not. English defines mechanics, other languages
  translate only.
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
- **A place reaches the dice as a RIDER, never as tags on a participant.** `rules.PlaceRiders`
  builds one always-true `WorldRule` per condition, id `place:<slug>`, appended after the
  authored riders in `resolveCheck`. Put on the actor, a room's conditions are *optional* —
  the referee has to notice and name them, and a small model listing its own modifiers drops
  half of them. Put on both sides they cancel exactly, because a target's tags invert. As a
  rider it applies once, in Go, whether or not any agent mentions it, and `FiredRules` gives
  the roll box `place:pitch-dark` to explain the modifier with. Nothing in `internal/rules`
  needed changing to support it, which is the argument that it is the right shape.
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
- **A mend does NOT invert the target's tags, and it is the one exception.** Inversion reads the
  target from the actor's point of view and assumes the two are opposed. A patient is not an
  obstacle: measured on the first live NPC heal, `2d6=6 +wounded +badly-wounded = 8` — a healer
  given +2 for how badly hurt the person in front of her was, and since a mend is only ever
  attempted on somebody with something wrong with them, that was every heal rather than an edge
  case. `rules.Resolve` keys the sign on `req.Kind`, because the kind is exactly the question of
  whether this is being done TO somebody or FOR them, and the referee already answers it.
- **`seduce` is a tenth action kind, and the argument that it is the right shape is that
  `resolve.go` did not change.** An advance used to land in `KindOther`, which fires no rider
  (`kind.go`) and moves no disposition (`feeling.go`) — so the one kind of scene the player was
  actually playing was the one the engine could not see. It is NOT gated on the campaign
  register: flirtation happens in every register, and an authored rider gating on `seduce` must
  not go silently inert because somebody set the campaign back to standard, which is the
  invisible no-op this vocabulary was closed to prevent in the first place.
  **It does NOT take the `mend` inversion exception, and that is what made it free.** `Resolve`
  sets `sign = 1` only for `mend`, because a patient is not an obstacle; somebody being seduced
  IS what the roll is against, so inversion is correct and every polarity falls out of it —
  `chaste` is **+1** (good for its owner, inverting to a penalty on the advance) and
  `touch-starved` is **−1** (inverting to a help). What makes somebody hard to reach and how
  they can be reached are ONE list with two signs, which is the adversary catalog's finding
  arriving in a scene with no monster in it. `TestSeduceInvertsTheTargetsTags` pins it.
  It also gained a gloss in the referee's prompt, and that was measured rather than guessed:
  bare, *"I take Sera by the hand and draw her down onto the bench beside me"* came back
  **`move` 5 of 6** — the model read the relocation and not what was being asked of her. The
  gloss says outright that `move` is for crossing ground; **6/6 `seduce`** after, with the
  negotiation and the blow controls **6/6** unmoved. `mend` carries a gloss two lines above it
  for the identical reason, which is the precedent.
- **The `intimate` flag is the fourth one-catalog-two-vocabularies split, and it spans TWO
  catalogs where `adversary` spans one.** Conditions (`flustered`, `aroused`, `smitten`,
  `undressed`, `at-ease`) and traits (`alluring`, `shameless`, `tender`, `chaste`,
  `touch-starved`, `jealous`) both carry it, because both halves are needed and neither implies
  the other: a condition is what a roll may WRITE onto somebody and a trait is what the reader
  may find already true of them. `CatalogSlugsFor(register)` and `PersonTraitSlugs(register)`
  are the narrowed views, offered to a MODEL; `CatalogSlugs()` and `TraitSlugs()` are the wide
  ones, and they stay wide.
  **`CatalogSlugs()` must keep meaning every condition**, which is not a stylistic preference:
  `trait_test.go`, `item_test.go` and `place_test.go` walk it to assert that no condition is
  permanent, that none sets `suppresses`, and that the trait and place catalogs stay disjoint
  from it. Aliasing it to the standard slice — which is how the intimate flag first landed —
  left every one of those load guards blind to exactly the five slugs the newest flag holds
  back, which is the "fixture too thin" failure this repo has now made four times. A person
  choosing by hand gets the wide list too, for the reason `TraitVocabulary` offers every trait.
  There is no third answer, so every caller has to pick one and a default would be one of the
  two chosen by accident.
  **It decides what a MODEL is offered, never what is legal** — `Normalize`, `NormalizeOp` and
  `NormalizeTrait` never read it, so a player in a standard campaign types `smitten` and it
  resolves through the catalog with the catalog's polarity. One test in `intimate_test.go`
  asserts both halves in one place. It panics at load anywhere but `tags/`
  and `traits/`, `suppresses`' and `hinders`/`helps`' rule, and for their reason.
  A PLACE is deliberately not one of the two: a room being private is not adult content, it is
  `hinders`/`helps`, which already existed. `secluded` and `overlooked` are an ordinary
  unflagged pair, and `crowded`, `packed`, `deafening`, `hushed` and `familiar-ground` simply
  gained an opinion about `seduce` — nineteen entries to twenty-one and no new mechanism.
- **Closeness is a COLUMN and not a tag, because tags invert.** A `lover` tag at +1 on an NPC
  would make every roll aimed at them harder, which is exactly backwards: a relationship is not
  an obstacle. That is the same reasoning that already keeps disposition off the `tags` table,
  and it is the whole argument for `npc_state.closeness` (migration 028) existing at all.
  It is a SECOND axis rather than more range on the first, because the two can disagree and the
  disagreement is the point — somebody can distrust the player and still be close to them, and a
  system where a warm stranger and a hostile intimate behave identically is what this ends.
  Three things make it cheap. It reaches the dice as a synthesized rider (`BondRiders`, id
  `bond:closeness`), so `Predicate.ActionKind` does the kind-scoping and **`Resolve` needed no
  new branch and `Request` no new field** — `PlaceRiders`' shape exactly. `Always` must be false
  on it, the trap `loremaster.go` names, and a test walks it. And it is worth **at most one
  rung**, dead below closeness 2: `Band3`'s discipline for disposition, since a few good scenes
  becoming a permanent +3 on every roll would be an answer rather than a modifier.
  `SourceCloseness` is a **seventh** `Modifier.Source`, and `item.go`'s objection that "every
  source is somewhere a ±1 can hide" is answered the way `SourceRoom` answered it: without one
  this renders on the roll box as "world rule", claiming an author wrote it, and it is
  kind-scoped, which is precisely the case `SourceRoom` was added for.
  **`ClosenessShift` is reported by `Resolve`, as `Result.ClosenessShift`**, under the very same
  `req.Target != nil && targetID != req.Actor.ID` guard as `DispositionShift` — one condition
  covering both, because they answer the same question about the same person off the same band
  and two copies of that rule are two things that can drift. That closeness lands in a store
  column the engine has no field for is not a reason for the caller to decide when it moves.
  **It is a ratchet.** Only `(seduce, Full)` moves it, and a miss returns zero
  rather than −1 — a fumbled advance is embarrassing rather than a step backwards, and
  `flustered` is the slug that carries the embarrassment. `persuade` reads the rider and does
  not move it: talking somebody round is not getting closer to them. Nothing unattended brings
  it down; the sheet is the only thing that can, deliberately, so no background pass can undo a
  relationship the player built.
- **A target's tags invert.** They are read from the actor's point of view, so `wounded(-1)`
  on a bandit gives the attacker **+1** and `armoured(+1)` gives **-1**. This is the single
  least obvious rule in the engine; see `TestTargetTagsInvert`.
- **Riders never cascade.** Predicates see only the participants' applied tags, never modifiers
  another rider added — otherwise results would depend on rule ordering.
- **The trait catalog carries an ADVERSARY vocabulary, 21 slugs became 36, and it is read as TWO
  lists.** One file rather than a fifth catalog, because they are the same thing mechanically:
  permanent, ±1, refused by the referee, reachable only from the reader and from
  `internal/agents/adversary.go`. The additions exist because the original vocabulary is human
  and medieval-social — `noble-born` and `illiterate` say nothing about a flood — and a monster
  whose only strengths are `strong` and `hardy` is not a monster. **The collision surface shaped
  the list**, `places/`' finding again: `armoured` and `poisoned` are already CONDITIONS, so the
  slugs for armour and venom became `thick-hided` and `venomous`; `slow` is already a trait, so
  the opposite of turning quickly is `unwieldy` rather than `slow-to-turn`, which would have
  shadowed it. `TestNoSlugAppearsInTwoCatalogs` catches all of that.
- **The `adversary` flag splits ONE catalog into two vocabularies, and it changes no mechanics.**
  `PersonTraitSlugs()` is what the READER is offered; `TraitSlugs()` — everything — is what the
  adversary agent and the character sheet's own picker get. `NormalizeTrait` never reads the
  flag, so every slug stays legal from everywhere: a player who wants `venomous` on their own
  character types it and it resolves through the catalog exactly as before. It decides what a
  MODEL is shown, never what the engine accepts.
  **It exists because the two prompts were measured failing in OPPOSITE directions off one
  shared list, which is what says the fix had to be two lists rather than a better one.** Handed
  the widened catalog, the reader read *"two fingers short on the left hand"* as `unwieldy` — a
  monster's slug meaning "cannot pivot once committed" — where `lame` was right, **1 run in 3**;
  narrowed, `lame` **3 of 3**, and the rest of the reading tightened with it. Handed a list with
  no word for a force that can only follow terrain, the adversary agent called a rising flood
  `bound-by-oath`, **2 runs in 4**; with `predictable` added — free to add, because the reader
  never sees it — **0 of 4**, and it became the flood's key weakness in all four.
  It is the same shape as `suppresses` (items only) and `hinders`/`helps` (places only): one
  per-entry field belonging to exactly one catalog, panicking at load anywhere else, with
  `TestOnlyTraitsAreAdversarial` saying so in a place somebody reads.
- **A world rule CAN gate on the room, and for thirteen milestones it could not.** A place's
  conditions reach the dice as synthesized riders (`PlaceRiders`), so their slugs never entered
  `Resolve`'s `inPlay` map and `any_tag: ["pitch-dark"]` on an authored rule matched nothing —
  silently, while `RuleEditor.svelte` went on inviting authors to write exactly that. The room is
  now collected in a pass of its own BEFORE any predicate is evaluated.
  **This is not riders keying off riders**, which the engine forbids so a result cannot depend on
  evaluation order, and the distinction is the whole argument for the fix. A room's conditions
  are an INPUT — rows read from the database before `Resolve` was called, exactly like the
  actor's tags — and nothing any rider does can change them mid-resolution, so every rule sees
  the same room whatever order they are in. The order-dependence hazard is about a rider gating
  on a tag another rider ADDED, and no rider adds a place condition.
  Read off the rider IDs by `placeRiderPrefix` rather than from a new `Request` field, which is
  the argument `SourceRoom` already makes ten lines below it: a second field carrying the same
  conditions is a thing that can disagree with the first. And **every condition counts, whether
  or not its own rider fires** — a room is dark while you are talking in it, even though darkness
  does not make talking harder, so `pitch-dark` is a fact a rule may gate on rather than a
  modifier that happened to apply. `TestTheRoomIsInPlayEvenWhenItsOwnRiderDoesNot` is that half.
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

## Preview and Resolve are one code path

`PreviewRoll` answers "what will this roll use" without rolling, so a check can stop and show
the player what they are up against. The one thing that must never happen is for that answer to
differ from what the roll then uses — the player would be reading a promise the dice do not
keep, silently, at the exact moment they are being asked to trust the arithmetic.

So it is not a second implementation. `assemble` is the dice-independent half of a resolution —
the actor's tags at face value, the target's inverted (except on a `mend`), standing,
disposition, the room's conditions and the riders they let fire — and **both `PreviewRoll` and
`Resolve` call it**. `Resolve` is `assemble` plus `Roll(NewRNG(seed, turn), net)` plus the
consequence branch for whichever band came up. `preview_test.go` asserts the two agree on
modifiers, order, net, ignored slugs and fired rules across every source of a modifier there is,
and it fails a fixture that produces none — agreement between two empty lists is agreement about
nothing.

The type is `Preview` and the function is `PreviewRoll` only because Go will not let a type and
a constructor share a name; the type is what callers name. It takes no `(seed, turn)` and
consumes nothing, so it can be rebuilt on every read of the play screen and on a restart without
anything shifting.
