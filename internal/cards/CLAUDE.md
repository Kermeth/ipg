# internal/cards

Reads a SillyTavern character card (V1/V2/V3, `.json` or PNG `chara`/`ccv3` text chunks).
**The one hostile-input surface in the project.** Pure.

## Load-bearing constraints

- **Every length is bounded before the allocation it guards.** PNG chunks are walked by hand
  rather than by decoding the image, chunk lengths and counts are capped, zlib output has a
  ceiling, and each text field is truncated at `maxField`. `TestHostileInputIsRefusedRatherThanAllocated`
  and `TestChunkScanIsBounded` guard this; keep them passing.
- **`system_prompt` and `post_history_instructions` are quarantined, not dropped.** They exist
  to override the app's own instructions, so they come back on their own fields and the prompt
  builder uses them only when the user enables "honour card prompts" for that character
  (default off). Never fold them into a field that reaches a prompt unconditionally;
  `TestOverrideFieldsAreQuarantined` asserts it.
- **`character_book` is kept raw for a reviewed lorebook import** and never reaches a prompt by
  itself. `tags`, `creator_notes` and `extensions` are dropped.
- **Macros are kept.** `{{char}}`/`{{user}}` are resolved by the prompt builder at send time;
  the importer only modernises the legacy `<BOT>`/`<USER>` spellings.
