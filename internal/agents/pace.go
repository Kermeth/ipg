package agents

import "slices"

// How hard the world is allowed to press in one scene.
//
// The names are chosen against the words this package already uses, because a pace that
// collides with a move is a sentence in moves.go that no longer says which layer it means.
//
//   - calm, not quiet: `a-quiet-moment` is a move slug and `twoQuiet` is a rule about it.
//   - even, not normal or default: those describe the code. This one has to promise something
//     about behaviour — no thumb on the scale — which is the whole of what it is for.
//   - pressing, not hard: `Move.Hard` owns that word, and "hard scene" would read as "every
//     move is a hard one", which is not what it does. Pressing is the verb this codebase
//     already uses for what the world does to the player, so the loud pace is named after the
//     thing it turns up.
const (
	PaceCalm     = "calm"
	PaceEven     = "even"
	PacePressing = "pressing"
)

// ValidPaces is the closed vocabulary, in the order a picker should offer it.
//
// From Go so the UI keeps no copy of it — ObjectiveView.Statuses' reason. A second list in a
// Svelte file is a list that disagrees with this one the first time either moves.
func ValidPaces() []string { return []string{PaceCalm, PaceEven, PacePressing} }

// NormalizePace answers PaceEven for anything it does not recognise.
//
// validBand's discipline one field over: an unknown value degrades to today's behaviour rather
// than to a branch nobody wrote. It matters more here than there, because the vocabulary lives
// in Go while the column's default is a literal in migration 023 — the two are pinned by a test
// rather than shared, and this is what makes a drift between them harmless.
func NormalizePace(pace string) string {
	if slices.Contains(ValidPaces(), pace) {
		return pace
	}
	return PaceEven
}

// ReliefLimit is how many hard beats in a row buy relief everywhere except on a miss, and is
// now the EVEN pace's value.
//
// Named and pulled out of the expression it used to be written inline in, so that `even` has a
// constant of its own to be equal to. The number has not changed.
const ReliefLimit = 2

// patienceFor is how many soft beats in a row unlock a hard move on a turn with no dice.
//
// The whole of what `pressing` and `calm` do is move this threshold and reliefAfter's. That is
// deliberate rather than economical: both of those rules are ALREADY gated away from a miss —
// `patient` is consulted only on bandNone, and the relief rule already carries `band !=
// bandMiss` — so moving them cannot touch what a bad roll costs. A pace that could make a miss
// harmless would make the dice decoration, which is dropRelief's argument one system over, and
// this way the invariant holds by construction rather than by a special case somebody has to
// remember.
//
// Pressing is 1 rather than 0. Zero would mean the very first beat of a scene may take
// something away with no dice and nothing before it, which is the beat the player has had no
// chance to answer yet; one soft beat is the smallest amount of "you were warned" that exists.
func patienceFor(pace string) int {
	switch pace {
	case PaceCalm:
		return PatienceLimit + 2
	case PacePressing:
		return 1
	}
	return PatienceLimit
}

// reliefAfter is how many hard beats in a row buy relief everywhere except on a miss.
//
// Calm is 1, so a single hard beat is answered by a softer one. Pressing is 4, so the world can
// press three times running before monotony is called on it — which is what a scene that is
// meant to move actually needs, and what `even` refuses it for good reason on an ordinary one.
//
// On bandFull the calm value is inert: no hard move lists `full` among its bands at all. What
// it narrows in practice is `partial`, where the referee has already pre-committed a price
// through on_partial and the dice have already charged for it.
func reliefAfter(pace string) int {
	switch pace {
	case PaceCalm:
		return 1
	case PacePressing:
		return 4
	}
	return ReliefLimit
}

// PaceFuse is how many scenes without pressure buy a pressing one.
//
// PatienceLimit's number and PatienceLimit's argument, one level up. That rule exists because a
// scene where nobody rolls is a scene where nothing can go wrong; this one because three scenes
// in which the world never pressed is a static plot, which is the reported complaint stated as
// a number.
const PaceFuse = 3

// PaceWindow is how many closed scenes the rhythm reads: PaceFuse plus the one that reset it.
const PaceWindow = PaceFuse + 1

// NextPace picks the pace of the scene about to open, from the paces of the ones that have
// closed, most recent first.
//
// No RNG and no (seed, turn). The rhythm is DERIVED FROM THE RECORD, so it survives a restart
// and replays identically for free — the same reason turns.move is a column rather than a field
// on a session, and the reason this codebase never introduces a running generator.
//
//	last was pressing               -> calm
//	PaceFuse scenes without pressure -> pressing
//	otherwise                        -> even
//
// A pressing scene is paid for by the next one, which is twoHard's monotony rule at the size of
// a scene: relentlessness is its own flatness, and the complaint was flatness. From a fresh
// campaign the period is four — even, even, pressing, calm — so a quarter of scenes press, a
// quarter are calm, and half are neither.
func NextPace(recent []string) string {
	if len(recent) > 0 && NormalizePace(recent[0]) == PacePressing {
		return PaceCalm
	}
	quiet := 0
	for _, pace := range recent {
		if NormalizePace(pace) == PacePressing {
			break
		}
		quiet++
	}
	if quiet >= PaceFuse {
		return PacePressing
	}
	return PaceEven
}
