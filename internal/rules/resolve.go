package rules

// Participant is one side of an action, with the tags currently on it.
type Participant struct {
	ID   string `json:"id"`
	Tags []Tag  `json:"tags"`
}

// Request is everything needed to resolve one action. It is data only: the caller has
// already decided which tags apply (the Skill Check agent chose them) and which canon is
// active (the store supplied it).
type Request struct {
	Kind string `json:"kind"` // action kind, e.g. "attack", "persuade", "magic"
	Seed uint64 `json:"seed"` // campaign seed
	Turn int    `json:"turn"` // turn index; with Seed this makes the roll replayable

	Actor  Participant  `json:"actor"`
	Target *Participant `json:"target,omitempty"`

	// Slugs chosen by the agent from each side's existing tags.
	ActorSlugs  []string `json:"actorSlugs"`
	TargetSlugs []string `json:"targetSlugs,omitempty"`

	// Standing is the actor's faction standing with the target's faction (M6), applied
	// verbatim: it is AUTHORED, so its size is a deliberate statement by the person who wrote
	// the world rather than something a model decided.
	Standing int `json:"standing,omitempty"`

	// Disposition is how the TARGET feels about the actor, -3..3, banded to ±1 by Band3.
	//
	// Banded because, unlike standing, this number MOVES IN PLAY — the chronicler proposes
	// deltas at every scene end. Applied verbatim, a few scenes of a character warming to the
	// player would quietly become a permanent +3 on every roll against them, which on 2d6 is
	// not a modifier but an answer.
	//
	// The design always said standing feeds the roll "exactly as NPC disposition does". Both
	// were declared, neither was ever set, and a stranger rolled the same as someone who
	// hates you.
	Disposition int `json:"disposition,omitempty"`

	// PlaceID is the room the action happens in, and what OwnerScene resolves to.
	//
	// Empty when the scene is nowhere named, in which case an op aimed at the room is rejected
	// exactly as one aimed at an absent target is — there is nothing for it to attach to.
	PlaceID string `json:"placeId,omitempty"`

	// Rules is active canon. Only entries with a rider can affect the roll.
	Rules []WorldRule `json:"rules,omitempty"`

	// Consequences are the agent's pre-committed branches, decided before the dice are
	// rolled so the outcome cannot be softened after the fact.
	Consequences Consequences `json:"consequences"`
}

// Effect is a resolved consequence, ready for the store to apply.
type Effect struct {
	Op      string `json:"op"`
	OwnerID string `json:"ownerId"`       // symbolic owner already resolved
	Tag     Tag    `json:"tag,omitempty"` // populated for adds
	Slug    string `json:"slug"`          // the tag targeted, for adds and removes
	Source  string `json:"source"`        // SourceAgent, or the world rule's id
}

// SourceAgent marks effects the Skill Check agent pre-committed, as opposed to ones a
// canon rider produced.
const SourceAgent = "agent"

// Result carries the roll, the arithmetic behind it, and what should change.
//
// IgnoredSlugs and RejectedOps exist because a small local model will reference tags that do
// not exist and emit malformed operations. Dropping them silently would make the engine
// unpredictable and the failure undiagnosable, so they are surfaced for the caller to log
// and, if it chooses, to retry the agent.
type Result struct {
	Outcome      Outcome    `json:"outcome"`
	Modifiers    []Modifier `json:"modifiers"`
	Effects      []Effect   `json:"effects"`
	FiredRules   []string   `json:"firedRules,omitempty"`
	IgnoredSlugs []string   `json:"ignoredSlugs,omitempty"`
	RejectedOps  []TagOp    `json:"rejectedOps,omitempty"`
	// DispositionShift is how this action moved the target's feeling about the actor, in rungs.
	//
	// Reported rather than applied, like every other consequence in this package: rules is
	// pure and the store is the only thing that writes. Zero when the action had no target,
	// and zero for every kind DispositionShift does not speak for.
	DispositionShift int `json:"dispositionShift,omitempty"`
	// ClosenessShift is how this action moved how close the target has become to the actor.
	//
	// DispositionShift's sibling in every respect, and reported from here for that reason: the
	// two answer the same question about the same person off the same band, so the rule that
	// says WHEN either may move — somebody on the other side of it, and not the actor
	// themselves — is written once, below, and cannot drift between them. Zero on every kind
	// and band but a clean seduce; see ClosenessShift.
	ClosenessShift int `json:"closenessShift,omitempty"`
}

// Resolve performs one check: gather modifiers, fire matching riders, roll, then select the
// consequence branch for the band that came up.
//
// Deterministic: the same Request always produces the same Result.
func Resolve(req Request) Result {
	// The dice-independent half of a resolution, shared with Preview so that a roll and the
	// preview a player was shown before committing to it can never disagree about what applies.
	// Everything that used to be inline here — the actor's tags at face value, the target's
	// inverted, standing, disposition, the room's conditions and the riders they let fire — is
	// in assemble, comments and all.
	a := assemble(req)
	res := Result{
		Modifiers:    a.Modifiers,
		IgnoredSlugs: a.IgnoredSlugs,
		FiredRules:   a.FiredRules,
	}
	fired := a.fired

	targetID := ""
	if req.Target != nil {
		targetID = req.Target.ID
	}

	res.Outcome = Roll(NewRNG(req.Seed, req.Turn), a.Net)

	// Only with somebody on the other side of it. An action on nobody in particular — forcing
	// a door, keeping your feet — has no one whose feelings it could have moved.
	//
	// Both axes under the ONE guard. They are the same question about the same person, so a
	// second copy of this condition anywhere else is a copy that can drift — and the drift would
	// be silent, because a relationship quietly failing to move looks exactly like a roll that
	// did not earn it.
	if req.Target != nil && targetID != req.Actor.ID {
		res.DispositionShift = DispositionShift(req.Kind, res.Outcome.Band)
		res.ClosenessShift = ClosenessShift(req.Kind, res.Outcome.Band)
	}

	// Consequences: the agent's branch first, then each fired rider's branch, so canon
	// lands on top of what the agent proposed.
	res.Effects, res.RejectedOps = resolveOps(
		req.Consequences.For(res.Outcome.Band), SourceAgent,
		req.Actor.ID, targetID, req.PlaceID, req.Turn,
	)
	for _, rule := range fired {
		effects, rejected := resolveOps(
			rule.Rider.For(res.Outcome.Band), rule.ID,
			req.Actor.ID, targetID, req.PlaceID, req.Turn,
		)
		res.Effects = append(res.Effects, effects...)
		res.RejectedOps = append(res.RejectedOps, rejected...)
	}

	return res
}

// Band3 folds a -3..3 feeling into the ±1 the engine speaks in.
//
// Flat, and deliberately dead in the middle: a feeling has to be real before it moves a roll,
// and the difference between wary and neutral is not worth a die face. Used for disposition,
// which moves in play; NOT for standing, which is authored and applies verbatim.
func Band3(v int) int {
	switch {
	case v <= -2:
		return -1
	case v >= 2:
		return 1
	default:
		return 0
	}
}

// resolveOps validates operations and turns symbolic owners into concrete entity ids.
func resolveOps(ops []TagOp, source, actorID, targetID, placeID string, turn int) (effects []Effect, rejected []TagOp) {
	for _, op := range ops {
		if !op.Valid() {
			rejected = append(rejected, op)
			continue
		}
		owner := resolveOwner(op.Owner, actorID, targetID, placeID)
		if owner == "" {
			// Names the target when there is no target, or the room when the scene is nowhere
			// named — nothing to attach to either way.
			rejected = append(rejected, op)
			continue
		}

		slug := NormalizeSlug(op.Slug)
		e := Effect{Op: op.Op, OwnerID: owner, Slug: slug, Source: source}
		if op.Op == OpAdd {
			label := op.Label
			if label == "" {
				label = slug // better a slug on screen than an empty label
			}
			e.Tag = Tag{
				Slug: slug, Label: label, Polarity: op.Polarity,
				Scope: op.Scope, OwnerID: owner, CreatedTurn: turn,
			}
		}
		effects = append(effects, e)
	}
	return effects, rejected
}

func resolveOwner(owner, actorID, targetID, placeID string) string {
	switch owner {
	case OwnerActor:
		return actorID
	case OwnerTarget:
		return targetID // empty when the action had no target
	case OwnerScene:
		// The room itself. Returned the literal string "scene" for every milestone up to this
		// one, which is not an id anything holds — so a rider that named the scene, and the
		// loremaster's grammar has always let one, wrote a tag onto an owner no read ever
		// looked at. Empty when the scene is nowhere named, and rejected by the caller like an
		// absent target: a room with no row cannot carry a condition.
		return placeID
	default:
		return owner // a literal entity id, e.g. a bystander
	}
}
