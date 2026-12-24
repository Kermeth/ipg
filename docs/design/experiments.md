# Experiments that did not become features

What was tried in December 2026 to make replies more accurate, and why nothing was built. Read this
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

- **Private goals do steer a choice** (36 replies, 24 December). The same character got the same
  either-or question with no goal, one goal or the opposite one, in English and Spanish. With a
  goal, 21 of 24 chose its side and 3 did not commit; none chose against it, and all 24 gave the
  goal's own reason. Without one, 6 of 12 did not commit. Nobody mentioned the other character's
  goal. The three undecided were all Odo, whose card says he talks in short questions. The
  "Wants" line is enough for an immediate choice; no planning call is needed for that. Pursuing a
  goal unasked over many turns was not tested.
- **After travel, characters slip back to the old place** (42 replies, 24 December). Right after a
  real `Travel`, a companion is asked about something left behind or carried. Set in the right place,
  out of 9: 2 with no journey line, 5 with the app's line, 5 with ", leaving X behind" added, 6
  with a line by the reply that says the old place is out of sight and reach. **Keep the journey
  line; more wording did not pay.** Who had what was right in the Spanish scene, but **that scene
  was set in the old shop in all 12 replies, whatever the wording**. Its Mira is a shopkeeper and
  the old place is a shop, and in a second Spanish scene, from a lighthouse to an orchard, 5 of 6
  replies still put her at a shop or the dock. So the likely pull is her trade, not a missing
  fact; an English card in a Spanish story may add to it. Next to try: a companion whose trade
  does not suggest a place, and the narrator's arrival first, as the app offers in play. The probe
  leaves that out.

The last two were read with the labels hidden, by one reviewer; the line by the reply and the second
Spanish scene were a follow-up whose labels could be guessed.
