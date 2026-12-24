# Experiments that did not become features

What was tried in December 2026 to make replies more accurate, and why it was not built. Read this
before building one of them again. All ran on one local model, Gemma 4 Vain 26B A4B Q4_K_M on
KoboldCpp, with a 16,384-token context and a 700-token reply, on small, deliberately difficult
synthetic scenes scored by hand. They say what did not pay off there, not what no model can do.

- **What reaches the prompt** (54 requests, no replies). No visible history was dropped for budget,
  and repeated lines cost under 1% of the tokens. Recall missed three wanted facts; the focused
  search for direct questions (`memory.md`) came from one of them. The missed bribe in the Voyage
  story is still missed by keyword search alone.
- **Better evidence, same prompt.** With the right memory added to a full prompt, no core answer
  changed (two cases, two seeds). In a much shorter prompt one did: 0 of 2 to 2 of 2. Shortening
  every prompt also cut the spoken dialogue, with no consistent gain in accuracy.
- **A log of who holds what, taken from the extractor.** Every real handover in 18 windows was
  found, but 3 of 14 windows without one got an invented transfer: both refused offers and one of
  two promises. Rules in Go could not catch them, as they fit the inventory. **Never let the
  model's inferred transfers become state.** A holder confirmed by hand did help (4 of 4).
- **A second call that prepares the facts.** Complete answers in 42 stories: 17 with the normal
  prompt, 20 with the witnessed records repeated, 21 with facts prepared by an extra call. The
  normal prompt made the fewest outright errors (15, 20 and 17), and the extra call took about
  4 s more. Keep the single writer.
- **Repeating the scene's state before the reply.** 14 of 24 complete against 12 without it; five
  matched answers better, three worse. The model already uses an accurate inventory. Not worth
  the tokens in every request.
- **A reminder of where everyone is after travel.** Everyone stayed in the right place with and
  without it (4 of 4 each). Early or late in the prompt made no difference worth a rule.

Two probes are written but have no recorded results, on the local branches
`feature/intentions-evaluation` (do private goals change a character's choice?) and
`feature/travel-evaluation` (does the wording of the journey line keep the old place out of the new
one?). Both need the local model.
