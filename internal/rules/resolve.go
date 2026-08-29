package rules

import "strings"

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
}

// Resolve performs one check: gather modifiers, fire matching riders, roll, then select the
// consequence branch for the band that came up.
//
// Deterministic: the same Request always produces the same Result.
func Resolve(req Request) Result {
	var res Result

	actorTags := BySlug(req.Actor.Tags)
	var targetTags map[string]Tag
	targetID := ""
	if req.Target != nil {
		targetTags = BySlug(req.Target.Tags)
		targetID = req.Target.ID
	}

	// Tracks which slugs are in play, for rider predicates.
	inPlay := map[string]bool{}

	// The actor's own tags count at face value: a positive tag helps, a negative one hurts.
	for _, raw := range req.ActorSlugs {
		slug := NormalizeSlug(raw)
		tag, ok := actorTags[slug]
		if !ok {
			res.IgnoredSlugs = append(res.IgnoredSlugs, raw)
			continue
		}
		inPlay[slug] = true
		res.Modifiers = append(res.Modifiers, Modifier{
			Source: SourceActorTag, Slug: tag.Slug, Label: tag.Label, Value: tag.Polarity,
		})
	}

	// The target's tags INVERT, because they are read from the actor's point of view: a
	// bandit carrying wounded(-1) is easier to hit, so it contributes +1 to the attacker,
	// while armoured(+1) on the bandit works against them at -1.
	//
	// UNLESS the actor is working ON THEIR BEHALF. Inversion assumes the two are opposed, and
	// for a mend they are not: the target is a patient, not an obstacle. Left inverted, a
	// healer got +1 for every condition the patient was carrying — measured on the first live
	// run of an NPC heal, `2d6=6 +wounded +badly-wounded = 8`, which says a dying man is
	// easier to save than a scratched one and that the second wound helped. Since a mend can
	// only ever be attempted on somebody who has something wrong with them, that bonus was not
	// an edge case, it was every heal in the game.
	//
	// Keyed on the action kind rather than on a new field, because the kind is exactly the
	// question being asked — is this being done TO them or FOR them — and the referee already
	// answers it on every check.
	sign := -1
	if req.Kind == KindMend {
		sign = 1
	}
	for _, raw := range req.TargetSlugs {
		slug := NormalizeSlug(raw)
		tag, ok := targetTags[slug]
		if !ok {
			res.IgnoredSlugs = append(res.IgnoredSlugs, raw)
			continue
		}
		inPlay[slug] = true
		res.Modifiers = append(res.Modifiers, Modifier{
			Source: SourceTargetTag, Slug: tag.Slug, Label: tag.Label, Value: sign * tag.Polarity,
		})
	}

	if req.Standing != 0 {
		res.Modifiers = append(res.Modifiers, Modifier{
			Source: SourceStanding, Slug: "standing", Label: "standing", Value: req.Standing,
		})
	}
	if v := Band3(req.Disposition); v != 0 {
		res.Modifiers = append(res.Modifiers, Modifier{
			Source: SourceDisposition, Slug: "disposition", Label: "disposition", Value: v,
		})
	}

	// The ROOM is in play too, and for thirteen milestones it was not.
	//
	// A place's conditions reach the dice as synthesized riders (PlaceRiders), so their slugs
	// never entered inPlay and `any_tag: ["pitch-dark"]` on an authored world rule matched
	// nothing — silently, while the rule editor went on inviting people to write exactly that.
	//
	// THIS IS NOT RIDERS KEYING OFF RIDERS, which the engine forbids so a result cannot depend
	// on evaluation order. A room's conditions are an INPUT: they are rows read from the
	// database before Resolve was called, exactly like the actor's tags, and nothing any rider
	// does can change them mid-resolution. They are collected in a pass of their own, BEFORE
	// any predicate is evaluated, so every rule sees the same room whatever order they are in.
	//
	// Read off the rider ids rather than from a new Request field, which is the argument
	// SourceRoom already makes ten lines down: PlaceRiderID prefixes them for exactly this, and
	// a second field carrying the same conditions is a thing that can disagree with the first.
	// PlaceHelpRiderID shares the prefix and applies the same slug, so the two halves of a
	// condition that hinders some kinds and helps others collapse to one entry here.
	//
	// Every condition counts, whether or not its own rider goes on to fire. A room is dark
	// while you are talking in it, even though darkness does not make talking harder — so
	// `pitch-dark` is a fact a rule may gate on, not a modifier that happened to apply.
	for _, rule := range req.Rules {
		if !rule.Active || rule.Rider == nil || !strings.HasPrefix(rule.ID, placeRiderPrefix) {
			continue
		}
		for _, t := range rule.Rider.Apply {
			if slug := NormalizeSlug(t.Slug); slug != "" {
				inPlay[slug] = true
			}
		}
	}

	// Riders are evaluated against the participants' applied tags and the room's conditions,
	// never against modifiers other riders added. Without that rule, riders could cascade and
	// the result would depend on evaluation order.
	var fired []WorldRule
	for _, rule := range req.Rules {
		if !rule.Active || rule.Rider == nil {
			continue
		}
		if !rule.Rider.When.Matches(req.Kind, inPlay) {
			continue
		}
		fired = append(fired, rule)
		res.FiredRules = append(res.FiredRules, rule.ID)
		// A place's condition is a rider too, but not one an author wrote, and saying "world
		// rule" about the room the player is standing in is the difference between an
		// explanation and a shrug. Keyed on the id rather than on a flag, because PlaceRiderID
		// already prefixes them for exactly this and a second field would be a thing that can
		// disagree with the first.
		source := SourceRider
		if strings.HasPrefix(rule.ID, placeRiderPrefix) {
			source = SourceRoom
		}
		for _, t := range rule.Rider.Apply {
			if t.Polarity != 1 && t.Polarity != -1 {
				continue // a malformed rider must not skew the roll
			}
			res.Modifiers = append(res.Modifiers, Modifier{
				Source: source, Slug: NormalizeSlug(t.Slug), Label: t.Label, Value: t.Polarity,
			})
		}
	}

	net := 0
	for _, m := range res.Modifiers {
		net += m.Value
	}

	res.Outcome = Roll(NewRNG(req.Seed, req.Turn), net)

	// Only with somebody on the other side of it. An action on nobody in particular — forcing
	// a door, keeping your feet — has no one whose feelings it could have moved.
	if req.Target != nil && targetID != req.Actor.ID {
		res.DispositionShift = DispositionShift(req.Kind, res.Outcome.Band)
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
