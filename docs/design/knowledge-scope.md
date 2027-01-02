# What each writer can know

A reply has several sources of facts. Filtering dialogue and memory alone
left the player's journal, the contents of everyone's pockets and other
characters' private reactions in the same prompt. On the local model a
shopkeeper could deny overhearing a conversation and then give its exact
password.

## Story requests

`buildPlan` uses the actual writer. For impersonation this is the player,
even when the previous speaker's card supplies preset macros. The same
rules apply during preview, send, continuation and regeneration. The
pre-reply snapshot keeps structured thread references so the writer can
be chosen after the preview transaction ends.

| Source | NPC | Player impersonation | Narrator |
|---|---|---|---|
| Raw story | Presence windows, private-event cuts | Player transcript | Player transcript |
| Recalled events | Own witnesses | Player witnesses | Player and those present, with off-screen events limited to the player’s own witnesses |
| Current place, clothing, positions, visible cast | Shared | Shared | Shared |
| Inventory, mood, relation, closeness | Own | Own | Player and present cast |
| Open journal and notes | Omitted | Included | Included |
| Unheard story seed | Omitted | Omitted | Up to one |
| Changes and earned tags | Own or witnessed every cause | Player perspective | Player perspective |
| Personal views, opinions, wants, what an ended goal left | Own | Omitted | Omitted |

Author-written changes and tags without causes are shared. Automatic rows
without causes stay with their owner. A witnessed incident may explain a
change in another person, but their opinion of it is still their own.
The character's private view of the player also depends on the identity
of the current player. An accepted earned tag always counts in dice checks.
A private off-screen action belongs to its witnesses. Bringing them into a scene
does not hand the narrator their report. A spoken disclosure can become a new
witnessed fact. See [off-screen actions](offstage.md).
The state panel, tracker pass, scene suggestion tools and card editor keep
their own access rules. In particular a player-authored want can still
inspire a scene suggestion.

## Costs and limits

- Items have no visibility flag. Hiding another person's inventory can
  also hide equipment in plain sight. Dialogue, witnessed events and
  clothing still provide evidence. A public equipment field would need
  its own visibility and lifecycle rules.
- Threads and edits have no witnesses. NPCs can still learn the underlying
  news from someone in the story. Copying an entire note would also copy
  anything learned after the last conversation.
- World, place, lore, card text, static bonds and preset instructions are
  author-supplied context. They can contain spoilers. Absent cast reminders
  name people known to the player without giving their location. There is
  no attempt to infer private clauses inside free text.
- The narrator can draw on the present cast's memories. Background passes
  can interpret events incorrectly or combine information from several
  people. A cited event ID constrains attribution but cannot prove what a
  generated sentence means. Once a secret is said aloud, subsequent
  witnesses can remember it.
- Omission protects the input. A writer can still invent a plausible answer
  or fail to use a real memory. The app adds no inference step here.

## Checks

`TestStoryStateByViewer` checks the final request and confirms the tracker
still gets the original state. `TestPrivateOpinionAndSharedChange` exercises
a real arc pass with different witnesses. `TestPrivateStateEvidence` checks
a password and a packed object twice each, with Mira present or absent.
Both facts are old enough to have left raw history. In each pair the same
entry remains in the player's journal or inventory.

To inspect the final replies on the loopback KoboldCpp server, run

```powershell
$env:IPG_LLM_URL = 'http://127.0.0.1:5001'
go test ./internal/app -run '^TestLivePrivateState$' -count=1 -timeout 20m -v -args '-knowledge.runs=3'
```

This optional probe uses temporary campaigns and never loads credentials.
The marker check counts occurrences of `cinderlark` and `salamander`
in the cleaned reply, including actions. Inspect the text for unsupported
alternatives and partial answers. A missing marker alone cannot establish
that the character admitted ignorance.

## Local comparison

Using Gemma 4 Vain 26B A4B Q4_K_M in KoboldCpp, the test ran with seeds
271828, 272837 and 273846 on the original code (1303df1) and the filtered
code (e834bf2). Only those paired runs are counted. The model can produce
different replies even with the same requested seed. The control used the
same probe with the four modified app source files from the original
revision. The offline evidence check failed for both unwitnessed inputs
on that revision and passed for all four inputs with filtering.

| Exact marker in final text | Original | Filtered |
|---|---:|---:|
| Unheard ferry password | 3/3 | 0/3 |
| Unseen satchel contents | 1/3 | 0/3 |
| Heard ferry password | 2/3 | 2/3 |
| Seen satchel contents | 2/3 | 2/3 |
| Mean words per reply | 290 | 298 |
| Mean words in double quotes | 91 | 99 |

The original writer could deny knowing the password and then say
“Cinderlark.” The filtered writer acknowledged ignorance of the password
in all three absence cases. She also invented a story about how the
satchel had been packed or brought to her in all three absence cases.
There is stronger evidence for removing a specific leak than for
improving general reliability. This small sample gives no estimate of
how often either problem occurs during normal play.
