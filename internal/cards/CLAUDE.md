# internal/cards

Reads a SillyTavern card, and drops the parts of that format whose purpose is to override this
app's own agent instructions. **The one hostile-input surface in the project.** Pure.

It walks PNG chunks by hand rather than decoding the image, and bounds every length before the
allocation it guards.

## Load-bearing constraints

- **An import maps three fields and composes the other five.** SillyTavern has `description`,
  `personality` and `mes_example` where this app has eight, so the direct mapping necessarily
  leaves Appearance, Beliefs, Fears, Relationships and Secrets empty and puts the whole
  description in Background. `cards.Imported.Notes` carries the same prose back, labelled
  (`sourceNotes`) — the labels are most of the signal, since an unlabelled manner list reads as
  background — and one click on **Structure from notes** files it properly: measured, 3 of 8
  fields became 8 of 8 with the appearance and the estranged daughter pulled out of the
  paragraph. The direct mapping still happens, so an import with **no model reachable is
  exactly as useful as it was before**. Notes are assembled from the same three fields the
  mapping uses and no others, and `TestDangerousAndIrrelevantFieldsNeverSurvive` asserts over
  `Notes` too: it is the one field built rather than copied, so it is the one place a dropped
  field could creep back, and a system prompt smuggled in as an author's note is the same
  system prompt.
- **Imported cards drop `system_prompt`, `post_history_instructions`, `character_book` and
  `tags`.** An imported card is untrusted third-party text on its way into a system prompt, and
  the first two are fields whose literal purpose is to override the instructions this app gives
  its own agents. `character_book` is a lorebook and this app has canon — but canon is authored,
  not imported. `tags` is gallery metadata, and mapping it would bypass propose-then-accept.
  `internal/cards` walks PNG chunks by hand rather than decoding the image, and bounds every
  length before the allocation it guards.
