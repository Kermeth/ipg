# internal/memory

Per-entity digest assembly under a token budget. Pure, like `internal/canon`.

**Memory is WRITTEN, not remembered**: the model never recalls anything, it is handed a block
built from the database.

## Load-bearing constraints

- **The card is skipped per field, never truncated, under a sub-budget.** `memory.CardBudget`
  (220) sits inside `DefaultBudget` (700) so a rich card and a long memory cannot starve each
  other, and a field that does not fit is skipped while the scan continues — canon's rule and
  canon's reason: half a description of a person is a mis-description of them. The field ORDER
  is a parameter, because the priority genuinely inverts: appearance leads for the Narrator,
  who describes people. It sat LAST for an NPC for twelve milestones, on the reasoning that a
  character has no use for a description of their own face — sound while the unspoken half of
  their line was written in the first person, and false the moment `ProseFormatNPC` moved that
  half into the third person and named them in it. A sentence written from outside has to
  describe somebody, so appearance is now second, behind manner: at the bottom of a 220-token
  sub-budget it is the field most likely to be the one that does not fit, and a character whose
  scar moves between turns is worse than one who is never described.
  **Secrets, voice and speech never reach the Narrator** — a secret in its window is
  in its prose within a few turns, and speech samples are the tool for breaking "never speak
  for the player".
- **A world with no wants in it can only react.** The Narrator knew the player's goal and
  nobody else's — every other character's goals, next steps and disposition went to that
  character's own digest — so it answered the player and stopped. `memory.Pressures` gives it
  one line per present character, in the third person with the player NAMED in each (three
  people are in the sentence, so the pronoun collision is worse here than anywhere). The
  framing carries the weight: handed a list with no instruction the Narrator *reports* it
  ("Sera still wants the ledger"), which is a status update, so `pressureBlock` says press
  with these, not report them. There is **no presence model** — `store.NPCs` is the whole
  cast — so presence is approximated as whoever spoke in this scene or was named by it,
  capped at `MaxPressures` (4) to keep the format and language directives at the end of the
  prompt where a small model weights them.
