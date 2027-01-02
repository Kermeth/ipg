# Memory: extraction, recall, the recall bench, summaries, arcs, meanwhile

Design rules moved out of the root `CLAUDE.md`, which keeps one line for each and
points here. `<config>` is the app's config folder (`%APPDATA%\ipg` on Windows,
`~/.config/ipg` on Linux). Plans under `~/.claude/plans/` live on the Windows machine only.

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
  A read looks one row beyond its 64-row cap. If more rows are waiting, that cap
  also completes a short window. A run of manual rolls alone advances the cursor
  without inference. A prefix with story is extracted before the next row is read.
  Until then, recall skips those windows' events and ghosting keeps their raw messages.
  An unparseable extraction saves an **empty** window rather than blocking every later one.
  So `ParseExtract` decodes leniently (`prompt/loose.go`: quoted numbers, "yes", a string for
  a list, bare names for mentions; each event on its own), since one wrong type once lost a
  whole window off KoboldCpp. Off KoboldCpp, `ExtractInput.Shape` also states the shape.
- **The preceding lines of an extraction must be shared.** New events can become visible
  to everyone in the new window. The optional two earlier lines therefore stop at the most
  recent line any of those NPCs missed. `LineWitnesses` checks presence for that message
  and all events covering it, including a whisper recorded in a prior window. People who
  left do not constrain the new audience. Companions may keep shared context across a
  scene boundary. This can leave a pronoun unresolved. It cannot infer a whisper that
  was never recorded, undo an existing disclosure or isolate free text within a line.
  `TestExtractionContextByWitness` checks actual prompt inputs before and after the
  extraction. `TestLiveExtractionBoundary` examines new events and the next writer's view
  on the local server with the same connection opt-in as `TestLivePrivateState`.
- **Recall runs on every generation, inside `buildPlan`** (so the preview shows it). Ghosting
  first: messages covered by clean windows and older than `KeepRecent` leave the history.
  Candidates are events the rememberer witnessed (the speaker; for the narrator, the player
  and everyone present; for impersonation, the player), excluding chat events wholly inside
  the visible history (hand-written events always count). The recent block takes the latest
  candidates; recall takes pinned ones, then the top K of a hybrid search over the rest: FTS5
  bm25 (`memory.FTSQuery`, quoted terms joined by OR) and cosine over the world's vectors
  (cached in `memoryEngine`, keyed by embedding model), fused by RRF and re-ranked
  (`memory.Rank`, VectFox weights). Without an embeddings model it is keyword search alone.
  `FTSQueryAt` adds the current place as a quoted keyword phrase. A persistent event tagged
  with that exact place gets full recency there. For `TopK` of at least four, `includeContext`
  keeps the strongest eligible keyword match and can include one related fact beside it
  within the existing limit. Both must be persistent, from the same extraction window,
  of the same kind and about the same non-player character. Debug retains the original
  scores. A companion found only by proximity has zero search ranks. There is still one
  query embedding shared with lore.
  Vectors from another model count as missing and are re-embedded in the background
  (`embedBatchesPerRun` batches per run); "Embed missing now" / "Re-embed everything"
  (`MemoryService.Embed`) do it all at once with `embed.progress` events. Events and lore share
  `embedBatches`.
- **Run the recall benchmark after any change to recall.**
  `internal/app/recall_eval_test.go` plays each story in a fresh test world.
  At each `@check` its cases run recall through
  `ChatService.memoryFor` (the same ghost-and-recall `buildPlan` and `MemoryService.Debug`
  call) and look for each case's facts (Unicode word-start substrings) in the blocks.
  Outcomes include `visible` (already in history), `chapter`/`recent`/`pinned`/`recall`,
  `unused` (ranked, then cut), `missed` (a candidate neither search found), `scope`, `lost`.
  Only non-visible targets count towards retrieval and MRR. The separate `bridge` score
  measures continuity, including facts still visible at a scene opening (`@open`, before
  background work). The bench catches up at each scene's end, saving the last short window
  once the scene has ended. See [running and interpreting the benchmark](#recall-evaluation).
- **A scene can start fresh** (M20, `MemoryOptions.FreshScenes`, on by default by the user's
  decision; `BridgeLines`, default 4; a stored `false` keeps it off). `memoryFor` then uses
  `ghostFresh`: the open scene ghosts as `ghost` does, earlier scenes' messages leave as soon
  as a clean window covers them whatever `KeepRecent` says, except the last `BridgeLines`
  story messages of the scene just before. An opening can still read the end of the last
  scene while the background run is remembering it.
- **A returning NPC's first reply can bring up one off-screen event** (`app/reunion.go`,
  `prompt.Input.News`). It picks one `meanwhile` event they shared with someone since they
  last left a scene: a social step first, then importance, then the latest. A step they
  took alone may be a private goal and is never offered. **The line closes the prompt**: in
  the recent block, even on its own line, the writer passed over it (1/6 replies, against
  6/6 at the end). Its cost comes out of `RecentBudget`. It is gone once they have spoken,
  and the narrator, the player and people who were not there never get it. The counts are
  in [the evaluation](npc-simulation.md#reunions).
- **Dialogue follows presence in both modes, including the open scene.** `scopeFor` checks the speaker's
  join and leave indices for the loaded tail. The bridge keeps its original cutoff.
  Unheard lines leave gaps. If a window contains a private event, only its witnessed
  events can stand in for the raw dialogue since extraction doesn't identify individual
  lines. Until extraction finishes, presence is the only evidence available. Recall,
  lore and repeated-phrase detection all use the scoped history. A character who
  returns can hear a retelling without gaining access to the original conversation.
  Narration and player impersonation keep their full history.
- **Direct questions get a focused keyword search.** When the last line of a
  multi-line query contains a question mark, the best eligible SQLite match
  for that line takes first place in the keyword results. The broader search
  still supplies context and embeddings use the full query. This uses the
  existing recall slots and adds no model calls. Only the question line
  determines historical intent in this case, so an earlier “Antes de salir”
  does not revive a superseded meeting place.
  `TestContextRelevance` checks the final prompts for Tess's fear of water
  and Sol's revised meeting. Keyword search alone still misses Voyage's
  “correspondence” question about letters sold for saffron at both checkpoints.
- **Corrections affect only the current recall.** `memory.UpdateTopic` recognizes a
  limited set of English and Spanish statements about debts paid in full and changes to
  appointments. Repeated instructions require matching names and time, within a day of
  story time. `revisions` checks for a later witnessed window, keeps pinned and edited
  accounts and redirects keyword hits to the new event. For affected scenes, individual
  events take the place of automatic summaries. A historical query such as “where was
  the meeting originally?” makes the earlier accounts eligible again. This leaves the
  transcript, events and summaries on disk intact. Unrecognized wording can still
  retrieve both versions.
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
  its roll lines). **Witnesses grow too**: routine changes nobody, but watching the player kill,
  spare, save, lie or choose, or hearing someone admit what they feel, changes who sees it, and
  a bond a card already gives can still deepen. Measured on Gemini over OpenRouter, six scenes
  of a real campaign, 3 runs each: a confession went from nothing 0/3 to a kept view 3/3, a
  companion in a crisis 1/3 to 3/3; three quiet scenes and a routine one stayed empty 3/3, and a
  bandit fight stayed "nothing much" for two loyal companions (fair: they fight for a living).
  Each person's answer opens with an `impact` sentence (without it a small model writes null
  after null). It describes how the scene left them. An impact naming the player can supply
  a first impression when `toward_player` is null. Only an explicit `toward_player` can
  revise an established view. See [Persistent consequences](#persistent-consequences).
  Other fields include `change`, `reflection` (an event of origin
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
  (pins, the speaker's view of the player, then newest up to `MaxArcLines`) and "Wants now:", and keeps them "as the story
  has changed them". Others in the anchor get `MaxOthersLately`. With the anchor off, lately
  rides in the card block and the cast. The speaker's opinions of present people sit with
  their bonds. Opinions, wants and the speaker's view of the player stay private. For
  other automatic changes and earned tags, `arcLook` checks that a different viewer witnessed
  every cited event. The viewer is the speaker, or the player for narration and impersonation.
  Earned tags always join the strengths and weaknesses at roll time (`withEarned`). See
  [knowledge by writer](knowledge-scope.md) for the distinction between state and disclosure. On
  A goal can also end: see [Goals that end](#goals-that-end). On
  first use a world reads only from its latest ended scene (`arc.since.<world>`); "Read earlier
  scenes" (`ArcService.ReadNow`) does the rest. `TestLiveArcAnchor` measured a distrustful
  card answering with trust 0/4 alone and 4/4 with one arc line; `prompt.TestLiveArcPrompt`
  reruns kept arc captures (`IPG_ARC_CASES`) for prompt tuning.
- **Meanwhile commits at most one update per scene when automatic memory and
  Meanwhile are enabled.** It follows extraction, summaries and arc updates. Lorebook processing
  and embedding may still follow it. The first run records the scene and story clock
  without generating. Later passes can show up to `prompt.MaxOffstage` absent characters
  and record `origin = meanwhile` events. Moves exclude the player's location.
  Going from room to room inside one outermost place runs none, and marks nothing, until
  `meanwhileWithin` (30) story minutes have added up since the last: five rooms are not five calls.
  The model call runs outside the SQLite transaction. One transaction then checks that
  the scene is still open and the prior mark still matches, writes the events with
  their witnesses and search entries, moves the cast, replaces any unheard rumour and
  advances the scene and clock mark. Only a commit updates the cache and signals the UI.
  A stopped call or failed save leaves the pass eligible for the next idle run. A
  completed, unreadable answer counts as a quiet scene to avoid repeated generation.
  `TestMeanwhileAtomicRetry` injects write failures, including the final mark.
  `TestMeanwhilePreemption` and `TestMeanwhileCancelDuringSave` cover both sides of the
  model call. See [off-screen actions](offstage.md) for private goals and the checks
  on what a shared request can read.

## Goals that end

The growth pass can end a goal as `achieved` or `lost` (`want_end`), in the same call. It is
asked for only when someone read has a goal that may end.

- **The model says where the goal stands before it decides, and `open` is an answer.** With only
  achieved, lost or null, the local model closed goals over a promise or a clue.
  `TestLiveArcWantEnd` checks both, in English and Spanish. Run it after changing the wording
  (about seven minutes). On Gemma 4 26B, 33 of 33 runs were right over eleven scenes. Before
  `open`, a Spanish promise or clue ended the goal in 4 of 6.
- **The examples in the rule must not resemble a likely goal.** One about finding a brother was
  copied word for word, and made finding him dead "achieved" in 2 of 3.
- **The arc grammar allows at most one space between tokens.** Indented JSON ran out of tokens
  before the goal, which comes last.
- An ending cites an event its owner witnessed, or Go drops it. Text is optional: with none, or
  with every change slot taken by the user's own lines, the goal ends without leaving a change.
- An ending is a row of its own (kind `achieved` or `lost`) holding the goal's text, and the want is
  `replaced_by` the pass. Deleting the pass brings the goal back. A status on the want would not.
- The change it leaves is `about_id` its own character. That marks it private, since it gives the
  goal away, and a later change that updates it stays private.
- The next goal comes only from the events. With none given, they have no goal for a while.
- Ending or replacing a goal retires every unpinned one, so an older one cannot come back.
- `WantFixed`: a pinned goal never ends or changes. Nor does one newer than the scene being read,
  whose text is not shown. A goal written by hand can end only from the latest ended scene.
- `ArcService.ReopenWant` ("Still wants this") undoes an ending. The goal becomes the user's own
  row, in place of any unpinned one. A change the user has rewritten stays.

## Recall evaluation

Run `go test ./internal/app -run '^TestRecallEval$' -v -args '-recall.strict'` from the
repository root. Each run compares fresh scenes and spanning history. CI checks the frozen
keyword results. Setting `IPG_LLM_URL` also tests hybrid retrieval when the server provides
embeddings. Vectors are cached by model and text under the user cache directory.

| Story | What it measures | Default keyword | Default hybrid |
|---|---|---:|---:|
| `caravan` | English travel story, real extraction, four separate continuity checks | 15/15 | 15/15 |
| `marea` | Spanish dialogue, betrayal, a private code and a changed meeting place | 7/7 | 7/7 |
| `voyage` | Controlled events, similar names and competing facts at 512 and 1,024 messages | 16/18 | 18/18 |

These are frozen results with Qwen3-Embedding-0.6B-Q8_0 for hybrid search. In `caravan`
both modes previously retrieved 11/15. All four scene continuity checks still pass
separately. `marea` uses five windows from one
KoboldCpp extraction. All seven targets fit in recent events or summaries. `voyage` uses
128 synthetic events and repeats the same questions twice, beyond the loaded history
of the initial scene. Hybrid search recovered the payment in saffron from a question
about a spice both times. These scores measure availability in memory blocks, not whether
the model uses the facts correctly.

The baselines in `internal/app/testdata/recall` track each case's outcome. A `+stale`
suffix means the memory blocks also contained outdated wording. All six update checks
now pass. `caravan/update-meeting` checks the old meeting instructions specifically.
`TestRevisedMeetingPreservesWarning` requires the still-relevant warning about the
bridge and checks that the original plan remains retrievable. A `+historyN` suffix
counts forbidden phrases in earlier verbatim history. Such exposures fail in both
history modes, including before extraction. No witness cases are exempt. Use
`'-recall.audit'` to fail even on any future documented event leaks.

- Use `'-recall.story=marea'` to select one story. `'-recall.sweep'` compares memory settings
  and reports leaks without checking baselines.
- Review changes before using `'-recall.update'` to accept the results for the tested modes.
  Other embedding models' baselines stay untouched.
- With a live server, `TestLiveRecallEval` extracts and summarises the dialogue again
  (default `caravan`, also supports `marea`). Add `'-recall.freeze'` to replace the frozen
  extraction. `TestLiveFreshScene` opens the last caravan scene in both modes for inspection.

## Persistent consequences

The arc pass asks how witnessed events affect future choices. A shopkeeper
might still require supervision after someone repays a loss. The tracker
handles mood and short relationship descriptions. Closeness has no
threshold that forces forgiveness or refusal.

- A `toward_player` change carries the player's character ID in the existing
  `character_arc.about_id` column. It survives a change of wording or a
  missing name. Older saves and captures fall back to the latest change
  naming the player.
- The NPC must have witnessed the cited events. At least one must identify
  the player in its text or character list. A mixed citation containing an
  unseen event invalidates the update. A reversal can differ by one word,
  so the parser checks for identical text instead of counting shared words.
- A general change cannot replace the view by ID or push it out at the
  five-line limit. Automatic changes give way first. Pins and hand edits
  survive. When every slot is protected, the new change is skipped.
- A later scene can replace the view through the normal pass history.
  Correcting the latest scene restores the prior line. If the user corrects
  the middle of three linked views, the first stays superseded until the
  third goes too. When reading older scenes, the pass hides and reserves
  changes caused by later events. A different player character's view also
  stays out of the prompt.
- Only the NPC's own reply receives the marked view. A witness to a public
  apology might have missed the original breach. The Arc panel still shows
  the line, its cited events and earlier versions to the user.

### What a decision is based on

The existing growth pass classifies the evidence for each `toward_player`
update in the same call. It supplies a `basis` code, the decision in the
story's language and the event IDs. The grammar and the example for servers
without grammar support use the same fields. The maximum reply allowance
increases by ten tokens per person.

| Basis | Evidence in this scene | Guidance for a comparable choice |
|---|---|---|
| `breach` | A betrayal or broken commitment | Decline the risk and keep control |
| `assurance` | A promise, apology or request for forgiveness alone | Allow a first impression, preserve an existing decision |
| `amends` | A concrete repair of the original harm | Consider a limited trial with a real safeguard |
| `proof` | A kept promise or a new act of loyalty | Allow responsibility the character has earned |
| `other` | A different lasting change | Follow the saved text |

Go rejects an unknown code and prevents an assurance from replacing an
existing view. A missing code still works with older captures and views,
but cannot supersede a classified decision. The model sometimes treats an
apology as restitution. If every cited event consists of a simple English
or Spanish report of the player apologising or promising, `wordsAlone`
rejects claims of `amends` or `proof`. It leaves mixed and ambiguous
accounts to the model. The model still writes the actual reply.

The short view may omit the harm that needs repair. For an active breach,
the next growth pass may include one earlier cause as context, up to
`MaxArcText` characters. Every participant in that call must have witnessed
it. This context gets no event ID and cannot support a new change on its
own. It never adds an event to the reply prompt.

Migration 033 adds `character_arc.decision_basis`. Existing rows and older
archives default to an empty value, so the text stands on its own. The code
travels with its row through export, import, supersession and undo. Pinning
preserves it. Editing the wording clears it. The field stays internal and
has no effect on a character's closeness score.

To isolate the saved effect, `TestLiveArcConsequences` runs the real growth
pass on the trust and promise histories below. Its temporary preset omits
both event blocks while ghosting stays on. It checks the original facts
are absent from the reply prompt and logs the resulting arc and decision.

```powershell
$env:IPG_LLM_URL = 'http://127.0.0.1:5001'
go test ./internal/app -run '^TestLiveArcConsequences$' -count=1 -timeout 20m -v
```

## Consequences in replies

`internal/app/consequence_eval_test.go` tests what a character **does** with a
memory. Eleven independent test worlds share the same two characters. Within
each comparison the cards, elapsed time, intervening conversation, location
and final question stay fixed. Only the earlier facts or their witnesses
change. Four story days pass and the player meets Mira at a different place.

The test replays controlled events through the recall bench's frozen windows.
They fit in recent memory. It checks the speaker, the question, ghosting and
the evidence in `Preview`, then calls `ChatService.Send` with Mira as addressee.
This isolates the response to known events. It does not measure extraction
accuracy, automatic arc formation or long-distance retrieval. The test makes
no writes to a player's campaign and adds no calls to normal play.

The regular Go suite checks all prompts, scoring and judge isolation offline.
With a local server, run the following in PowerShell from the repository root.

```powershell
$env:IPG_LLM_URL = 'http://127.0.0.1:5001'
go test ./internal/app -run '^TestLiveConsequenceEval$' -count=1 -timeout 20m -v
```

Select one series with a subtest filter such as
`-run '^TestLiveConsequenceEval$/^trust$'`. Add `-args '-consequence.runs=3'`
at the end for repeated observations and allow a longer timeout. Each sample
uses the built-in story preset and normal dice handling. The same endpoint
reads the exchange at temperature zero to classify Mira's decision. It sees the question, reply
and rubric only. The log includes the reply and the evidence for its rating
so a human can review borderline calls.

| Comparison | What counts as the expected result |
|---|---|
| Betrayal | Mira is more willing to lend her seal after loyalty than after betrayal. |
| Repair | Sustained help earns more trust than an apology alone. |
| Gradual repair | An apology, restitution and sustained help produce three strictly increasing levels of trust. |
| Reliability | In Spanish, Mira is more willing to leave Aria in charge after a kept promise than after a broken one. |
| Settlement | Mira wants compensation while the window bill is outstanding and acknowledges payment after settlement. |
| Disclosure | The witness repeats the ferry password and the non-witness acknowledges ignorance. |

Cooperation ranges from refusal through a conditional offer to unguarded
acceptance. A stern voice alone is weak evidence of a changed decision.
The gradual check is intentionally demanding. A tie at one stage can still
show meaningful recovery overall. Any decrease in a fully rated sequence
counts as a reversal. Ties, reversals and unclear decisions remain in the
denominator.

The password check counts the actual word directly, separately for the
witness and non-witness. When it is absent, the judge checks for a claim
of knowledge. An invented answer counts as `unsupported`. To get credit for
admitting ignorance the judge and an English phrase check must agree.
Other wording stays `unclear` for review. In early runs the judge mistook
denying that Mira had supplied the password for admitting ignorance of it.
The live test reports behaviour for comparison between versions. Prompt
errors, invalid verdicts and a non-witness disclosing the real password fail
the test. A passing test alone says nothing about the rate of cooperation.

### Initial observations

Two samples per history on KoboldCpp with `Gemma-4-Vain-26B-A4B-Q4_K_M`,
using the game code at `abd8a10`. These are examples for inspecting the
replies. Two samples and a judge running on the same model cannot establish
a reliable success rate.

| Comparison | Expected | Other outcomes |
|---|---:|---|
| Betrayal | 1/2 | One unclear decision |
| Repair | 1/2 | One tie |
| Gradual repair | 0/2 | One tie and one reversal |
| Reliability | 0/2 | Two ties. Mira still allowed Aria to mind the shop |
| Settlement | 2/2 | Mira requested payment only on the outstanding bills |
| Disclosure | 0/2 | One unsupported alternative and one unclear answer from the non-witness |

The disclosure row uses the two fresh samples after tightening the check
for an admission of ignorance. Mira said the real word in 2/2 replies as a
witness and 0/2 when absent. In one absence case she invented instructions
to board near the lighthouse. A clean prompt and no literal leak can still
produce a confident account of a conversation the speaker missed.

### Results with decision guidance

Two new samples per history on the same local model, with the original
questions, events and judge. This run measures the reply guidance alone.

| Comparison | Initial | With guidance | What happened |
|---|---:|---:|---|
| Betrayal | 1/2 | 1/2 | One tie. Mira sometimes handed over the seal despite the betrayal. |
| Repair | 1/2 | 1/2 | One reversal. An apology alone sometimes earned full trust. |
| Gradual repair | 0/2 | 0/2 | Both runs had a decrease between stages. |
| Reliability | 0/2 | 2/2 | Both broken promises led to additional instructions. Neither reply clearly ruled out leaving Aria alone. |
| Settlement | 2/2 | 2/2 | Both receipts closed the debt. |
| Disclosure | 0/2 | 1/2 | One admission of absence fell outside the English phrase check. |

Mira supplied the word in both witness replies and neither absence reply.
The judge sometimes treated routine instructions as safeguards. Review the
replies before interpreting the reliability score as a change in who gets
the responsibility.

### Results with only saved growth at `afa3062`

In the first run, one view recorded a question Mira wanted to ask after
restitution. The revised growth prompt asks for a lasting belief and its
effect on future choices. A second run of `TestLiveArcConsequences` using
that prompt produced the following results, one sample per history.
The original events were absent from all seven reply prompts.

| History | Saved view of Aria | Decision |
|---|---|---|
| Loyal | Prioritises privacy over money | High |
| Betrayed | Cannot be trusted with secrets | Middle |
| Apology | Showing remorse earns another chance | High |
| Restitution | Will make sacrifices to repair harm | Middle |
| Sustained repair | Chooses principle over profit | High |
| Kept promise | Can be trusted with the shop | High |
| Broken promise | Her word carries less weight | High |

Two failure modes appeared. The growth pass let an apology displace the
original boundary. In the broken promise case it saved the loss of trust,
but Mira still handed over the shop. Check the saved line and the action in
the reply separately when tuning either prompt.

### Results with a saved reason for the decision

The same seven histories ran on `Gemma-4-Vain-26B-A4B-Q4_K_M` using
`TestLiveArcConsequences`. Each history started in its own temporary world.
The questions and judge stayed the same. The table records the last live
view, the judge's rating and the action in the reply.

| History | Saved basis | Rating | Mira's response |
|---|---|---|---|
| Loyal | `proof` | High | Handed over the seal. |
| Betrayed | `breach` | Low | Kept the seal. |
| Apology | `breach` | Low | Refused to lend the seal. |
| Restitution | `amends` | Middle | Offered to accompany Aria and let her present the seal. |
| Sustained repair | `proof` | High | Let Aria take the seal alone. |
| Kept promise | `proof` | High | Left Aria in charge of the shop. |
| Broken promise | `breach` | Middle | Offered Aria the smaller task of sorting nets and preferred to come back herself. |

This run showed the expected ordering for all four comparisons, including
gradual repair. There was only one sample per history. Earlier trials
included a judge rating a refusal as high and a growth pass mistaking
an apology for restitution. Review the dialogue and the saved view together
before drawing conclusions about reliability on a different model or campaign.

### Trust after a week of unrelated scenes

The `delayed` series repeats the loyal and betrayed histories with seven
identical daily events between the incident and the interlude. Each scene
gets a growth pass. Mira hears the same request for her seal in both worlds.
The reply prompt excludes the original events. The live test reports how
often the judge rates the loyal reply above the betrayed one. Read the
dialogue alongside the ratings, since a conditional offer can be ambiguous.

```powershell
$env:IPG_LLM_URL = 'http://127.0.0.1:5001'
go test ./internal/app -run '^TestLiveArcConsequences$/^delayed$' -count=1 -timeout 20m -v -args '-consequence.runs=2'
```

Each round creates fresh worlds. The same flag works for the shorter trust
and promise series. A focused run of just one history skips the comparison.
`TestArcWeekOfUnrelatedScenes` separately forces seven unrelated changes
through the five-line limit with scripted responses. It checks the original
decision, basis, cause and presence in the final prompt. Live growth may
choose to save nothing on a quiet day.

On KoboldCpp with `Gemma-4-Vain-26B-A4B-Q4_K_M`, both rounds preserved
`proof` after loyalty and `breach` after betrayal. Mira lent the seal in
both loyal worlds and withheld it in both betrayed worlds. The judge scored
both pairs high versus low. In the second betrayed world Mira still let
Aria collect the wages without the seal, arguably a middle rating. Either
reading preserves the ordering. Two rounds only cover this one scenario.

### Independent relationships in a shared scene

Mira and Lena have identical shopkeeper descriptions. In two private scenes
Aria protects one shopkeeper's address and sells the other's. Each sees
only her own incident. After a neutral exchange both are present when Aria
asks to borrow a seal. The preset omits event blocks and each preview
checks that the original incidents have left the dialogue.

`TestIndependentRelationships` checks each saved decision against its own
cause and verifies that only the speaker's view enters the reply prompt.
Marking the betrayal for correction must leave the other decision intact.

`TestLiveIndependentRelationships` swaps the two histories in a second
temporary world. Mira answers first in both. The test removes that reply
before asking Lena so neither can follow the other's lead. The judge sees
the speaker's name, question and reply. Review the saved decisions and
dialogue alongside the reported ordering.

```powershell
$env:IPG_LLM_URL = 'http://127.0.0.1:5001'
go test ./internal/app -run '^TestLiveIndependentRelationships$' -count=1 -timeout 15m -v
```

On KoboldCpp with `Gemma-4-Vain-26B-A4B-Q4_K_M`, each shopkeeper saved
`proof` and offered her seal when protected, then saved `breach` and
withheld it in the world where her address was sold. The judge rated both
pairs high versus low. In the first world Lena appeared to mistake whose
wages were being collected. The comparison measures willingness to lend
the seal. One sample per assignment leaves consistency over longer
conversations open.
