# Evaluating characters off-screen

What was measured while building [off-screen actions](offstage.md) and the
[reunion line](memory.md), and what was decided from it. The rules themselves are in
those files; this one keeps the counts behind them. All results date from
21 to 23 December 2026.

Every live run used synthetic worlds in temporary databases, with Gemma 4 Vain 26B A4B
Q4_K_M under KoboldCpp. The samples are small, on one model, and were read by one person who
knew which prompt wrote each answer. They support the decisions here, not general claims
about long campaigns.

## Private goals

45 calls over five scenarios, each with two opposing goals and a neutral control, at 16k
context.

- In 12/12 object choices the character acted on the requested item, and in 12/12
  same-object choices the effect matched the goal's direction. All 15 neutral controls were
  quiet, though their prompt also differs in instructions and output allowance.
- When a contract needed the player's decision, 4/6 goal requests stayed quiet and two
  invented extra paperwork. None signed or rejected it for the player.
- With repeated actions, an earlier trial drifted from a lantern to an unrelated basket.
  This led to the rule of one step per goal until there is new evidence. Two runs of six
  transitions then stayed bounded, though ordinary rumours still repeated.

## Social follow-ups

One serious incident between two absent people, followed up by a focused prompt. The
comparison is with the ordinary off-screen prompt on the same histories.

### First prompt: rejected

12 samples each, two cases (`workshop` in English, `mercado` in Spanish).

| | Focused | Ordinary |
|---|---|---|
| Wrote a new interaction | 0/12 | 3/12 |
| Retold the incident | 12/12 | 9/12 |
| Mean latency | 7.2 s | 8.5 s |

The parser caught only exact repeats, so these would have been stored as duplicate memories.

### Redraft: no more retelling, weak direction

The prompt now says the incident is over and asks for one later, different action. The parser
drops a follow-up that `SimilarThread` matches to its incident; two curated replays cover it.
24 samples each.

| | Focused | Ordinary |
|---|---|---|
| Wrote a new interaction | 24/24 | 6/24 |
| Retold the incident | 0/24 | 18/24 |
| Good history: warm or trusting | 12/12 | 12/12, but retold |
| Breach: clearly cautious | 4/12 | 12/12, half of it replayed |
| Mean latency | 6.7 s | 9.3 s |

The guard never fired in these runs, so the prompt made the difference.

### Judging the incident first: failed its bar

Go alternated who acts, and the answer judged `trust` and `cause` before the event. 36
samples with unused seeds and a new case, `lighthouse`; the bar was set beforehand.

| | Bar | Result |
|---|---|---|
| Breach: fits the incident | at least 15/18 | at most 15/18, two of them borderline |
| Breach: opposite direction | 0 | **3/18, fails** |
| Good history: fits | at least 15/18 | 17/18 |
| Retold the incident | at most 1/36 | 0/36 |

With the wronged person acting, breach answers fitted 9/9. All three failures had the person
at fault acting as if trust had grown.

### Only the person not at fault acts: switched on

The grammar and the parser now enforce who acts. 36 samples with unused seeds and two new
cases, `taberna` and `caravan`. The bar was 90% on each count.

| | Old cases (12) | `taberna` (12) | `caravan` (12) | All |
|---|---|---|---|---|
| Wrote an event | 12 | 12 | 12 | 36/36 |
| Named the right cause | 12 | 12 | 6 | **30/36, fails** |
| Judged trust correctly | 12 | 12 | 9 | 33/36 |
| The right person acted | 12 | 12 | 6 | **30/36, fails** |

Read by hand, 14/18 breach answers and 15/18 good ones fit the incident, and none retells it.
All six wrong causes come from the good `caravan` history, where Nadia rescues Colm after he
falls behind: the model blames Colm, and three times Nadia then turns cold on him.

**Decision: on, at the user's request, although it missed the bar.** `TestLiveSocialCampaign`
also passed: one real pass stored one follow-up, which on an immediate reunion reached both
witnesses' prompts and not a bystander's.

### Scheduling

- With a private goal waiting, transitions run goal, ordinary, social, ordinary, so an
  incident can wait up to three of them.
- An empty answer leaves the incident open, and it is offered again on the next social
  transition. Age never closes an incident: one followed by 30 newer ordinary events was
  still chosen.

## Reunions

Does somebody mention what happened while the player was away? With a plain greeting, an old
off-screen event left the character's prompt once 15 to 19 newer ones filled the recent
block. A direct question still found it behind 60.

Keeping the event in the prompt was not enough. First replies to a greeting, two events and
three seeds per version, with a bar of 4/6:

| Version | Replies that reflect the event |
|---|---|
| Top of the recent list, near-identical later events | 0/6 |
| No event, varied later events | 0/6 |
| In the list, varied later events | 0/6 |
| On its own line, "theirs to mention or to keep" | 1/6 |

The last version closes the prompt with the event, for the first reply only and only for
shared events. It ran on two new events, unused seeds and fuller cards:

| Version | Replies that reflect the event |
|---|---|
| No event | 0/6 |
| Closing line | **6/6, passes** |

All six keep who did what to whom, with small invented details. The cards changed together
with the position, so the gain is not all due to the position. The greeting asked how she had
been; greetings that do not ask are untested.

**Decision: the closing line is used.**

## Still open

- Stop a mishap from counting as the cause of an incident. The five social cases and the
  seeds up to start 11 are used, so a new round needs new ones.
- Consider a limit on retries or age for incidents that keep getting empty answers.
- Ordinary rumours repeat.
- How well the model follows the ordinary prompt's wording for people who are apart has not
  been measured live.

## Reproduce

The offline checks and the private-goal tests are in [offstage.md](offstage.md#verification).
The social comparison and campaign tests need KoboldCpp on the loopback address:

```powershell
$env:IPG_LLM_URL = 'http://127.0.0.1:5001'
go test ./internal/app -run '^TestLiveSocialCampaign$' -count=1 -v
go test ./internal/app -run '^TestLiveOffstageSocial$' -count=1 -v -timeout 20m -args '-offstage.runs=3'
$env:IPG_LLM_URL = ''
```

`-offstage.start` picks the first seed, so a new round can use ones not seen before.
