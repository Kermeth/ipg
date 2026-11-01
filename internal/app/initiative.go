package app

import (
	"strings"

	"ipg/internal/store"
)

// the world's own dice: an NPC or a monster attempting something the player did
// not ask for.
//
// For every milestone up to this one, exactly one thing could roll: the player, in response to
// something they typed. An NPC could hold the dice only when the player asked them to — a
// healer told to close a wound — and nothing anywhere could make a guard swing back. The
// engine was never the obstacle. `rules.Resolve` has always taken participants either way
// round, `CheckPlan.Actor` has named somebody else since the mend work, and a target's tags
// invert whichever side they are on. What was missing was a REASON and a TRIGGER, and the
// scene plan supplies both: a step marked `attempt` is somebody meaning to do something that
// can fail.
//
// The trigger costs NO extra model call. The Director already runs on every narrated beat,
// already has the pressures and the cast in front of it, and its answer is already read
// mechanically by Go — `MoveWinds` winds a clock off it, `MoveCondition` charges a tag off it.
// This reads the step off the same answer.

// InitiativeLimit is how many rolls the world may make in one beat.
//
// One, and it is not really a budget — it is the one-roll-per-beat invariant. A beat has a
// move and a roll competing for two to four sentences, and `beatTrailer` puts ONE verdict last
// where the model weights hardest; two verdicts in one beat re-opens the band-fidelity defect
// that took three prompt revisions and `position_live_test.go` to close.
const InitiativeLimit = 1

// initiativeFrom decides whether this beat is the world's to roll, and who rolls it.
//
// Every guard here is Go's, and each removes a case rather than arguing with it:
//
//   - `rolled` — the player already threw dice this beat. This is the one-roll-per-beat rule,
//     and it is also what keeps the turn inside its budget: a player check plus an initiative
//     check plus two voices plus a replan is past thirty seconds. One cut, two problems.
//   - the step must be an `attempt`. A step that simply happens is prose, not dice; the tide
//     does not roll to come in.
//   - the actor must be PRESENT. A mention is not a summons — that finding cost this codebase
//     a milestone — and a guard who left the room cannot swing at anybody in it.
//   - there must BE an actor. `plan_steps.attempt` is already refused without one in the store
//     and in the agent, and this is the third place, because it is the difference between a
//     check and a check with nobody attempting it.
func initiativeFrom(
	step store.Step, present []store.Character, rolled bool,
) (attempt, bool) {
	if rolled || !step.Attempt || step.ActorID == "" {
		return attempt{}, false
	}
	actor, here := findByID(present, step.ActorID)
	if !here {
		return attempt{}, false
	}
	return attempt{Actor: actor, Text: initiativeText(actor.Name, step.Intent), Pin: true}, true
}

// initiativeText is what the referee reads instead of a line the player typed.
//
// Named and third-person, this file's own version of the rule the whole app follows: a prompt
// that says "them" makes a model aim at whoever the surrounding text mentioned. It is the
// step's own clause, which the planner wrote as an intention — "name a price Kess cannot meet"
// — with the person in front of it, so the referee reads the same shape it reads on a player's
// turn: somebody doing something.
func initiativeText(name, intent string) string {
	intent = strings.TrimSpace(intent)
	if intent == "" {
		return name + " makes a move."
	}
	return name + " tries to " + strings.TrimSuffix(intent, ".") + "."
}
