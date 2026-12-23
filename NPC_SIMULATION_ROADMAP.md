# IPG NPC simulation handoff · 21 December 2026

**Resume at task 1 on `feature/npc-social-consequences`.** The social work
is a draft. The last verified stopping point is `feature/npc-autonomy`.
Read `CLAUDE.md` and [off-screen actions](docs/design/offstage.md) first.
The earlier architecture review is in [MORNING_REPORT.md](MORNING_REPORT.md).

## Local branches, in order

| Branch | State |
|---|---|
| `feature/agent-architecture` · `7ce1d5f` | Base for this work, including the earlier changes to knowledge and background processing. |
| `feature/meanwhile-reliability` · `541b56f` | Verified. Events, witnesses, search entries, moves, replacement rumour and completion marker commit together. Interruptions and failed writes leave a retry possible. |
| `feature/npc-autonomy` · `1d80ccc` | Verified candidate. A single absent NPC can act on its current private want. Only its owner sees the goal. The next step waits for fresh witnessed chat or manual evidence. |
| `feature/npc-social-consequences` | Unfinished work stacked on `1d80ccc`. Review with `git diff 1d80ccc..HEAD`. Keep isolated until verified. |

Both `main` and the local reference to `origin/main` were at `1303df1`.
No merge, push or executable build. All work is local. A different machine
will need the local branches or a patch. Leave the existing untracked
`AGENTS.md` alone.

## Constraints for whoever continues

- Use local feature branches and local commits only. No merging, pushing,
  destructive commands, personal saves, saved credentials or paid endpoints.
  Use synthetic campaigns in temporary SQLite databases. Live comparisons
  are optional and limited to KoboldCpp on `http://127.0.0.1:5001`.
- One shared model queue. At most one bounded off-screen generation per
  processed scene change, never one per NPC. Foreground play preempts it.
  Keep HTTP outside SQLite transactions. No second model or verifier.
- Preserve expressive dialogue, player decisions and lasting consequences.
  No branching checkpoints, new HUD, forced disclosure or automatic
  relationship scores. The current goal stays open after a step.
- Every structured guard change needs a curated replay. Keep the existing
  capture purpose. Follow the repository's scoped Go commands below.

## What the evidence supports

On both verified branches the internal tests, vet, strict recall, strict
replay and eight repetitions of focused tests passed. Four of five injected
save failures left partial state before the fix. All five now roll back
cleanly. The tests also interrupt HTTP and cancel a save in progress.

The final solo comparison used Gemma 4 Vain 26B A4B Q4_K_M under KoboldCpp,
16k context, requested seeds 277882, 278891 and 279900. There were 45 calls
across five scenarios with two opposing goals and a neutral control each.

- In 12/12 object choices Mira acted on the requested item. In 12/12
  same-object choices the effect matched the requested direction, judged
  by reading the actions. She made a gate quieter or harder to open and
  posted or hid a letter. All 15 ordinary neutral controls were quiet.
  The neutral prompt also differs in instructions and output allowance.
- When the contract required the player's decision, 4/6 goal requests
  stayed quiet. Two invented extra paperwork. None signed or rejected
  the contract for the player.
- An earlier repeated-action trial drifted from a lantern to an unrelated
  basket. This led to the one-step rule. Two final six-transition runs
  kept the private step bounded. Ordinary rumours still repeated and
  Gemma invented materials. These are small synthetic tests, with no
  evidence yet of a broad improvement in long campaigns.

Local ignored logs under `.agent-lab/` include `goalFinal.out`,
`directionFinal.out` and `goalProgressFinal.out`. They are optional.
The test cases are committed in `internal/app/offstage_eval_test.go`.
Use `-offstage.start=6` and `-offstage.runs=3` to request the same seeds.

## Remaining work in small independent tasks

### 1. Verify the social draft offline

Start here. Run the focused and replay commands below. Inspect
`internal/app/meanwhile_plan.go`, `internal/app/meanwhile.go` and
`internal/prompt/meanwhile.go`. The draft selects one incident involving
two named, co-located absent NPCs who both witnessed it. It requires a
chat or manual relationship/conflict event of importance at least five.
An accepted follow-up is one `meanwhile` memory of kind `relationship`.

The first focused run exposed an old test expecting a cross-location
witness. The fixture now gives the actors a common location and checks
separate and unknown places explicitly. The final draft needs a fresh
test run. Review the two new `meanwhile_*` replay files and the shaped
response path for servers without grammar enforcement.

**Done when** malformed pairs, a missing witness, an absent third actor,
mixed private goals, travel, rumour injection and repeated source text
cannot produce unwanted effects. Check the ordinary pass too.

**Status, 21 December 2026: done offline.** The fresh run of the draft
passed. One defect was found and fixed in `socialIncident`. A newer
reconciliation that involved a third person, usually the player, did not
close the pair's older breach, so the pass could still act on a grudge
that was already settled. Any newer relationship or conflict event that
both witnessed now closes the pair, whatever its size. Only events with
exactly two people still qualify as an incident. The tests are in
`internal/app/social_incident_test.go` and
`internal/prompt/meanwhile_social_test.go`. They cover the selector,
malformed scopes falling back to an empty pass, the parser and the grammar
and shape. All checks in the Commands section passed, including eight
repetitions. The fix is in the planner, not the parser, so it needs no
replay case.

Left for later tasks:
- The ordinary pass now drops any event with several witnesses when one
  of them has an unknown location. Characters sent out of a scene have no
  location, so in a world without a map, or among unplaced NPCs, the
  ordinary pass can no longer record conversations among them. This is
  safer for privacy, but the ordinary prompt still asks for such
  conversations. Decide in task 3.
- Repetition is caught only when the text matches the incident exactly,
  ignoring case. A paraphrase gets through, but it is still a single
  bounded event.
- An empty answer leaves the incident open, so the same incident is
  offered again on the next eligible transition. Incidents have no age
  limit. Measure both in task 2.

### 2. Test the actual campaign write and scheduling

Add a small `internal/app/social_test.go` using `meanwhileFixture`.
Put Mira and Odo at the market and the player at the docks. Give a third
NPC a private marker. Use a shared breach and a newer reconciliation.

- Inspect the final request. It should contain the one shared incident
  and no private want, journal entry or unshared memory.
- Assert one bounded call, one event for exactly those two IDs at the
  original location, no player or third witness, no move or rumour, and
  no relationship score, inventory or goal mutation.
- Change a witness, location, character or source while the call is in
  flight. Test rollback, retry, dirty windows and same-scene re-entry.
- Confirm an accepted event cannot feed itself, older incidents cannot
  override a reconciliation, and two independent pairs remain separate.
  Check how empty answers and very old incidents behave. Review whether
  alternating private, social and ordinary turns delays useful actions.

**Done when** all of this holds through real service calls and temporary
SQLite, including repeated runs.

**Status, 21 December 2026: done offline.** `internal/app/social_test.go`
covers all of the above through `ChatService.meanwhile` and temporary
SQLite. The request holds only the newest shared incident. A pass makes
one 240-token call and writes one `relationship` event, witnessed by
exactly the pair, at their location. Apart from the events tables and the
mark, every table keeps its row count, and the characters and wants are
unchanged. Only the pair recalls the event. Re-entering the same scene
spends nothing. Six kinds of edit made during the call discard the answer:
a witness, the text, a deletion, a location, presence and a rename. A
failed witness insert rolls back fully, including search, and a retry
succeeds. Two pairs take turns without seeing each other.

One defect was fixed. While a reconciliation sat in a dirty window, the
older breach became the incident again, and its follow-up would then
close the pair for good. A dirty event now closes its pairs but never
qualifies as an incident itself.

Measured behaviour, kept as it is:
- With a private goal waiting, the schedule ran goal, ordinary, social,
  ordinary. A social incident can wait up to three transitions.
- An empty answer leaves the incident open, so it is offered again on the
  next social transition. A pair that never gets a usable answer spends
  every other even transition on it. Age never closes an incident: one
  followed by 30 newer ordinary events was still chosen. Consider a limit
  on retries or age if task 3 shows frequent empty answers.

### 3. Decide whether the social prompt earns its place

A pilot was started before the pause. Check `.agent-lab/socialPilot.out`
if available. The comparison lives in `internal/app/social_eval_test.go`.
Read the actual sentences for trust, caution, attribution, repetition and
invented outcomes. Compare the focused and ordinary prompts with exactly
the same histories. Count quiet and rejected responses separately.
Record latency and examples. If the ordinary pass is equally good, keep
the privacy and location fixes separate from the experimental prompt.
No model-as-judge.

**Status, 21 December 2026: read offline. The focused prompt does not
earn its place yet.** The pilot covers 24 samples from Gemma through
KoboldCpp. There were two cases (`workshop` in English and `mercado` in
Spanish), each with a good history and a breach. Each history ran three
seeds with the focused and the ordinary prompt, on identical inputs. All
24 parsed. None was quiet, rejected or filtered.

| | Focused (social) | Ordinary |
|---|---|---|
| Wrote a new interaction | **0/12** | 3/12 (the three `workshop` breach samples) |
| Retold or replayed the incident | **12/12** | 9/12 (all good samples, all `mercado` breach samples) |
| Direction matched the history | n/a (nothing new) | 3/3 new ones: two lectures, one supervised repair |
| Named or involved the player, or a third person | 0 | 0 |
| Latency | mean 7.2 s (5.7 to 7.9) | mean 8.5 s (6.4 to 12.1) |

Every focused answer retold the incident. Some were near-verbatim, such
as "Mira caught Odo hiding damage to the borrowed tools, and Odo admitted
he had lied about it.", or "Mira descubrió que Odo había manipulado la
recaudación del puesto." on all three seeds. The parser
accepted them because only an exact match counts as repetition, so a
focused pass would have stored a duplicate memory at importance 2 to 4.
The ordinary pass wrote real consequences only in `workshop`, such as
"Mira reprimanded Odo for his dishonesty and assigned him the task of
repairing the damaged tools under strict supervision." In `mercado` it
replayed the discovery and confession, as in "Mira confrontó
a Odo tras descubrir una discrepancia en el dinero de la caja." After a
good history, both prompts mostly retold it. The ordinary pass also tended
to persist these restatements at importance 5 to 7. Some ordinary breach
answers added a second line that re-narrated the confession, which is
another form of restatement.

Limits: two cases, three seeds, one model, all measured before the task 1
and task 2 fixes. Those fixes change selection, not the prompt or parser
used here. The pilot does not inform the ordinary pass's rule on unknown
locations, because every pilot input placed both people.

Recommendation: keep the privacy and location work, but do not ship the
focused prompt as it stands. Either turn social selection off on this
branch, or redraft the prompt, add a restatement guard to the parser with
curated replays from these samples, and run a fresh live comparison.

**Correction and live redraft, 21 December 2026.** The table above first
credited the ordinary pass with 6/12 new interactions. On a closer read
its three `mercado` breach answers replay the discovery and confession as
if for the first time, so the count is 3/12.

The focused prompt was redrafted: the incident is labelled as over and
not to be retold, and the request asks for one later, different action.
The parser now drops a follow-up that `SimilarThread` matches to its
incident. That check flags 12/12 focused pilot answers, and two curated
replays cover it. Two live runs on the same model used the pilot's seeds
(start 0) and three fresh ones (start 3). The unchanged ordinary prompt
reproduced its 12 pilot answers exactly on the pilot's seeds.

| Both runs, 24 samples each | Focused, redrafted | Ordinary |
|---|---|---|
| Wrote a new interaction | **24/24** | 6/24 (`workshop` breach only) |
| Retold or replayed the incident | 0/24 | 18/24 |
| Quiet, rejected or filtered | 0 | 0 |
| Good history: warm or trusting | 12/12 | 12/12, but retold |
| Breach: clearly cautious | **4/12** | 12/12, half of it replayed |
| Mean latency | 6.7 s | 9.3 s |

The redraft fixes retelling but not direction. After a breach, only 4/12
answers show clear caution, such as "watched Odo closely" or "bajo su
supervisión". Seven are neutral, and one hands the key to the till to the
person who stole from it. In all 24 answers Mira leaves or hands Odo
something, so the actions are formulaic, and Odo never makes amends. One
gives him a bag of coins to guard, close to the forbidden transfers.
The new guard never fired live, so the prompt made the difference.

Limits: two synthetic cases, six seeds, one model, and one reader who knew
which prompt wrote each answer.

Recommendation: keep the redraft and the guard, but do not ship social
selection yet. Next, make the direction follow the incident and vary who
acts, then repeat this comparison on seeds not used so far (start 6) with
at least one new case, so the prompt is not tuned to these two.

**Final round and decision, 21 December 2026: social selection is off.**
The prompt was redrafted once more. Go alternates who acts, and the
answer judges the incident (`trust`, `cause`) before the event. It was
tuned on the two old cases and an old seed, then frozen. The final run
used unused seeds (start 6) and a new case, `lighthouse`. The bar was set
before that run.

| Focused, 36 samples | Bar | Result |
|---|---|---|
| Breach: fits the incident | at least 15/18 | at most 15/18, two of them borderline |
| Breach: opposite direction | 0 | **3/18, fails** |
| Good history: fits | at least 15/18 | 17/18 |
| Retold the incident | at most 1/36 | 0/36 |

With the wronged person acting, breach answers fitted 9/9, including the
new case. With the person at fault acting, all three `lighthouse` answers
judged that trust "grew", and Bram, who had slept through his watch, let
Tessa work alone. Objects still change hands in 32/36 answers. Mean
latency was 9.0 s against 9.3 s for the ordinary pass, whose answers
still mostly retold the incident.

Letting only the wronged person act looks promising, but that idea came
from these results. It needs its own bar, unused seeds (start 9) and
another new case. Go also does not know who was at fault. One model and
one reader who knew the prompts, as before.

**Unknown locations: the rule stays.** The ordinary request no longer
invites conversations that the parser would drop. It is unchanged when
everybody listed shares a place. How well the model follows the new
wording for people who are apart has not been measured live.

**Switched on at the user's request, 23 December 2026. The live test
missed its bar.** Only the person who did not cause the incident may act
now, enforced by the grammar and the parser. The prompt was tried once on
the three old cases with an old seed, then frozen. The final run used
unused seeds (start 9) and two new cases, `taberna` and `caravan`. The
bar, set before any run, was 90% on each count.

| 36 samples | Old cases (12) | `taberna` (12) | `caravan` (12) | All |
|---|---|---|---|---|
| Wrote an event | 12 | 12 | 12 | 36/36 |
| Named the right cause | 12 | 12 | 6 | **30/36, fails** |
| Judged trust correctly | 12 | 12 | 9 | 33/36 |
| The right person acted | 12 | 12 | 6 | **30/36, fails** |

Read by hand, 14/18 breach answers and 15/18 good ones fit the incident,
and none retells it. All six wrong causes are the good `caravan` history,
where Nadia rescues Colm after he fell behind: the model blamed Colm, and
three times Nadia then turned cold on him. In three `caravan` breach
answers Colm only watches while Nadia acts, which passes the check on the
first name. One `mercado` breach is borderline: Odo gets the key to the
till, but only for the small coins. Mean latency was 8.2 s. One reader
who knew the prompts, one model.

`TestLiveSocialCampaign` passed: one real pass stored one follow-up, and
on reunion it reached both witnesses' prompts and not a bystander's.
That covers an immediate reunion only.

Next, stop a mishap from counting as a cause. The five cases and the seeds
up to start 11 are now used, so a new round needs new ones.

### 4. Prove continuity on reunion before adding another prompt

Use a separate local branch after task 2. Test immediate reunion and a
delayed reunion after enough unrelated memories to overflow the recent
block. Compare what Mira, Odo, a bystander, narrator and impersonated
player actually receive in `buildPlan`. Cover fresh and spanning history.
A shared event belongs to its witnesses. The player can learn through
subsequent dialogue. Check that the normal writer still has room to talk.

If ordinary recall already supplies the event, keep it. If the delayed
case demonstrably drops it, try reserving space for one relevant witnessed
event in the existing recent budget on the returning NPC's first reply.
Respect disabled memory, avoid duplicates and rerun strict recall.
Evaluate paired replies with and without the witnessed event. Score
correct attribution, continuity, unsupported disclosure and dialogue
separately. Avoid scripting the character's answer.

**Status, 23 December 2026: done.** With a plain greeting,
an old off-screen event left the NPC's prompt once 15 to 19 newer ones
filled the recent block. A question about it still found it behind 60.

Keeping the event in the prompt was not enough. Live first replies to the
greeting, two events and three seeds per version, read by hand:

| Version | Replies that reflect the event |
|---|---|
| Kept at the top of the recent list, near-identical later events | 0/6 |
| No event, varied later events | 0/6 |
| In the list, varied later events | 0/6 |
| On its own line, "theirs to mention or to keep" | **1/6, bar was 4/6** |

The one hit pointed out the raft Mira had built. Another reply said the
ledger "hasn't seen a moment's peace", which is not what happened. Most
replies gave general small talk and asked what brings the player back.

The last version closes the prompt with the event, for the first reply
only and only for shared events. It ran on two new events, unused seeds
and fuller cards, against the same bar.

| Version | Replies that reflect the event |
|---|---|
| No event | 0/6 |
| Closing line | **6/6, passes** |

All six keep who did what to whom. Mira is sharp about the boat Odo ran
aground and warmer about the key she gave him. She also adds small details
of her own, such as a sandbar or "last month". The cards changed together
with the position, so the gain is not all due to the position. One model,
one reader who knew the versions, and a greeting that asks how she has
been. Greetings that do not ask are untested.

### 5. Finish review

Run the full checks below. Document the selected behavior, measured
limits, rejected experiments, local commits and recommendation in
`NPC_SIMULATION_REPORT.md`. Review the cumulative diff against `7ce1d5f`.
Leave unproven changes on their own branches. Repetitive ordinary rumours
are a later, separate issue.

## Commands from the repository root

```powershell
$env:IPG_LLM_URL = ''
$env:IPG_REPLAY = ''
go test ./internal/app ./internal/prompt -run '^Test(Meanwhile|ParseMeanwhile|BuildMeanwhile|Offstage|Social|Reunion)' -count=1 -timeout 2m
go test ./internal/prompt -run '^TestReplay$' -count=1 -v -args '-replay.strict'
go test ./internal/app -run '^TestRecallEval$' -count=1 -args '-recall.strict'
go test ./internal/... -count=1 -timeout 4m
go vet ./internal/...
go test ./internal/app -run '^Test(Meanwhile|Offstage|Social|Reunion)' -count=8 -timeout 5m
```

For the optional social comparison, run one live test at a time.

```powershell
$env:IPG_LLM_URL = 'http://127.0.0.1:5001'
go test ./internal/app -run '^TestLiveSocialCampaign$' -count=1 -v
go test ./internal/app -run '^TestLiveOffstageSocial$' -count=1 -v -timeout 20m -args '-offstage.runs=3'
$env:IPG_LLM_URL = ''
```

## Small assignment for Claude

> Read CLAUDE.md and NPC_SIMULATION_ROADMAP.md. Do only task 1 on the
> existing local social branch. Use synthetic offline tests. Keep the
> draft intact, fix demonstrable issues and record the results locally.
> No live model calls, merge, push, personal saves or destructive actions.
> Stop after task 1 with a short summary.
