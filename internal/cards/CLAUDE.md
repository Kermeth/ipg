# internal/cards

Reads a SillyTavern character card (V1/V2/V3, `.json`, PNG `chara`/`ccv3` text chunks, or a
`.charx` ZIP), and expression packs (a ZIP of `<label>.png`).
**The one hostile-input surface in the project.** Pure.

## Load-bearing constraints

- **Every length is bounded before the allocation it guards.** PNG chunks are walked by hand
  rather than by decoding the image, chunk lengths and counts are capped, zlib output has a
  ceiling, and each text field is truncated at `maxField`. `TestHostileInputIsRefusedRatherThanAllocated`
  and `TestChunkScanIsBounded` guard this; keep them passing.
- **`system_prompt` and `post_history_instructions` are quarantined, not dropped.** They exist
  to override the app's own instructions, so they come back on their own fields, are stored
  and exported with the card, and never reach a prompt: instructions come from the preset
  alone (the editor no longer shows them). Never fold them into a field that reaches a prompt unconditionally;
  `TestOverrideFieldsAreQuarantined` asserts it.
- **`character_book` is kept raw for a reviewed lorebook import** and never reaches a prompt by
  itself. `tags` and `creator_notes` are dropped, and so is `extensions`, except for one
  thing read apart and tolerantly: expression links (`ExpressionLinks`, from
  `extensions.chub.expressions` and V3 `assets` of type `emotion`), https only, clean labels,
  at most `MaxExpressionLinks`. A malformed extension costs the links, never the card. They
  are links only: nothing here fetches them.
- **Expression images a card carries are read, not decoded** (`assets.go`): V3 `emotion`
  assets embedded as `chara-ext-asset_` PNG chunks (`__asset:` uris) or inside a `.charx`
  (`embeded://`, the spec's spelling), and `ExpressionPack` ZIPs. Archives are bounded by what
  is actually read, never by what a header claims (`readZip`: `maxArchiveFiles`, `MaxAsset`
  per entry via a `LimitReader`, `maxArchiveTotal`); `TestArchivesAreBounded` guards it. A PNG
  with assets hands back the picture without its text chunks (`withoutText`) as the portrait.
  Files may be `MaxInput` (64 MiB) because of these images; decoding them is the app's job.
- **Macros are kept.** `{{char}}`/`{{user}}` are resolved by the prompt builder at send time;
  the importer only modernises the legacy `<BOT>`/`<USER>` spellings.
