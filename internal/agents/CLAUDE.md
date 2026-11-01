# internal/agents

Prompt assembly and output parsing for the eighteen agents. Prompts are authored in ENGLISH
whatever the campaign language, with the output language as a directive at the END of the
system prompt where a small model weights it most.

Most defects in this app are an agent being told something it should not have been, or not
told something it needed. **Changing what an agent receives means changing the *Who is told
what* table below.**

The root `CLAUDE.md` holds the engine-wide invariants; `internal/rules/CLAUDE.md` holds the
four catalogs an agent's vocabulary is drawn from.

## Load-bearing constraints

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
- **Agents use `/v1/chat/completions`, never `/api/v1/generate`.** Measured against 1.119
  with an instruct model, raw completion returned an **empty string** for a plain
  instruction: it bypasses the model's chat template, so the model sees a shape it was never
  tuned on and emits EOS immediately. The chat endpoint applies the template (jinja), honours
  `grammar`, and streams. `Generate`/`Stream` are kept for base models but agents must not use
  them. Chat stream frames differ: `{"choices":[{"delta":{"content":...}}]}` ending in `[DONE]`.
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
- **The referee gets the room's SLUGS and never its name.** `SkillCheckInput.PlaceConditions`
  is slugs only, and a place must never appear in `SkillCheckInput.Scene`: an entity list is
  a list of things that can be swung at, and a referee offered "the Copper Kettle (id: t3)"
  attacks the building. The prompt also says outright that they already affect the roll,
  because a model handed a list of slugs otherwise copies them into `actor_tags`, where they
  match nothing on the actor and land in `IgnoredSlugs`.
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
  fixture in `endscene_live_test.go`, against the ~15s the root `CLAUDE.md` recorded before. `items` was
  the array to drop if it regressed, and +22% for three systems that cost no extra call does
  not buy dropping it. Freezing BOTH halves of the "before" is what makes the number mean
  anything: driven by the current prompt, which asks for keys it cannot emit, the old grammar
  pads the keys it does have until it hits the cap — 35s and 2360 characters against 12s and
  830 — which measures the cost of a prompt/grammar mismatch and not the cost of the arrays.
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
- **A miss may take an advantage away and never a penalty, and that is enforced in Go.** Asked
  to fill in all three bands for a heal, a real model put `remove wounded` on the MISS band in
  two runs out of three — a roll that cannot be failed, which makes the dice decoration.
  `dropRelief` drops a removal on the miss band when the CATALOG says the slug is negative;
  removing a positive one survives, because a snapped lockpick is a real cost of missing. The
  prompt says it as well, and the prompt is a request.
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
- **A rich player card makes the Narrator perform.** Measured over five turns: with only a name
  and a one-line persona it quoted the player 0 times out of 5; given a card it quoted them 5
  out of 5, inventing "Out of the way." on their behalf. `agents.silenceRule` names the player
  (a pronoun collides with the "you" of the instructions) and forbids *dialogue* specifically
  rather than narration generally, because everyone else speaking is wanted. With it: 0 of 5.
  A raw quote count cannot measure this — it cannot tell an NPC speaking from the player being
  spoken for — so `card_live_test.go` reports the count and fails only on an attribution that
  reads one way.
- **`actor` means WHOEVER IS ATTEMPTING, and for one milestone it meant two different people.**
  `agents.PlayerHandle` and `rules.OwnerActor` are both the string `"actor"`. The prompt showed
  the PLAYER under that handle while `{"owner":"actor"}` resolved to `Request.Actor.ID` — and
  `CheckPlan.Actor` has been able to name somebody else since the mend work, so a referee doing
  exactly what the prompt taught it and writing `owner: actor` to mean the player put the cost on
  the HEALER. Silently, with the character sheet as the only evidence. It was reachable the day
  an NPC could act and it becomes routine the day the world rolls unprompted.
  One word, one meaning: `ActorName`/`ActorID` are the attempter's, the section heading becomes
  *Who is attempting this* when Go pinned somebody (and stays *The player character* verbatim
  otherwise, so every measurement taken on that prompt still stands), the **player is offered in
  `Scene` as an ordinary entity** whenever they are not the one acting — without that an attempt
  on the player resolves its target to `actor`, which is now the attacker, and the guard swings
  at himself — and `resolveTarget`'s parameters are the attempter's. `SkillCheckInput.Pinned`
  narrows the grammar's actor arm to that one literal, `AllowedMoves`' discipline, and the Go
  side re-asserts it because a grammar KoboldCpp cannot parse is discarded in silence. The guard
  is `initiative_test.go`, at the seam, for `pacing_test.go`'s reason: neither package's tests
  could see this on their own.
- **The campaign has a SPINE, and it is a fourth loremaster pass rather than a new agent.**
  `campaigns.brief` was one or two lines and `summaries.level='arc'` is a compression tier, so
  nothing anywhere said where a campaign was GOING. `loreArcTask` reads the same world notes the
  other three passes read — a spine is what a world is FOR, which is `loreObjectivesTask`'s
  argument one level up — and produces a premise plus three to five stages. A fourth PASS and not
  a fourth array, for the reason there are already three: a list-shaped thing appended to a
  grammar that has one is the thing that vanishes when an answer truncates. `ArcGrammar` is
  SPACED at the array boundary, this file's twice-measured exception.
  It deliberately did NOT go on the premiser, which is where it was first planned. That grammar
  carries three separately measured findings — `name` last because a title compresses a premise,
  no empty alternative on the two fields that always have an answer, and `{m,n}` length bounds
  that are the only use of that construct in the app — and a nested array is exactly the shape
  those measurements were not taken against.
  **A stage keeps no score.** No clock, no ladder, no counters: `objectives` and `threats`
  already are an intention with a ladder read from the player's side and the world's, and a
  stage's intent NAMES them. The prompt says so outright because a model asked for the stages of
  a story reaches for "three of the five relics", and `TestLiveArcHasNoCounters` looks for
  exactly that.
- **The chronicler proposes QUESTS, and answers one question about the spine.** `quests` is a
  sixth array — second-to-last, ahead of `threats`, which keeps that array's own argument intact
  since a missed threat is the one that costs least. Until it existed the chronicler could only
  CLOSE an objective the player already had, so a scene that turned up a debt or a door had no
  route into `objectives` at all. Capped at `MaxProposedQuests` (2) against the loremaster's 4,
  because this fires at every close rather than once over a document, and deduplicated against
  what the player is already working on — the threats array's argument, one list over.
  **`stage_done` is a SCALAR, and that is what makes it affordable.** Each array on this agent
  measured +22% on a close; a bool and a short prose field cost a handful of tokens and have no
  empty-list bias to fight. It is absent from prompt and grammar when the campaign has no live
  stage, `MayVoice`'s treatment of `speaker` and the Director's of `step`, so a campaign with no
  spine sends what it always sent. `stageQuestion` spends most of its words arguing for "not
  yet", `speakerQuestion`'s shape: a model asked at every close whether the story has moved on
  will say yes, and a spine that advances every close is a campaign with no shape at all.
  `MaxTokens` went 980 → 1080 with the array.
- **A scene has a PLAN now, and the Director gained a field rather than a job.** The planner
  (`internal/agents/planner.go`) is the first agent in this app asked to look FORWARD: every
  other one answers a question about right now, which is why nothing could ever build toward
  anything. It writes an intent, an ends-when and up to `MaxPlanSteps` (4) steps at the scene
  close, in its own slot, AFTER the opening beat — the opening streams, so the player is reading
  a paragraph while it generates. Its grammar is **SPACED at the array boundary**, this file's
  twice-measured exception: compact, the cheapest continuation after `[` is `]`, and for a
  planner that means a scene with no plan wearing one. `WorldHandle` is the actor of a step
  nobody attempts, a handle rather than an empty string for `StayHandle`'s reason.
  **The Director keeps its whole vocabulary and answers one more question.** The move is HOW the
  world presses and the step is what the pressure is ABOUT; those are orthogonal, and every
  measured thing in this agent lives in the move. `AllowedMovesFor`, `PacingMoves`,
  `PatienceLimit`, `WorldMoves` and the `(seed, turn)` `FallbackMove` are untouched. Four details
  are each borrowed from a finding already in this file: the step arm is **absent from prompt and
  grammar** when there is no plan (`MayVoice`'s treatment of `speaker`), so a campaign without one
  gets byte-identical output and every number in `director_live_test.go` still stands — the guard
  is `TestWithNoPlanTheDirectorIsUnchanged`; "none of these" is a **handle** (`s0`), never an empty
  alternative, which is `StayHandle`'s finding for the fourth time; the step list renders **LAST
  with its rule beneath it**, `wayfinderRule`'s measured position; and `step` is **FIRST in the
  grammar root**, because key order is generation order (`premise.go`) so the move is chosen to
  serve the step rather than the step chosen to explain the move. `MaxTokens` went 48 → 64
  regardless — this agent does not run `closeJSON`, so a truncated answer falls through to the
  fallback and looks exactly like a world that never presses.
  **The plan never reaches any prose agent.** Not the intent, not the steps, not the ends-when.
  The pressure block's finding is measured three separate times above — handed a bare list, a
  model reports it back — so a Narrator given a plan writes *about* the plan. Only the Director
  sees it, only as handles, and what crosses into prose is what always crossed: one move gloss,
  one target, one verdict, one aftermath. That is the biggest risk in the feature and that is the
  whole mitigation.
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
- **"The end of the prompt" meant the end of the SYSTEM prompt, and for two milestones that was
  not the end of the prompt.** Three separate comments in `narrator.go` argued that the move, the
  verdict and the aftermath belonged at the bottom because a small model weights the end hardest.
  They were at the bottom of `systemPrompt`. `messages()` then appends the whole scene transcript
  and the player's line after it, so the block carrying the one fact that decides the beat sat
  **two to four thousand tokens** behind every word of the scene. `personReminder` had already
  measured exactly this hazard one agent over and drawn the only conclusion available — a rule
  holds 10/10 in front of a clean transcript and **0/10** in front of one arguing the other way,
  and adding a clause telling the model to ignore the transcript changed **nothing** — but the
  finding was read as being about that one directive rather than about position. `beatTrailer`
  (Narrator) and `NPC.beatTrailer` carry the per-beat blocks on the end of the player's message
  now, where the request still ends on a user turn. **MEASURED, 26B Q4, two independent passes of
  12** (`position_live_test.go`): over a 24-row transcript whose every line argues the blow lands,
  with the dice saying MISS, the frozen arrangement wounded the target **4/12 and 3/12** and this
  one **0/12 and 0/12**. `TestLiveBandFidelity` did not move (2/10), which is the prediction and
  not a disappointment — a one-line transcript has no distance to close, and **that is why the
  defect survived three prompt revisions**: every fixture that measured it was thin enough to
  hide it. The first fixture written for this measured 0/12 against 0/12 for the same reason and
  is documented on `deepSceneInput` rather than deleted. Only the per-BEAT blocks move; the
  standing situation and the three static directives stay, `transcriptRule` opening with "In what
  follows" and having to precede what it describes. A second effect worth having: what is left in
  front of the transcript no longer changes turn to turn, so system prompt plus transcript is an
  append-only prefix KoboldCpp can fast-forward instead of reprocessing cold.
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
- **A threat gets a BODY, and the mechanic for it already existed.** `store.Threat.EntityID` has
  been on the row since migration 024 — *"the character this threat is, when it is one"* — and
  nothing ever filled it: `ThreatService.Save` set it only from a dropdown of the existing cast,
  `ProposalService.Accept` deliberately left it empty, and the chronicler is forbidden to name
  one. So a landed threat reached the Narrator as `Arrival{Name, Detail}` and **that was its
  entire description anywhere in the app** — no character row, therefore no rows in `tags`,
  therefore nothing for `rules.Resolve` to invert. The monster was prose and the engine could not
  see it; a player who swung at it got a blank ephemeral walk-on that `ForgetWalkOns` deleted at
  the next close. `internal/agents/adversary.go` answers four keys — a persona, traits, the
  `weakness` slug, and the `how` — and **no engine work was needed**, which is the argument that
  this is the right shape: a target's tags invert, so a positive trait makes the thing harder to
  affect and a negative one makes it easier, and "what makes it formidable" and "how it can be
  beaten" are ONE list with two signs. It is a dedicated agent rather than the composer followed
  by the reader for the budget: that pairing is two generations (~17s and ~8s measured) producing
  eight card fields aimed at a person with fears and relationships, half of them wrong for a
  flood, and this runs inside a scene close already at ~18s.
- **A monster with no way to beat it is UNEMITTABLE, and getting there took a second grammar.**
  The first draft was one `traits` array with a `polarity` field, which is the reader's shape,
  and against a real model it failed **3 of 6 runs** — not on malformed JSON but on a body
  carrying nothing but strengths, which `parseAdversary` refused and the retry did not correct.
  That is this file's own empty-list bias arriving one level in: after `},` the cheapest
  continuation is `]`, so an array told to write the good things first and the bad things after
  reliably stops in between. The fix is the discipline `StayHandle`, `AllowedMoves` and
  `premise.go` all arrived at — **remove the cheap alternative rather than argue with it in
  words**. Two arrays, `hard` and `ways_in`, each requiring at least one entry. `polarity` left
  the wire entirely as a side effect: the array an entry sits in says its sign, and the catalog
  overrules that in turn, so a known slug filed under the wrong heading is re-sorted in Go rather
  than believed. **MEASURED, 26B Q4, three fixtures — a creature, a person, and something not
  alive**: 3 failures in 6 and ~17.4s a body before; **0 in 6** and ~14.2s after; **0 in 12** and
  ~12.9s once the prompt also said *"ONE that is really true of this thing beats two that are
  nearly true"*, which cut second-slot padding from most runs to 2 of 12. It got FASTER as it got
  more reliable, because polarity stopped being generated and nothing needed a retry.
- **The Go checks are the backstop, not the defence, and the asymmetry between them is
  deliberate.** No persona and no surviving way in are REFUSED, because there is nothing to fall
  back to — Go cannot invent a weakness without inventing a trait, and the catalog's polarity is
  the one thing a model is never allowed to decide. A `weakness` naming something that is not a
  way in is REPAIRED to the first one, because that costs a line of prose naming the wrong trait
  while a retry costs a whole generation on a scene close. The residue the grammar cannot catch
  is a `ways_in` array whose only member is a condition, a placeholder, a duplicate, or a catalog
  slug whose real polarity is positive — which is why the check reads the RESULT rather than the
  input array. The caps are **per array** (4 and 2) rather than over the total for the same
  reason the grammar is two arrays: a single cap of six applied to a body that led with seven
  strengths would drop every way in, silently rebuilding the thing the grammar just made
  unemittable. Six all told against the reader's eight, because nothing reviews the automatic
  path — a reading is eight checkboxes in front of an author, and these land on a character the
  moment a clock fills.
- **The adversary trait slugs measured right, and the one place they did not is what produced the
  vocabulary split.** `TestLiveAdversaryStaysInTheCatalog` reports **15 traits from the catalog
  and 0 invented** over three runs, which is the number saying the vocabulary was the right one —
  a high invented rate would mean the catalog is missing the words a monster wants. What it did
  not cover was a threat that is not alive: asked for a second way into a rising flood the model
  reached for `bound-by-oath` in **2 of 4 runs**, reading it as "it obeys the channel". The
  vocabulary had no word for a force that can only follow terrain. Adding one used to mean
  polluting the READER, which is handed the same list — so `rules.PersonTraitSlugs()` was split
  off first, and then `predictable` cost nothing: **0 of 4** afterwards, and it is the flood's key
  weakness in all four. Two defects, one piece of machinery, and neither was fixable alone. See
  `internal/rules/CLAUDE.md`.
- **The opening beat is shown the strengths and FENCED on the weakness.** Both travel, and the
  asymmetry is the whole care in `arrivalBody`. Strengths go in plainly — they are what a person
  in the room would see — under `openingSystem`'s standing ban on naming game terms, and as bare
  slugs rather than through `renderTags`, because a "(+1)" in front of a paragraph is an
  invitation to put the number in the paragraph. The weakness goes in under a prohibition
  repeated three ways, because the failure is total and one-way: a beat that says which blow will
  kill the thing has spent the discovery permanently and no later turn can put it back. It is
  sent at all because a good entrance foreshadows, and the precedent saying that is keepable sits
  three paragraphs above it in the same prompt — *"a bleeding man favours the arm, a tired one is
  slow to rise"* is this identical instruction, held for conditions, since M0. The player then
  finds the way in the two honest ways: by trying something and reading the roll box, since a
  negative trait on a target inverts into a modifier they can see, and by reading the sheet.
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
- **The Director had eleven moves and nine of them were adversarial, which is why a tender scene
  kept acquiring a monster.** `directorSystem` asks for *"the one that costs the player the most
  interesting thing right now"*, and in a scene where nothing is being fought over the cheapest
  honest answer to that question was `show-a-sign-of-an-approaching-threat`. Six moves marked
  `"intimate": true` in `moves/en.json` are what it can reach for instead, filtered out of
  `AllowedMovesFor` at `rules.RegisterStandard` and therefore absent from the grammar — the
  discipline `StayHandle`, `AllowedMoves` and `premise.go` all arrived at, so an unwanted move is
  unemittable rather than discouraged. They JOIN the eleven: a campaign with intimate scenes in
  it is still a campaign, and a threat still has to be able to land in one. `loadMoves` gains a
  **ninth panic site** — an intimate move may only carry an intimate condition, since one whose
  cost a standard campaign is not offered would be half-wired and invisible.
  `AllowedMoves(band, recent, pace)` stays the three-argument default and `AllowedMovesFor` is
  the one that takes a register — `CatalogSlugs`/`CatalogSlugsFor`'s arrangement one package
  over, and for its reason: exactly one caller in play varies (`SessionService.direct`), so the
  band and pacing tests keep the shape they were written with instead of repeating a constant
  thirty times, and a fifth knob cannot silently transpose with a fourth that is not there.
  **One of the six is `voice: world` and that is not a rounding decision.** `WorldMoves` strips
  every voiced move whenever nobody is going to answer, and falls back to the UNNARROWED set
  when narrowing empties it — so a register whose additions were voiced end to end would hand
  the Narrator the eleven adversarial moves again on exactly the beats where it is carrying the
  scene alone. `let-the-room-close-in` is what survives there, and a unit test says so.
  **MEASURED, 26B Q4, n=6 per cell, two quiet beats behind each** (`register_live_test.go`), and
  the fixture correction is half the finding — with `recent` EMPTY the Director answers
  `a-quiet-moment` on band `none` almost every run in either register, which measures the first
  beat of a scene and nothing else. It is not a positional bias: on band `full`, where
  `a-quiet-moment` is equally allowed and equally first in the sorted set, the model reaches
  past it 3/3. `twoQuiet` is what breaks the tie in real play. With the window populated:

  | fixture | register | intimate | picked |
  |---|---|---|---|
  | tender | standard | **0/6** | make-them-choose 3, reveal-an-unwelcome-truth 2, **show-a-sign-of-an-approaching-threat 1** |
  | tender | intimate | **5/6** | let-a-want-show 5, make-them-choose 1 |
  | ordinary | standard | 0/6 | make-them-choose 3, show-a-sign 2, reveal 1 |
  | ordinary | intimate | **0/6** | announce-offscreen-badness 3, make-them-choose 2, show-a-sign 1 |

  Row one is the reported defect in a line and row two is the fix. **Row four is the one that
  decided it ships and it is deliberately not asserted**, because a tense scene pressing with a
  threat is the right answer rather than a regression — what it shows is that widening the
  catalog did not re-weight a scene that was never about this. The register changed the tender
  scene and left the tense one alone. This is `openingPaceRule`'s live test's shape: assert the
  comparison and the controls, never a threshold on what a good beat is.
- **`registerDirective` renders to NOTHING at the default register, and that is what preserves
  every measurement in this file.** `openingPaceRule` is the precedent — it renders `""` at
  `even` for exactly this reason. It sits in `languageDirective`'s slot at the end of the SYSTEM
  prompt and does NOT ride on the user message: `beatTrailer` and `personReminder` have to,
  because they compete with two to four thousand tokens of transcript arguing the other way, and
  this is a standing fact about how the whole campaign is written that nothing in the transcript
  contradicts. Three call sites — Narrator, Opening, NPC — and not the chronicler, the historian
  or the plot checker, which summarise and validate.
  What it asks for is a REGISTER and not a subject: the Narrator already writes "concrete,
  sensory, present tense", and the instruction is that desire and the body are inside that
  rather than outside it. Measured n=4 per arm, both arms wrote the beat and neither refused;
  the intimate arm is the more physically specific of the two, and the move gloss is doing most
  of the work at a single beat. A negative assertion in `register_test.go` keeps it out of the
  standard prompt, the pattern that keeps `Canon` out of the referee.
- **The router sends an ADVANCE to the dice and leaves flirting in words as dialogue**, which is
  the same line the stance verbs draw one paragraph up: saying what you would like is not doing
  it. Reaching, closing the distance, taking a hand, a kiss — something is being attempted and
  it can be refused. **18/18** on three fixtures at n=6, with `TestLiveRouterClassifies` green
  as the regression arm. Change this prompt only with both running; the documented hazard is
  that a rule in the wrong paragraph once made a silent "I draw my sword" route to `npc_talk`.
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
- **Contradictions are suggestions, never actions.** The plot checker must cite a real rule
  id or its finding is discarded, and nothing is ever rewritten or blocked on its say-so.

## Architecture

**Who is told what.** Eighteen agents share one model, and most defects in this app are an agent
being told something it should not have been, or not told something it needed. Changing what an
agent receives means changing this table.

| Agent | Receives | Must NOT receive |
|---|---|---|
| Narrator | the campaign's REGISTER (as `registerDirective`, which renders to nothing at standard), canon, brief, scene summaries, the player's name / persona / card block / long-term goal / tags, the resolved roll, this scene's turns **with every other speaker named** (`agents.transcriptMessages`; its own beats stay bare), **where the scene is** (name, description and condition labels, `agents.PlaceBlock`), **what the player is working on** (open objectives, progress as words, `agents.ObjectiveBlock`), and **what up to four present characters want** — short-term goal, next step and disposition in words (`memory.Pressures`), **what they have to hand** (item names and their states, `agents.GearBlock`, beside the tags), the roll's **verdict in words** and who it was aimed at (`agents.OutcomeBlock`) AND **what that roll changed** (`agents.AftermathBlock`) — those two last, in that order | the player's **secrets, voice and speech samples** — see `memory.narratorCardOrder`; and any NPC's card, secrets or voice: a pressure line is one sentence about a want, not a character to inhabit. It also may not WRITE any of them: no dialogue for anyone ever, and no deciding what a named character **wants, feels or sets out to do** — see `castRule`. It MAY write how somebody answers what just happened, in deeds; that half opened up when fights stopped supplying enemy actions |
| Opening | the same, the register included, plus the closed scene's summary, **the scene's PACE** and **any threat that has just arrived** (`Arrival` — a name, a line of prose, and, once it has a body, that thing's persona and its STRENGTHS; never the clock's count, and its weakness only under `arrivalBody`'s fence) (`openingPaceRule` — the only prompt in the app told it, since the Director's grammar already enforces it), and **each present character's live tags**; its place is inherited, so a scene change moves time and not the room. It gets the **gear block** too, for the reason it gets everyone's tags: the transcript has just been cleared, so nothing else here remembers the mail was split | the same three — but it KEEPS the licence to write other people's dialogue (`othersMaySpeak`), being the one prose beat with no responder behind it |
| NPC | the campaign's REGISTER, canon, their own 700-token digest — identity, card *including their secrets*, goals, disposition in words, **how close they and the player have become, also in words** (`memory.closeness`, which renders nothing at strangers), faction code + standing + rank, tags, witnessed memories — the player's name, this scene's turns **with everybody else named and their own lines bare**, plus **the beat they are answering into** when the Narrator just wrote one (`Happening`, in the system prompt: the transcript is a strict alternation ending in the player's line, so a second assistant message would leave the request ending on an assistant turn) and **the Director's move as a gloss** when it was a voiced one (`Beat`), plus **what they are wearing and carrying** with its states (`agents.WornBlock`) — the same data the Narrator's `GearBlock` carries under the opposite instruction, since this block exists so a character's own dress and state reach the prose | the resolved roll: `NPCInput` has no Outcome field, so an NPC who speaks on a check turn does not know what the dice did. It also may not narrate: `ProseFormatNPC` confines the asterisks to this one person, never the room, the weather or anybody else |
| Skill check | the campaign's REGISTER, but only as the CONDITION vocabulary it selects (`rules.CatalogSlugsFor`) — never as the directive, this agent writing no prose; **whoever is ATTEMPTING** it, by name and tags **as slugs**, under the handle `actor` — the player on nearly every turn, an NPC when one was asked to do something or when a plan step says they are trying it — everyone else present as short handles (`t1`) with their tags, **the player among them whenever somebody else is attempting**, the condition vocabulary — the catalog plus the CONDITION slugs this campaign has used, narrowed in `store.TagVocabulary`'s own query — the room's conditions **as slugs**, labelled as already counted, and **the player's things as handles** (`i1`, at most `MaxItemHandles`, equipped first) with the item vocabulary | store ids, personas, digests, any **trait** slug, **place condition** or **item state** — all four catalogs are written into one `tags` table, so the vocabulary query is what keeps them apart — a place's NAME or description (a referee offered a building will target it), **anyone else's gear** (walk-ons have no item rows, and a wider list means breaking the wrong person's sword), **the player's objectives** (a referee that knows the roll matters will decide it succeeds), and **canon** |
| Chronicler | the scene's transcript **with each line attributed by name**, the cast's names **as a whitelist**, the places already known by name, the **PLACE condition catalog** (so somewhere it proposes arrives with what the scene showed, enumerated into the grammar so an invented slug is unemittable), the **names of what is already coming** (so it proposes a monster once rather than at every close), and the open objectives as handles (`o1`) with their progress in words, and **the stretch of the arc the campaign is in** with what would end it — asked one yes/no about whether this scene finished it | anything else, **canon most of all**, **the stretches of the arc still to come** (the pass that records what happened must not be shown what was supposed to happen — the canon argument, one table over), and **how close any threat is** — the question it is asked is "is this already known", and a chronicler shown a clock would write the scene towards it; every entity it names is checked against that list, and every handle against that list |
| Historian | several summaries at one level, oldest first, plus the campaign's name, brief and the player's NAME | canon — a fold that could see the world's rules would tidy the account towards them, the chronicler's reason one level up; the transcript, the cast, and anything mechanical. It has no arrays and no entity list to validate against, because there is nowhere for a name it invents to land |
| Plot checker | active world rules with their ids, the new facts, the summary | everything else — it must cite a real rule id or its finding is discarded |
| Reader | one card rendered at `ReaderBudget`, the traits already held, and the PERSON half of the trait vocabulary for this campaign's register — `rules.PersonTraitSlugs(register)` | the condition vocabulary, which would invite a permanent `wounded`; and the ADVERSARY half of the traits, which measurably degraded its readings — `unwieldy` for a smith missing two fingers, 1 run in 3 |
| Cartographer | the map's freeform notes (capped at `store.MaxPlaceNotes`), the campaign name and brief, the places already on the map by name, and the PLACE condition catalog | the condition and trait catalogs — this is the third catalog precisely so a room cannot be `wounded`, carrying an until-healed tag no healing path reaches; and anything from play |
| Loremaster | the world's freeform notes (capped at `store.MaxWorldNotes`), the campaign name and brief, the canon already written, and the condition + trait slugs a rider may name. Runs FOUR passes over that one input — rules, factions, objectives, and the campaign's spine | the transcript, the cast, and anything from play — it reads an authored document, not a game in progress. Its closed vocabularies are in the GRAMMAR rather than only the prompt. Also the objectives the campaign already holds: that block is the canon already written, offered so a pass adds rather than restates, and a loremaster shown a list of somebody's errands starts writing the world around them — a restated objective is caught on the way out, by `Existing` |
| Premiser | the new-campaign form's two note boxes, labelled separately, and the narrative language | anything else — there is no campaign yet. It runs BEFORE any row exists, which is also why it queues under the empty campaign id rather than a real one |
| Composer | the author's freeform notes (capped at `store.MaxNotes`, and an import's own prose arrives as exactly that) and the name the editor already has | the current card — handed it, a model refines and echoes rather than files; the trait vocabulary, which is the reader's pass and not this one; and anything from play |
| Adversary | one threat's name and detail, the budgeted canon block, the player's NAME, and the WHOLE **trait** vocabulary — `rules.TraitSlugs()`, monsters' slugs and people's alike, since a warlord is `strong` and `notorious` as well as `well-guarded` | the condition vocabulary, the reader's rule — a permanent `wounded` on a monster could never be healed; the transcript, the cast, the roll, and how close the clock is. It reads an authored line about something that has not arrived yet and answers what that thing IS |
| Planner | the campaign brief, the budgeted canon block, **the spine's premise and the stretch the campaign is CURRENTLY in** (never the stretches after it — a planner shown them plans them, which is the spine being spent by an agent asked about one scene), the CLOSED scene's summary, where the next scene is (`agents.PlaceBlock`), the non-ephemeral cast as handles (`c1`) with each one's short-term goal, the player's open objectives as words, the nearest threat's **name and detail**, and the scene's PACE as an instruction about pressure | the TRANSCRIPT — it has the summary, which is the historian's rule; **how full any clock is**, the chronicler's withholding for a sharper reason (a planner shown a clock plans the arrival, and when something lands is `windThreat`'s and `setNextPace`'s to decide); any NPC's card, secrets or voice; the roll; and the register directive, since it writes no prose |
| Tick | one entity's goals and description, plus what was already tried | the player: `tickTargets` filters `kind='npc'`, pinned by a test |
| Router | the player's line and the names present | everything else; it answers one word |
| Director | the allowed moves with their glosses — narrowed by the register in Go, and it is never told what the register IS, `openingPaceRule`'s rule exactly, since the grammar already enforces it — who is present, what they want, the roll's band and readout, the last few beats, — only when `mayVoice` allowed it — the question of **who answers out loud**, and **the scene's intent plus its open steps as handles** (`s1`), rendered LAST with their rule under the list | the moves Go did not allow — they are absent from both the prompt and the grammar, as is the speaker field itself when nobody may answer and the STEP field when the scene has no plan; a step whose actor is not present, which `stepHandles` leaves out for the reason the router's list and the referee's are narrowed; and the transcript beyond a few turns: it chooses a beat, it does not write one |
| Wayfinder | the player's NAME, the room the beat started in, the beat itself, the line the player typed, and the places either of them NAMES — at most four, offered as handles (`p1`) with a trimmed description each | every other place on the map: a destination neither text mentions is unemittable rather than merely unlikely. Also the transcript, the cast, the roll and the objectives — it reads one finished paragraph and answers one question about it |

Three of those rows are load-bearing rather than tidy: the Narrator's withholdings, the skill
check's, and the reader's. Each is a case where handing over the extra information does not
fail — it produces prose or dice that are quietly wrong several turns later.
