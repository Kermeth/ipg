# IPG morning report · 21 December 2026

**I recommend keeping direct roleplay and reviewing the deterministic fixes.**
The strongest result was preventing an NPC from being handed someone else's
secret. Giving Gemma a separate reasoning pass bought only one extra complete
answer over a one-call evidence prompt. It still contradicted correct
preparation in the story.

The local review branch is `feature/agent-architecture`. The last code
commit is `19cb42d`. Both `main` and the local reference to `origin/main`
remain at `1303df1`. There was no merge into main, push, paid API call,
personal campaign access or new executable. The candidate runs the existing
writer with its normal dialogue budget. The experimental prompts live on
separate test branches.

## What changed

| Area | Source branch and commit | Evidence |
|---|---|---|
| Direct address | `feature/agent-coordination-fixes` · `fb39f24` | An explicitly addressed character arrives in time to hear the question. Invalid targets leave no stray player line. Earlier private dialogue stays hidden. |
| Tracker backlog | Same branch · `bcaec49` | The oldest unread story lines go first. Tests cover a 411-line backlog with an index gap, interruption during HTTP, a failed second batch, retry and travel. |
| Character perspective | `feature/knowledge-scope` · `e834bf2` | Another NPC's writer loses access to private inventory, mood, opinion, journal notes and unheard rumours through these fields. Mixed-event character changes require witnessing every cause. |
| Manual corrections | `feature/scene-state` · `3a7d69f` | Undo, regeneration and delayed tracking preserve hand corrections. Future story turns can still change them. |
| Personal goals | `feature/character-intentions` · `cfc47fc` | A saved goal reaches its owner on a name-only card or when the anchor is disabled and the description is enabled. Scene changes, edits, deletion and privacy are covered. |
| Shared memory | `feature/extraction-knowledge` · `0260547` | The two earlier lines used to interpret a new window could expose a password to the extractor after a new arrival, a scene change or a whisper. The fix blocked all three and kept all three shared controls. This tests inputs. |
| Long runs of dice rolls | `feature/background-windows` · `fb97ca7` | A 64-row read with too little story could stall forever. The extractor now looks one row ahead, saves any story in the prefix and skips an empty prefix without calling the model. |
| Clock | `feature/clock-corrections` · `9f3e689` | In failing tests a 20:15 correction became 20:10 during regeneration or 20:32 after a delayed pass. Both stay at 20:15 now, including a change during inference. Quick jumps still add time. |

The combined branch includes the changes already. For review, compare
`git diff main..feature/agent-architecture`. The separate source branches
share commits with it, so applying them on top would duplicate work.

### Storage and compatibility

**Review migrations 034 and 035 before opening an existing campaign in a
build of this branch.** The first adds `edited_from` to character state and
threads. The second adds `clock_set_from` to worlds. The boundaries use
message counters and store no new story text. Current and old-format
synthetic archive round-trips passed. There is no way to recover lines
skipped by earlier builds or reconstruct the dates of old manual edits.
The inventory counts as one field, each thread as one entry. A correction
applies through the then-current transcript, including a rewrite at the
same index.

## How the agents cooperate

One application-wide queue serves the local model. On a normal turn the
app records the player line and any explicit arrival together. Eligible
lore characters can be drafted before the reply. A direct addressee skips
automatic speaker selection. Otherwise the app can ask the model to pick a
speaker. The writer receives a view built for that actor, then the app
handles any requested roll and its consequences. There is no new inline
verifier, separate resident model, global event ledger or campaign fork.

Idle work yields to the next foreground turn. Depending on settings,
a run has up to five minutes for two tracker batches of eight story
lines, map growth, up to three memory windows, a summary, character
development, off-screen events, lore and embeddings. Scene changes and
corrections can shorten batches. The manual tracker action takes one
batch. Completed work is retained on interruption. A failed batch waits
for a future run. Other eligible stages can still progress, so a failed
tracker can leave the extractor with incomplete information about who
stood where. Historical batches cannot move today's cast.

## What Gemma actually did

The comparisons used synthetic temporary campaigns and Gemma 4 Vain
26B A4B Q4_K_M through loopback KoboldCpp. The three experiments below
account for **198 story replies and 42 factual preparation calls**.
Tracker smoke tests are separate.

### Knowledge boundaries

In a 24-reply comparison, the same secret was in the player's state and an
older scene. Only Mira's attendance changed within each pair. The two
channels were a ferry password in a journal note and a glass salamander
inside a sealed satchel. Three requested seeds were shared across arms.

| Result | Main code control | Filtered |
|---|---:|---:|
| Secret named when Mira missed the scene | 4/6 | 0/6 |
| Right fact named when she witnessed it | 4/6 | 4/6 |
| Mean reply words, including actions | 290 | 298 |
| Mean words inside double quotes | 91 | 99 |

This is evidence for closing specific input leaks. In all three filtered
satchel absences Mira invented a different encounter. She could also
ignore a witnessed fact. The small sample cannot establish a general
success rate. See [the visibility matrix and probe](docs/design/knowledge-scope.md).

There is no public visibility flag for equipment or witness list on a
journal edit. Other NPCs therefore lose indirect access to some visible
items and known hooks too. They can learn them from dialogue and
witnessed events. Narration has broader context. Author-written lore,
world descriptions and cards can still contain spoilers.

### Scene reminder

On `feature/scene-state-evaluation` at `4e4e796`, a read-only reminder
brought complete answers from 12/24 to 14/24. It improved five pairs and
worsened three. Accepting “by the door” without naming the old stool
ties the two at 15/24. Both already followed inventory swaps in all six
controlled cases. Both struggled after a synthetic scene change. The
test changed scenes without the real Travel action's journey message.
The evidence does not justify repeating tracker state on every turn.

### Reasoning with one local model

On `feature/reasoning-evaluation` at `e49fbe8`, each of 14 scenes ran
with three requested seeds under each condition. The base prompt digest
matched in all 42 triples. I read the cleaned dialogue and actions with
the condition labels hidden. Contradictions within a reply failed the
test even when it started with the right answer. Results depend on this
rubric and one reviewer's judgment.

| Per 42 replies | Direct | Repeat visible records | Same model prepares a brief |
|---|---:|---:|---:|
| Complete | 17 | 20 | 21 |
| Incomplete or ambiguous | 10 | 2 | 4 |
| Contradiction or invented answer | 15 | 20 | 17 |
| Mean seconds to finish | 22.42 | 21.53 | 26.14 |
| Mean words including actions | 300.5 | 289.2 | 296.2 |
| Mean quoted words | 125.5 | 120.0 | 117.6 |

All 126 replies had both dialogue and action. The brief gained four
answers and lost three against repeating the records. Direct produced
the fewest outright errors. Every skiff loan and crate layout answer
was clear. None of the dagger relays was complete. All nine debt replies
got the number seven and switched to English despite a Spanish question.
All nine unseen-satchel replies invented a prior encounter.

The most useful finding was the division between reading and writing.
The preparer correctly assigned the watch and compass in 3/3 cards.
Its writer still contradicted the exchange in 3/3 replies. The preparer
also correctly returned unknown for all six non-witness questions, yet
the writer invented a recollection or signal in five of those six.
In the opposite direction it returned unknown for every skiff loan and the
writer answered correctly anyway. Correct intermediate output does not
guarantee a consistent performance.

## Verification and limits

The combined Go suite, vet, strict recall and all 20 curated parser
replays passed. The focused set covering interruptions, backlog,
knowledge, clock and state edits passed eight consecutive runs. The 42
saved factual cards also replayed successfully on their experiment
branch. An earlier integrated live tracker run advanced time from 480
to 660 and left zero unread lines after the reply and regeneration in
131.57 seconds. The final clock and extraction guards have offline
coverage. Windows lacked a C compiler for the Go race detector, so
repeated tests cover selected interleavings only.

```powershell
go test ./internal/... -count=1 -timeout 4m
go vet ./internal/...
go test ./internal/app -run '^TestRecallEval$' -count=1 -args '-recall.strict'
go test ./internal/prompt -run '^TestReplay$' -count=1 -args '-replay.strict'
git show feature/scene-state-evaluation:docs/design/scene-state-evaluation.md
git show feature/reasoning-evaluation:docs/design/reasoning-evaluation.md
```

Local, ignored JSON lines in `.agent-lab/state.out` and
`.agent-lab/reasoning.out` contain synthetic stories and timings.
`.agent-lab/ratings.out` contains the 126 reasoning scores and short
reasons, keyed by scene, seed and condition. The experiments use
non-streaming calls with story cleanup. Elapsed time measures complete
responses. It cannot measure time to first displayed word. The same seed
does not guarantee identical generations.

The automatic approval service first hit its usage limit before
the scene comparison launched. It later ran through the same approval
path. A further usage limit interrupted the agent during the reasoning
comparison. The local process finished writing all samples. I verified
the saved rows and completed scoring after the interruption.

## Development priorities

1. **Review the deterministic changes first.** Test an imported copy of
   a synthetic campaign in the desktop UI before release, particularly
   correction, undo, travel and regeneration. The branch has backend
   coverage and no executable was built during this review.
2. **Check travel in the real flow.** The prepared test on
   `feature/travel-evaluation` (`f727284`) isolates the journey wording
   while holding the map and cast order fixed. It includes a carried
   object as a counterexample to assuming everything stayed behind.
3. **Test private goals before adding planning calls.** The probe on
   `feature/intentions-evaluation` (`c7acf95`) changes one speaker's
   goal in matched English and Spanish choices. The two follow-up
   probes passed their offline checks. Their live comparisons and the
   live extraction-boundary comparison were still unrun at the usage
   limit.
4. **Keep the full dialogue budget.** For future model comparisons,
   require improvement on item transfers, corrections, travel and
   admitting uncertainty. Score the final actions as well as the words.
   The current evidence gives little reason to pay for another model
   call on every turn.
