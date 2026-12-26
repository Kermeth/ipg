# Turns and the prompt: who answers, presets, the anchor, formatting, slop

See [Evaluating short decisions in roleplay](intelligence-evaluation.md)
for paired English and Spanish checks of answer accuracy and reply length.
The [grounding comparison](grounding-evaluation.md) tests perspective and
scene facts with full-length replies.

Design rules moved out of the root `CLAUDE.md`, which keeps one line for each and
points here. `<config>` is the app's config folder (`%APPDATA%\ipg` on Windows,
`~/.config/ipg` on Linux). Plans under `~/.claude/plans/` live on the Windows machine only.

- **Who answers:** an explicit addressee (clicked face, `@Name`, or `"narrator"`) wins and
  skips the pick, and addressing someone absent brings them into the scene. The screen reads
  `@Name` (`people.ts`, `mentioned`): a full name, then a first name or a role only one person
  has, those present first.
  An explicit arrival is recorded at the index of the player's line, in the same
  transaction. The speaker hears that line on both the first reply and a retry.
  Earlier missed dialogue stays private. An invalid addressee leaves the
  transcript and pending roll alone. With nobody
  present it is the narrator. Otherwise one short grammar-constrained pick call
  (`prompt.BuildPick`), which falls back to the narrator on any failure.
- **Characters talk among themselves only when asked.** A normal turn is one reply. "Let them
  talk" (`ChatService.LetThemTalk`) chains up to `talkTurns` (3) replies among the characters
  present, each chosen by `prompt.BuildNext` from everyone but the last speaker, plus the
  player as "stop" unless the player spoke last; it stops on that, on a pending roll, or on
  Stop. When the narrator writes with carded characters present, `Input.narratorRule` (last
  in the prompt) forbids it their spoken lines and thoughts: they speak in their own turns.
- **A reply is cut where it starts speaking for somebody else.** `prompt.Cutoff` runs on the
  stream and stops it at the first line opening with another present name; stop sequences
  are capped at 4 for OpenAI-style servers and 16 for KoboldCpp. `CleanReply` also drops the
  speaker's own leading `Name:`.
- **The prompt is a preset walked in order** (`internal/preset` + `prompt.Build`). Markers
  are filled by the builder, history is budgeted newest-first by `llm.Estimate` (never one
  tokeniser round trip per line), in-chat blocks are injected at depth, and adjacent
  same-role messages are squashed because many local chat templates reject them.
- **Off KoboldCpp a story request ends on a user turn** (`Input.EndOnUser`, `endOnUser`).
  Hosted servers lift every system message into the system prompt, so the turn they see last
  is the last non-system one, and some refuse it being the model's: Gemini behind OpenRouter
  answers 400 "Requests ending with a model turn are not supported". A continuation, a roll's
  outcome and the narrator writing after itself end that way, and an opening has no turn at
  all. Then the system blocks after that turn (anchor, rule, nudge) become user messages, same words
  and place; the preset's lead stays the system prompt, and with nothing to turn `[Continue.]`
  is added. A request already ending on the user is untouched. The preset's continue-by-prefill
  is honoured on KoboldCpp only; elsewhere the continue nudge is sent. KoboldCpp keeps the old
  shape, since it applies the chat template itself.
- **The character anchor fights drift, and every preset has one.** A card's `core` is one
  line of who they are (role, defining traits, voice); empty, `prompt.CoreOf` derives it from
  the description's first sentence and the personality. The `charAnchor` marker (in-chat,
  depth 0, so after the history and before length/format/reminder) restates the speaker's core
  and every other present character's, or for the narrator who is who; impersonation has none.
  `Preset.Normalise` inserts it after the chat history when missing, so stored and imported
  presets get it on load; switched off, it stays off. The present cast and `{{core}}` use the
  same line. A speaker's current want is enough to anchor even a card with no
  description, core or changes. When the anchor is disabled the speaker's own
  want can appear in the enabled character description. Narration, impersonation
  and other people in the cast receive no private want. Turning off both markers
  suppresses it. `TestLiveDrift` measures drift with a judge call; the user plays at high
  temperature by choice, so drift is fought with context, never with samplers.
- **NPC decisions draw on witnessed conduct.** `Input.consequenceBlock` reminds the
  speaker to acknowledge gaps in their knowledge. When the speaker has a saved
  view of the player, it repeats that view with one instruction selected by
  `decisionRule`. The instruction applies to comparable risks unless later
  actions changed the situation. Without a view the speaker gets general
  guidance. The block rides with the anchor and falls back to the trackers
  marker when the anchor is disabled. Switching off both character description
  and anchor keeps the view out of that fallback. Narration and impersonation
  omit the guidance. See [persistent consequences](memory.md#persistent-consequences).
- **A story generation ends on the story's language when it is not English**
  (`Input.languageRule`, `replyLanguage`). Nothing else in the story prompt names a language,
  and an English preset pulls a small model into English whatever the cards say (a Spanish
  world got English replies). The player's latest four lines decide first (`StoryLanguage`);
  too short or too mixed, the world, the place, the cards and the history decide together.
  The model's replies never decide alone, since they are what drifts. The rule rides with the
  narrator and attempt rules, after everything but the nudge; English gets nothing.
- **World rules go after the history, whatever the preset has on** (`prompt/worldrules.go`,
  `worlds.rules`, one rule a line). They lead the block that holds the narrator, attempt and
  language rules, are always sent, and show in the preview as "World rules". The structured
  calls that invent story (scene cards and wishes, meanwhile, conceive, sparks, drafting) get
  them as facts beside the world's name (`rulesFacts`). Nothing checks the reply afterwards.
  - Measured with `TestLiveWorldRules` on `deepseek-v4.1-flash`, scored by hand without seeing
    the version: a full success at something forbidden, after 40 unrelated messages, 6 replies
    each for 3 rules. The rule held in 17 of 18 replies from the list, and in 3 of 18 when it
    stood only in the description (12 broke it, 3 were unclear).
  - **The wording must say that an allowed act succeeds.** The first version only said what a
    forbidden one cannot do, and the right weapon stopped working too: a dragon struck with the
    Dragonlance died in 0 of 6 replies. As it is now, 3 of 6 (5 of 6 with no list; 6 replies
    cannot tell those apart). Keep the control case when changing it. Not measured on a small
    local model.
- **Presets are global, stored whole as JSON, and the active one drives every generation.**
  The built-in (`preset.Default`, version `preset.BuiltinVersion`) is seeded on first use as an
  ordinary editable preset; bump the version whenever `Default` changes so stored copies show
  as outdated. `Preset.Normalise` enforces pick-one groups and a chat-history marker on every
  save. A broken preset row falls back to the built-in rather than failing a turn.
- **ST import carries what the app can run and says what it cannot** (`preset.Import`):
  prompt order (character 100001), sections from `══` headings, groups from `[PICK 1: X]`
  and the `↓`/`↑` pairs, samplers, continue/impersonation prompts. The reply length is capped
  at 1200 and the preset's context size is ignored. ST variable macros (`setvar`/`getvar`/`if`)
  are **not** run, by decision; affected blocks are reported as a warning. The app's own
  markers are inserted before the chat history.
- **A reply that runs out of tokens is trimmed to its last whole sentence**
  (`prompt.TrimIncomplete`, `ReplyInput.Cut`), before formatting. Only on `finish_reason`
  "length": a reply stopped by hand, cut for speaking for someone else, or ending on a roll
  marker is left alone. A sentence ends at `.!?…` followed by a space (closing quotes and
  asterisks belong to it) or at a line break; marks left open are closed; a reply with no
  whole sentence is kept. Spanish takes more tokens per word than English, so Spanish
  replies a little over the asked length were ending mid-phrase. The turn's trace says
  `lengthCut`; Continue writes on from the trimmed end.
- **The *narration* / "dialogue" format is applied by Go, not trusted to the model.** While the
  active preset's `formatting` block is on, `prompt.FormatProse` wraps narration left outside
  asterisks and quotes in `*…*` (one span per paragraph, joined to an adjacent action) and
  lifts quoted speech out of action spans (`*He says* "no" *and leaves.*`), after
  `CleanReply`; a continuation is formatted once joined to what it continues. It tokenises
  exactly as `frontend/src/lib/prose.ts` does, so keep the two in step. Lines opening with `[`
  (roll lines) are left alone, and formatting is idempotent. Small models drift into plain
  prose whatever the rule says, and each unformatted reply in the history pulls the next.
  Example dialogue is held to the same convention (`formatExample`, under `FormatsProse`):
  after a `Name:`, text with no quotes or asterisks is speech and gets quoted, anything else
  goes through `FormatProse`; the stored card stays SillyTavern-shaped. The tidy and the card
  drafter ask for examples that pair speech with the character's own body language
  (`exampleRule`), and keep their quotes.
- **Overused phrases are avoided per story generation, and nothing is stored for it**
  (`internal/slop`, `app/slop.go`, `slop.options`). `buildPlan` takes the user's list plus,
  with `Auto`, `slop.Repeats` over the latest `slop.Window` model replies (3-6 word phrases
  in two or more different replies; never one holding a cast, place, spot or way name or a
  capitalised word inside a sentence; one long repeated sentence gives one phrase).
  Recomputed every time from the history, so a ban decays as the repeats scroll out, and
  regenerate/edit/undo need no bookkeeping. **On KoboldCpp it is a real ban**:
  `ChatRequest.Extra["banned_tokens"]` (KoboldCpp reads it on `/v1/chat/completions` too,
  capped at 768, and matched ignoring case, measured on 1.124.2, so each phrase goes once).
  No note goes there, since naming a phrase can prime it.
  **Elsewhere** no ban field is sent (OpenAI-style servers may reject it); `Input.Avoid`
  (at most `maxAvoidNote`) rides with the anchor at depth 0, or in the trackers block with
  the anchor off. Structured calls never get a ban (it could break their JSON). The preview
  lists what is avoided; the trace records counts only. `llm.TestLiveBannedPhrases` checks
  the ban on a live KoboldCpp.
