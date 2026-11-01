package rules

// How close somebody has become, and what that is worth on the dice.
//
// The counterpart to disposition, and separate from it because they answer different
// questions. Disposition is how somebody FEELS about the player and moves both ways;
// closeness is how far past strangers the two of them are and only goes up under the dice.
// Somebody can distrust the player and still have been through something with them, and a
// system where those two states behave identically is the one this file exists to end.
//
// It is a column on npc_state rather than a tag, and that is the load-bearing choice. A
// target's tags INVERT — see Resolve — so a `lover` tag at +1 on an NPC would make every roll
// aimed at them harder, which is exactly backwards. A relationship is not an obstacle. The
// same reasoning already keeps disposition off the tags table.

// BondRiderID is the id of the closeness rider, and there is only ever ONE — unlike a place,
// which has a rider per condition, so this is a constant where placeRiderPrefix has to be a
// prefix somebody matches against.
//
// Resolve reads the source off the id, the argument SourceRoom already makes: a second field
// carrying the same fact is a thing that can disagree with the first.
const BondRiderID = "bond:closeness"

// BondModifier folds closeness into what it is worth on a roll: at most ONE rung.
//
// Deliberately dead below 2, which is Band3's shape for disposition and its argument verbatim
// — a few good scenes becoming a permanent +3 on every roll would be an answer rather than a
// modifier. Three rungs of closeness are three things the PROSE can say and one thing the dice
// can, which is the same trade objective progress makes with its four-rung ladder.
func BondModifier(closeness int) int {
	if closeness >= 2 {
		return 1
	}
	return 0
}

// BondRiders builds the closeness rider for one target, or nothing when there is nothing to
// say. Appended beside PlaceRiders in resolveCheck.
//
// A rider rather than a field on Request, which is what keeps Resolve untouched: Predicate
// already does kind-scoping, so the two kinds this applies to are stated once, here, in the
// same vocabulary an authored rule would use.
//
// ALWAYS MUST BE FALSE, and PlaceRiders says why at length: Predicate.Matches returns true on
// its first line when Always is set and never looks at ActionKind, so a rider that set both
// would be a flat +1 on every roll in the game with a kind list beside it saying otherwise.
//
// The two kinds are seduce and persuade and nothing else. Closeness is knowing somebody: it
// helps when the subject IS the two of you, and it has no business on a lockpick. Attack is
// pointedly absent — being close to somebody you are swinging at is not an advantage the dice
// should hand out, and mend is absent because Resolve already exempts it from inversion and
// stacking a second bonus on the one roll that is already favourable would be two rules
// pulling the same way for one reason.
func BondRiders(closeness int) []WorldRule {
	value := BondModifier(closeness)
	if value == 0 {
		return nil
	}
	return []WorldRule{{
		ID: BondRiderID, Active: true,
		Rider: &Rider{
			When:  Predicate{ActionKind: []string{KindSeduce, KindPersuade}},
			Apply: []Tag{{Slug: "closeness", Label: "closeness", Polarity: value}},
		},
	}}
}

// ClosenessShift is how much a resolved action moves how close the target has become.
//
// DispositionShift's sibling, decided in Go off the kind and the band for its reason: the
// referee has already classified the action and Resolve has already found the band, so this is
// arithmetic on two answers that exist rather than a judgement anybody needs a generation for,
// and it replays identically with the roll that produced it.
//
// Called BY Resolve, which reports it as Result.ClosenessShift under the same guard it applies
// to DispositionShift. That closeness lands in a store column the pure engine has no field for
// is not a reason for the caller to decide WHEN it moves: that rule is about the actor and the
// target, which Resolve is holding, and stating it twice is stating it in two places that can
// disagree. internal/app reads the number and writes it, which is all a service should do.
//
// ONE kind and ONE band. Only a clean seduce moves it, and it is deliberately a RATCHET — a
// miss returns zero rather than -1, because a fumbled advance is embarrassing and not a step
// backwards, and `flustered` is the slug that carries the embarrassment. Persuade is absent
// even though it reads the rider: talking somebody round is not the same as getting closer to
// them, and a system where every successful negotiation edged toward intimacy would be reading
// the wrong thing into a haggle.
//
// It only ever goes up from here, so the sheet is the only thing that brings it down. That is
// the deliberate half: nothing unattended may undo a relationship the player built.
func ClosenessShift(kind string, band Band) int {
	if NormalizeKind(kind) == KindSeduce && band == Full {
		return 1
	}
	return 0
}
