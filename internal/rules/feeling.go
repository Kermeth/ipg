package rules

// DispositionShift is how much a resolved action moves the TARGET's feeling about the actor.
//
// Disposition already reaches the dice — Band3 folds it into a ±1 on every roll against the
// person who holds it — and until now the only thing that ever moved it was the chronicler, at
// scene end. So an NPC talked round in the second turn of a scene felt exactly the same in the
// twentieth, and the modifier the player had just earned did not exist until the scene closed.
//
// Decided in Go off the band and the kind, with no model involved, for the reason the dice
// themselves are: the referee has already classified the action and Resolve has already found
// the band, so this is arithmetic on two answers that exist, not a judgement anybody needs a
// generation for. It is deterministic and replayable with the roll that produced it.
//
// The size is the point. Each shift is ONE rung, where the chronicler is allowed two, and
// there is no accumulator: three good rolls warm somebody by three over three turns, which is
// visible in the rail as it happens and undoable on the sheet. The asymmetry is the same one
// the objective log makes — a nudge lands, a verdict is proposed.
//
// Only these three kinds move it, and each for a different reason:
//
//   - persuade is the kind whose whole subject is how somebody feels. A clean success warms,
//     a miss costs; a partial got what it wanted at a price already paid in the consequences.
//   - mend is a favour done to somebody, and the one kind that does not treat its target as an
//     obstacle (see Resolve's inversion exception). Only a clean success counts: a botched
//     heal was still an attempt, and charging for the attempt would make offering to help a
//     risk nobody takes twice.
//   - seduce is persuade's other half and moves the same way, for the same reason: its whole
//     subject is how somebody feels. A clean advance warms, a fumbled one costs, and a partial
//     already paid its price in the consequences the referee pre-committed.
//   - attack costs goodwill on EVERY band, missing included. Swinging at somebody is the thing
//     they will remember, whether or not it landed.
//
// Everything else returns zero. A model forced to find feeling in a lockpick would find it.
func DispositionShift(kind string, band Band) int {
	switch NormalizeKind(kind) {
	case KindPersuade, KindSeduce:
		switch band {
		case Full:
			return 1
		case Miss:
			return -1
		}
	case KindMend:
		if band == Full {
			return 1
		}
	case KindAttack:
		return -1
	}
	return 0
}
