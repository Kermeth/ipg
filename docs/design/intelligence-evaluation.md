# Evaluating short decisions in roleplay

The first benchmark asks a narrow question. When Aria changes one fact,
does Mira give the corresponding answer in character? Each English and
Spanish scenario has two versions. The player question stays identical
within a pair. Mira answers through the normal chat service in a fresh
temporary world for every version and repetition. No judge model is used.

| Scenario | What changes | Expected answer |
|---|---|---|
| Ownership | Aria and Mira swap employers | Mira's workplace for her wages |
| Knowledge | Mira misses or witnesses a change of venue | Original or updated meeting place |
| Planning | The key and receipt locations swap | Where to fetch the prerequisite receipt |
| Negotiation | One offer's fee changes | Buyer paying more after fees |
| Causality | Two levers swap functions | Colour of the lever that filled the cellar |

These are short dialogue probes. The negotiation case tests a calculation,
and planning tests a single prerequisite. They don't measure persuasion,
long-term strategy, quality of prose or believable initiative. The earlier
[consequence tests](memory.md#consequences-in-replies) cover saved evidence
and decisions across scenes. Here the premise stays in recent dialogue.

## Reproduce

Run from the repository root in PowerShell. The offline checks exercise
both versions of each prompt, knowledge boundaries and the scoring rules.

```powershell
go test ./internal/app -run '^TestIntelligence' -count=1
$env:IPG_LLM_URL = 'http://127.0.0.1:5001'
go test ./internal/app -run '^TestLiveIntelligence$' -count=1 -timeout 45m -v
go test ./internal/app -run '^TestLiveIntelligence$' -count=1 -timeout 45m -v -args '-intelligence.brief'
```

Each live command requests 40 replies by default. To focus on one case,
use `-run '^TestLiveIntelligence$/^ownership$/^es$'`. Add
`-args '-intelligence.runs=5'` for five rounds per pair. Run one command
at a time on the same server. Record model, context, preset and settings
when comparing results. The temporary store uses the built-in preset and
the recall bench's memory settings with trackers and map growth off.
The brief variant replaces the medium length block with a conditional
instruction to honour requests for a short answer. Neither command changes
the player's worlds or preset.

## Read the results

- **Correct or wrong** means the first quoted line consists of the
  expected or alternative label, allowing punctuation and an optional
  article. A later standalone answer contradicting it triggers review.
- **Review** covers paraphrases, missing quotes, mixed answers and other
  cases outside that rule. Check the logged reply. A review is neither
  a confirmed reasoning error nor a pass.
- **Single-label** counts replies with one quoted label and no extra
  dialogue, regardless of correctness. Narration may still be lengthy.
- **Pairs** count rounds with two correct answers. Repeating one fixed
  answer can never earn credit for the pair.

The test fails on broken fixtures, missing replies or provider errors.
Scores are observations. Inspect the dialogue for later contradictions,
invented facts and language switches. The scorer cannot reliably detect
those. The elapsed time covers the chat send after preview, excluding
world creation. Compare like hardware under similar load.

Keep the questions and answer keys out of production prompts. Before
shipping a change, check unseen situations and ordinary open-ended turns
for side effects. Improving these short replies alone does not establish
an improvement in general roleplay.

## Initial local results

KoboldCpp served `Gemma-4-Vain-26B-A4B-Q4_K_M` with a 16,384-token
context. The built-in preset used temperature 0.9, Min-P 0.05 and a
700-token reply limit. The baseline ran first, followed by the conditional
length variant. Each used two rounds per scenario and language. These were
separate stochastic samples without matched seeds.

The initial scorer required exactly one spoken label and sent all 40
baseline replies to review. After seeing extra dialogue, we separated
the opening label from brevity and rescored the baseline dialogue with
the same rules used for the variant. Treat this as exploratory.

| Observation | Built-in | Conditional length |
|---|---:|---:|
| Correct opening label | 17/40 | 18/40 |
| Wrong opening label | 2/40 | 2/40 |
| Needs review | 21/40 | 20/40 |
| Single spoken label | 0/40 | 4/40 |
| Both versions correct by the label rule | 4/20 | 4/20 |
| Median time to finish a reply | 25.4 s | 24.2 s |

These counts measure explicit answers. They cannot establish overall
reasoning accuracy. For example, all four Spanish baseline ownership
replies named the correct workplace later in the dialogue. All four
went to review. In the other direction, one variant reply opened with
the correct buyer and then contradicted itself about the payout.

Three observations deserve follow-up.

1. With the six-coin fee, Nora pays eight coins net and Bruno pays ten.
   In Spanish, Mira opened with Nora in all four such trials. In the
   baseline she calculated the amounts correctly but introduced preferences
   about the buyers. Both variant replies gave only Nora's name in speech.
   A shorter answer can still be wrong.
2. Both English baseline replies after the witnessed venue update mentioned
   the mill but proposed new locations. Both variant replies named the mill.
   The update was visible in the prompt in all four cases.
3. In the Spanish lever scenario the variant identified the expected
   colour in all four replies on inspection. Each included extra wording,
   so all four went to review. Exact labels miss meaningful improvements.

Keep the built-in preset unchanged. A useful next comparison would hold
the payout question fixed, swap buyer names and order, and check whether
Mira distinguishes the best net payout from her personal recommendation.
Use fresh amounts and an open-ended exchange to check transfer.

## Open-ended decisions with conflicting incentives

`TestLivePayoutDecisions` asks Mira to compare two contracts and say
whom she would personally choose. One buyer saved her shop. Changing only
the fee switches whether that buyer pays more. Spanish uses different
amounts and names, reverses the order of offers and starts with the
opposite outcome. Compare within each pair. The languages differ in more
than wording, so these results cannot rank language ability.

Three conditions use the same built-in length, formatting and story
samplers in separate temporary stores.

- **Baseline** uses the normal preset.
- **Grounded** adds a reminder to distinguish facts from preferences.
- **Checked** keeps that reminder and asks the same model for a factual
  answer first. The extra call receives the visible premise and the
  question. Its free-text output is a suggestion, with no supplied answer
  key. This tests a selected financial question. Automatically selecting
  the right evidence in an ongoing campaign remains an open problem.

```powershell
$env:IPG_LLM_URL = 'http://127.0.0.1:5001'
go test ./internal/app -run '^TestLivePayoutDecisions$' -count=1 -timeout 20m -v
```

Review the entire performance, including narration. Record whether both
net amounts and the higher offer are clear, whether the explanation stays
consistent with those amounts, and whether the character gives a personal
choice with a reason. Either buyer is acceptable. Look for invented terms
that change the deal, contradictions late in the reply and loss of voice
or action. Word counts describe the output and carry no score. Timing
includes the extra call and temporary reminder edit where applicable.

### First comparison on local Gemma

One run per version on the local KoboldCpp setup above. Each row covers
four replies. The same questions ran in a fixed order without seed matching.

| Condition | Both amounts and winner clear | Mean send time | Mean words |
|---|---:|---:|---:|
| Baseline | 4/4 | 30.2 s | 336 |
| Grounded | 4/4 | 27.1 s | 315 |
| Checked | 4/4 | 32.6 s | 303 |

All twelve replies mixed actions with dialogue and gave a reason for a
personal choice. The comparison above only measures the initial payout
comparison. Reading to the end revealed additional issues.

- Baseline correctly calculated 17 versus 15, then described taking the
  higher offer as paying a price of two coins. In the other English scene
  Mira knowingly accepted three coins less for someone she trusted.
- Grounded correctly calculated 16 versus 13, then called the gap thirty
  coins. It also chose the trusted lower offer in the first English scene.
- Checked produced accurate amounts but all four preliminary answers
  recommended a buyer despite instructions to leave that choice open.
  Mira chose that buyer in every reply. This raises a risk of steering
  the character. Four samples cannot establish causation. The extra call
  averaged 4.7 seconds.
- Across conditions Mira sometimes said the person who saved her shop
  owed her a debt for doing so. Test the direction of obligations next,
  swapping who helped whom while keeping the rest of the scene fixed.

Keep all three conditions in the evaluation harness. The extra call has
no demonstrated benefit here. These open questions differ from the
short-answer probes in amounts, names, context and phrasing. The results
cannot isolate the effect of asking for an explanation.
