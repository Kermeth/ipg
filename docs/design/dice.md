# Dice

Design rules moved out of the root `CLAUDE.md`, which keeps one line for each and
points here. `<config>` is the app's config folder (`%APPDATA%\ipg` on Windows,
`~/.config/ipg` on Linux). Plans under `~/.claude/plans/` live on the Windows machine only.

- **Go rolls the dice; the model only asks for a roll and narrates the result.** Rolls derive from
  `(world seed, message idx, roll ordinal)`, with no persisted RNG state, so a regenerated
  swipe (same message, same index) rolls the same dice: there is no rolls table to consult.
  The built-in preset's Dice block teaches `[[roll: who | action | difficulty | tags]]`; "]]"
  is the first stop sequence and the stream is cut once a complete marker appears
  (`dice.Split` also accepts one missing its brackets, since servers drop the stop text).
  One roll per generation: a continuation after a roll, and impersonation, run with
  `noRoll` and strip markers. A player's roll (who is the player, "you", or blank) becomes a
  `pending_rolls` row and the turn ends; `ResolveRoll` continues the reply from the result.
  The player's rolls (`ResolveRoll`, `RollManual`) also emit `dice.rolled` with Go's result,
  and the chat throws two dice on screen that land on it (`DiceThrow.svelte`, presentation
  only) while the reply continues; NPC rolls are not thrown.
  Anyone else rolls at once (an uncarded name rolls with no tags) and the reply continues in
  the same queue job. The roll is written into the message as a line starting with
  `dice.RollPrefix`, which the UI shows as a chip and the model and memory read as text. Any
  other write to the transcript (Send, retrack, Travel) clears a pending roll.
  **A line that attempts something gets a roll reminder** (`prompt.Attempts`, `AttemptRule`): left
  to the Dice block alone, a small model decided "I try to read her notes without her noticing"
  itself. When the history ends with the player's line, its narration (not its speech) holds an
  attempt cue (English or Spanish), the reply may roll and the preset's Dice block is on, the
  reminder rides last with the narrator rule. Go only spots the wording; the model still judges
  whether it is uncertain, and its difficulty and tags. `TestLiveAttemptRoll` measured rolls asked
  5/12 without it, 12/12 with it.
