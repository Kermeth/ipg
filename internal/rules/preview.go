package rules

import "strings"

// Preview is a roll with the dice left out: every modifier that will apply, their sum, and
// the thresholds the total will be banded against.
//
// It exists because a check can now STOP and ask. The player is shown what they are up
// against before they commit to it, which means something has to answer "what will this roll
// use" without rolling — and the one thing that must never happen is for that answer to
// differ from what the roll then uses. So this is not a second implementation of the
// arithmetic: Preview and Resolve call the SAME assemble, and preview_test.go asserts they
// agree (the function is PreviewRoll: Go will not let a type and a constructor share a
// name, and the type is the thing callers name). A preview that can drift from the roll it previews is worse than no preview, because
// the player would be reading a promise the dice do not keep.
//
// Pure, like everything else in this package: no I/O, no clock, no randomness. The dice are
// the only thing missing, and they are the only thing that needs (seed, turn).
type Preview struct {
	Modifiers []Modifier `json:"modifiers"`
	// Net is the sum of every modifier, which is what Roll adds to 2d6.
	Net int `json:"net"`
	// PartialFrom and FullFrom are the band thresholds, carried so the screen does not have to
	// know them. They are constants today and the screen must not hardcode them anyway.
	PartialFrom int `json:"partialFrom"`
	FullFrom    int `json:"fullFrom"`
	// IgnoredSlugs and FiredRules are reported for the same reason Result reports them: a small
	// model names tags that do not exist, and a preview that silently dropped them would hide
	// the referee having answered badly right at the moment somebody is looking.
	IgnoredSlugs []string `json:"ignoredSlugs,omitempty"`
	FiredRules   []string `json:"firedRules,omitempty"`
}

// PreviewRoll gathers everything about a roll that does not depend on the dice.
//
// Deterministic and free of (seed, turn): the same Request always previews the same way, and
// previewing does not consume or advance anything. Call it as often as you like.
func PreviewRoll(req Request) Preview {
	a := assemble(req)
	return Preview{
		Modifiers:    a.Modifiers,
		Net:          a.Net,
		PartialFrom:  partialFrom,
		FullFrom:     fullFrom,
		IgnoredSlugs: a.IgnoredSlugs,
		FiredRules:   a.FiredRules,
	}
}

// assembled is the dice-independent half of a resolution.
//
// Split out of Resolve so Preview cannot disagree with it. The exported fields are the ones
// that reach a caller; `fired` stays unexported because it is only ever used to walk each
// matching rider's consequence branch, which is Resolve's business and nobody else's.
type assembled struct {
	Modifiers    []Modifier
	IgnoredSlugs []string
	FiredRules   []string
	Net          int
	fired        []WorldRule
}

// assemble gathers the modifiers and fires the matching riders, without rolling.
//
// Every comment in here was written against the code in Resolve and moved with it unchanged;
// nothing about the arithmetic changed in the extraction, which is what preview_test.go pins.
func assemble(req Request) assembled {
	var a assembled

	actorTags := BySlug(req.Actor.Tags)
	var targetTags map[string]Tag
	if req.Target != nil {
		targetTags = BySlug(req.Target.Tags)
	}

	// Tracks which slugs are in play, for rider predicates.
	inPlay := map[string]bool{}

	// The actor's own tags count at face value: a positive tag helps, a negative one hurts.
	for _, raw := range req.ActorSlugs {
		slug := NormalizeSlug(raw)
		tag, ok := actorTags[slug]
		if !ok {
			a.IgnoredSlugs = append(a.IgnoredSlugs, raw)
			continue
		}
		inPlay[slug] = true
		a.Modifiers = append(a.Modifiers, Modifier{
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
			a.IgnoredSlugs = append(a.IgnoredSlugs, raw)
			continue
		}
		inPlay[slug] = true
		a.Modifiers = append(a.Modifiers, Modifier{
			Source: SourceTargetTag, Slug: tag.Slug, Label: tag.Label, Value: sign * tag.Polarity,
		})
	}

	if req.Standing != 0 {
		a.Modifiers = append(a.Modifiers, Modifier{
			Source: SourceStanding, Slug: "standing", Label: "standing", Value: req.Standing,
		})
	}
	if v := Band3(req.Disposition); v != 0 {
		a.Modifiers = append(a.Modifiers, Modifier{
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
		a.FiredRules = append(a.FiredRules, rule.ID)
		// A place's condition is a rider too, but not one an author wrote, and saying "world
		// rule" about the room the player is standing in is the difference between an
		// explanation and a shrug. Keyed on the id rather than on a flag, because PlaceRiderID
		// already prefixes them for exactly this and a second field would be a thing that can
		// disagree with the first.
		source := SourceRider
		switch {
		case strings.HasPrefix(rule.ID, placeRiderPrefix):
			source = SourceRoom
		case rule.ID == BondRiderID:
			// Same argument, one system over: closeness reaches the dice as a rider and would
			// otherwise claim to be a world rule an author wrote.
			source = SourceCloseness
		}
		for _, t := range rule.Rider.Apply {
			if t.Polarity != 1 && t.Polarity != -1 {
				continue // a malformed rider must not skew the roll
			}
			a.Modifiers = append(a.Modifiers, Modifier{
				Source: source, Slug: NormalizeSlug(t.Slug), Label: t.Label, Value: t.Polarity,
			})
		}
	}

	net := 0
	for _, m := range a.Modifiers {
		net += m.Value
	}
	a.Net = net
	// The matching riders themselves, not just their ids: Resolve walks each one for the
	// consequence branch of the band that came up, and a rider that fired without its branch
	// being applied is canon with the teeth taken out.
	a.fired = fired
	return a
}
