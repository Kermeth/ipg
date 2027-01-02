# Off-screen actions

An idle update has one request to spend on a scene change. The first
scene only supplies a starting clock. [Memory](memory.md) describes the
transaction, interruption and retry rules. [Knowledge by writer](knowledge-scope.md)
describes which memories can reach later story prompts.

## Private goals

With automatic memory, Meanwhile, growth and wants enabled, an absent
character can use their current `ArcWant` to choose one action. The actor
must have a unique name, be outside the open scene, and have some elapsed
story time. A goal with no earlier story evidence is eligible too, so the
player can write one by hand.

- Selection rotates through eligible owners in cast order. The number of
  ended scenes counts even scenes with no messages and survives a restart.
  On the first transition and every other transition after it, a private
  request can take the ordinary update's place. The other transitions
  leave room for errands, moves and rumours.
- The model sees only the owner, their short description, their location
  if known, their goal and at most three clean memories they witnessed.
  As in a story prompt, the world description and card text are supplied
  by the author. The goal can refer to another character. That character
  cannot act in the answer.
- The single request allows 240 output tokens. A quiet answer is valid.
  Go can accept one event about the owner with just that witness,
  an importance of at most five and `persist=false`. No moves, rumours,
  inventory changes, relationship scores or completion of the goal.
  Only a played scene can end a goal ([memory](memory.md#goals-that-end)).
- The result is a normal memory with origin `meanwhile` and kind `action`.
  Further steps for this character wait for a later chat or manual event
  they witnessed. Another generated action, reflection or summary cannot
  renew this opportunity. This also means a revised want can wait until
  its owner has new evidence. The player can still edit the goal and memory.
- A player switch, moved actor, changed goal or altered source evidence
  during the request makes its result stale. The transaction treats a
  successful but superseded generation as a quiet scene. A failed
  transaction leaves the original mark in place for retry.

## Ordinary updates

Most recently involved characters still get priority, up to five. A
shared prompt can include a fact only when every possible reader witnessed
it. This includes the player if a rumour can be generated. Journal entries
stay out of NPC requests. Go checks the proposed rumour against open
threads after generation. A rumour-only prompt can still see those entries.

A consequence of this rule is that a large group may have very little
shared history. The model may write generic errands, repeat gossip or do
nothing. Rumours can still be false in the fiction. On reunion only a
witness gets the off-screen event as story evidence. Telling someone else
about it can form a new witnessed event. The Memory editor remains an
author's view of all events.

An event shared by several people is kept only when all of them are listed
at the same known place. A character sent out of a scene has no place, so
without a map nobody can share an off-screen event. The request follows
the same rule: it invites conversations only between people who are
together, and otherwise asks for events about one person each.

These checks limit information flow and app state. They cannot prove that
prose follows a goal, respects the duration or avoids an invented fact.
Named participants are easier to check than pronouns, aliases and implied
decisions. A private action remains a generated interpretation.

## Social follow-ups

An even transition can follow up one serious incident between two absent
people who both witnessed it and share a place. `socialFollowUps` in
`meanwhile_plan.go` turns this on or off for the whole app.

- Go picks the incident. A newer event between the two closes the older
  one, even while it waits for extraction.
- The model first names who caused the incident (`cause`) and what it did
  to their trust (`trust`), then writes one event.
- **Only the person who did not cause it may act.** The grammar makes the
  sentence open with their name. `ParseMeanwhile` checks it again and
  drops the event when the cause is missing. Asked to act, the person at
  fault behaved as if trust had grown.
- A follow-up that retells its incident is dropped. `trust` is not used.

The user switched it on, on 23 December 2026, although the live test
missed its bar. The model can still blame the wrong person when a kindness
begins with somebody's mishap, and then they are treated coldly for it.
The counts are in [the evaluation](npc-simulation.md#social-follow-ups).

## Verification

Run the offline checks from the repository root with `IPG_LLM_URL` unset.

```powershell
go test ./internal/app ./internal/prompt -run 'Test(Offstage|Meanwhile|ParseMeanwhile|BuildMeanwhile)' -count=1
go test ./internal/app -run '^TestRecallEval$' -count=1 -args '-recall.strict'
go test ./internal/prompt -run '^TestReplay$' -count=1 -args '-replay.strict'
```

Optional live tests accept only the loopback address below. They use
temporary SQLite worlds, a fresh connection with no credentials and a
single model. Each paired sample has a neutral request and two opposing
goals. The requested seeds start at 271828 and increase by 1009. Backend
results can still vary. Read the actual actions for direction, meaningful
progress and decisions made on behalf of the player. The object-name check
alone cannot establish any of these.

```powershell
$env:IPG_LLM_URL = 'http://127.0.0.1:5001'
go test ./internal/app -run '^TestLiveOffstageGoals$' -count=1 -timeout 20m -v -args '-offstage.runs=3'
go test ./internal/app -run '^TestLiveOffstageDirection$' -count=1 -timeout 20m -v -args '-offstage.start=3' '-offstage.runs=3'
go test ./internal/app -run '^TestLiveOffstageProgress$' -count=1 -timeout 20m -v
```
