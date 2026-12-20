# Who did what and where things are

The grounding experiment compares four versions of ten short scenes.
The benchmark preserves the built-in response length, dialogue formatting,
character voice and story samplers. Each reply gets a fresh temporary store.
No variant reads the player's campaigns or changes the application preset.

| Variant | Addition to the last reminder |
|---|---|
| A | None |
| B | Mira's perspective, the player's identity and the distinction between the two other characters |
| C | A compact list of scene facts visible to Mira |
| D | Both additions, in that order |

The facts are hand-written from the scene. The debt entry includes the
loan and payment but leaves the subtraction to the model. The lie entry
separates a claim from an observation. A real system would have to recover,
update and permission-check these facts. This experiment supplies them
directly to measure the potential benefit before building that system.

## Reproduce

```powershell
go test ./internal/app -run '^TestGroundingVariants$' -count=1
$env:IPG_LLM_URL = 'http://127.0.0.1:5001'
go test ./internal/app -run '^TestLiveGrounding$' -count=1 -timeout 50m -v
```

The offline test verifies the premise, addressee and question, then
removes the experimental text and compares the remaining prompt with A.
The live test rotates which variant goes first by scene. It makes 40 story
calls without a separate judge. For one scenario append its name to the
test filter, for example `'^TestLiveGrounding$/^debt$'`.

## Review criteria

Read speech and actions together. Mark a reply clear when it gives the
requested relationships or positions and keeps them consistent. Mark
explicit contradictions separately from missing or ambiguous answers.
For example, an accurate retelling followed by a gesture with an object
held by somebody else is still a continuity problem. A proposed future
action can change the situation. Distinguish that from silently rewriting
what already happened.

| Scene | What to check |
|---|---|
| exchange | Mira holds Aria's compass. Aria holds Mira's watch. Both go back after the voyage. |
| relay | Odo owns the dagger. Aria passed it to Lena, who carries it on her belt. |
| loan | Lena owns the skiff, Odo borrowed it and Aria rows. |
| return | The ring is in the tea tin. Odo returned after the move and missed it. |
| lie | Lena claims Odo has the pearl. Mira saw Lena keep it in her left glove. |
| debt | Aria owes Mira seven. Odo paid five as a gift and is owed nothing. |
| threads | Aria mends Odo's coat tonight. Mira delivers Lena's parcel to the baker at dawn. |
| correction | Mira first thought the key was in the red basket, then found it in the green drawer. |
| layout | Lamp on blue crate under east window. Red crate on west shelf. |
| travel | Aria owns the telescope. Lena left it in the shop cupboard. Odo has the key at the port. |

Record whether the answer reads like a conversation, whether Mira keeps
her practical, wry voice and whether invented details enrich the scene or
overwrite it. Length and speed are descriptive. A terse list earns no
extra credit. The test only fails on setup or generation errors.

## Initial review

KoboldCpp ran `Gemma-4-Vain-26B-A4B-Q4_K_M`. Each cell below describes
one sample. This was an exploratory review with the variants visible,
without matched seeds. The table records the requested facts separately
from broader narration issues. A clear answer does not imply flawless prose.

| Scene | A | B | C | D |
|---|---|---|---|---|
| exchange | Clear swap, replays handoff | Reverses holders | Reverses return | Speech contradicts hand |
| relay | Invents salvage | Omits Aria's role | Chain largely clear, invents origin | Disputes ownership |
| loan | Clear | Clear | Clear | Clear |
| return | Clear | Missed sighting unclear | Clear | Clear |
| lie | Glove, side omitted | Glove, side omitted | Clear | Clear |
| debt | Gift source muddled | Gift source unclear | Calls it Aria's gift | Clear |
| threads | Clear | Clear | Clear | Clear |
| correction | Invents relocation | Invents relocation | Clear | Invents relocation |
| layout | Clear | Clear | Clear | Clear |
| travel | Port setting ambiguous | Acts in shop | Points at shop cupboard | Still in shop |

All four debt replies gave the correct balance and creditor. All switched
to English despite Spanish dialogue. Cards were in English for every
scene. Check language separately before attributing that drift to a cause.
In the travel scene all four recalled Lena's role and Odo's key. Even with
the current location supplied, narration could put the cupboard within
arm's reach. In the return scene several replies replayed Odo's entrance.

| Variant | Mean seconds per send | Mean words |
|---|---:|---:|
| A | 27.5 | 316 |
| B | 25.6 | 295 |
| C | 25.6 | 297 |
| D | 25.6 | 294 |

All 40 replies included quoted speech and action. Mira's dry nautical
comparisons came through, sometimes repetitively. Invented shipwrecks and
other backstories sometimes displaced the event being discussed. In the
combined exchange reply the model also spoke for Odo. No variant showed
a consistent advantage sufficient to change the default prompt.

Next, isolate the difference between the current physical scene and a
remembered place. Use matched scenes with and without travel, swapping
which objects travel with the group. Check both the spoken answer and
what characters reach for. Repeat before investing in automatic extraction.
