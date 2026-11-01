package rules

import "strings"

// Symbolic owners a consequence can target. Anything else is treated as a literal entity id,
// which lets a rule touch a bystander or the scene itself.
const (
	OwnerActor  = "actor"
	OwnerTarget = "target"
	OwnerScene  = "scene"
)

// Predicate decides whether a rider fires.
//
// Deliberately tiny: tag membership and action kind, plus an explicit Always. There is no
// if/else and no arithmetic, and that is a design boundary rather than an omission — the
// moment riders become expressive they stop being authorable in a form and turn into an
// untested scripting language living inside a game. Anything more complex belongs in Go as a
// named rule.
type Predicate struct {
	Always     bool     `json:"always,omitempty"`
	AnyTag     []string `json:"any_tag,omitempty"`
	ActionKind []string `json:"action_kind,omitempty"`
}

// Matches reports whether the predicate fires for an action kind and the set of slugs in
// play (both sides' applied tags).
//
// Conditions combine with AND. An empty predicate matches NOTHING: a mis-authored rule with
// no conditions should be inert rather than silently applying to every roll in the campaign.
func (p Predicate) Matches(kind string, slugs map[string]bool) bool {
	if p.Always {
		return true
	}
	if len(p.AnyTag) == 0 && len(p.ActionKind) == 0 {
		return false
	}
	if len(p.ActionKind) > 0 && !containsFold(p.ActionKind, kind) {
		return false
	}
	if len(p.AnyTag) > 0 {
		found := false
		for _, want := range p.AnyTag {
			if slugs[NormalizeSlug(want)] {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func containsFold(haystack []string, needle string) bool {
	for _, h := range haystack {
		if strings.EqualFold(strings.TrimSpace(h), strings.TrimSpace(needle)) {
			return true
		}
	}
	return false
}

// TagOp is a change to world state: add or remove a tag on some owner.
//
// The same shape carries rider consequences and the Skill Check agent's pre-committed
// branches, so there is one validation path and one application path rather than two that
// can drift apart.
type TagOp struct {
	Op       string `json:"op"` // "add" or "remove"
	Owner    string `json:"owner"`
	Slug     string `json:"slug"`
	Label    string `json:"label,omitempty"`
	Polarity int    `json:"polarity,omitempty"`
	Scope    Scope  `json:"scope,omitempty"`
}

// Op values.
const (
	OpAdd    = "add"
	OpRemove = "remove"
)

// Valid reports whether the op is well formed. Removal needs only a slug; addition needs a
// usable tag, since it becomes one.
func (o TagOp) Valid() bool {
	if NormalizeSlug(o.Slug) == "" || o.Owner == "" {
		return false
	}
	switch o.Op {
	case OpRemove:
		return true
	case OpAdd:
		return (o.Polarity == 1 || o.Polarity == -1) && o.Scope.Valid()
	default:
		return false
	}
}

// Modifier is one contribution to a roll, retained so the UI can show the arithmetic:
//
//	2d6=8  +sword-training  +flanking  -exhausted  = 9 -> PARTIAL
type Modifier struct {
	Source string `json:"source"` // one of the Source* constants below
	Slug   string `json:"slug"`
	Label  string `json:"label"`
	Value  int    `json:"value"`
}

// Modifier sources.
const (
	SourceActorTag  = "actor-tag"
	SourceTargetTag = "target-tag"
	SourceRider     = "rider"
	SourceStanding  = "standing"
	// SourceRoom is a place's own condition, which reaches the dice as a rider but is not
	// one an author wrote — see PlaceRiders.
	//
	// A FIFTH source, and internal/rules/item.go argues against exactly that: item states
	// were deliberately not made one because "every source is somewhere a ±1 can hide".
	// The argument runs the other way here. A place rider is a ±1 that is ALREADY hiding —
	// it renders on the roll box as "world rule", which says it came from authored canon,
	// and two separate doc comments in this repo claimed FiredRules told the screen
	// otherwise when Detail has never carried that field. So this removes a hiding place
	// rather than adding one.
	//
	// It matters more now than it did. While every room was a flat tax on every roll, a
	// player could learn the number once; now that a room helps one kind of attempt and
	// hurts another, a modifier that appears when you run and not when you talk needs to
	// say where it came from or it reads as the engine being inconsistent.
	SourceRoom = "room"
	// SourceDisposition is how the target feels about the actor, banded to ±1. Without it a
	// stranger and someone who hates you were the same roll, and the whole disposition system
	// reached the dice not at all — it only ever reached the NPC's own prompt.
	SourceDisposition = "disposition"
	// SourceCloseness is how far past strangers the target and the player are, folded to at
	// most +1 and applied only to a seduce or a persuade — see BondRiders.
	//
	// A SEVENTH source, and item.go's objection ("every source is somewhere a ±1 can hide")
	// is answered the way SourceRoom answered it. This reaches the dice as a rider, so
	// without its own source it would render on the roll box as "world rule" — authored
	// canon, which it is not. And it is kind-scoped, which is precisely the case SourceRoom
	// was added for: a modifier that shows up on an advance and not on a lockpick has to say
	// where it came from, or the engine reads as inconsistent.
	SourceCloseness = "closeness"
)

// Rider is the optional mechanical arm of an authored world rule.
//
// Apply adds modifiers to the roll; the On* branches are consequences selected by the band
// the roll lands in. A world rule with no rider is pure flavour and costs nothing.
type Rider struct {
	When      Predicate `json:"when"`
	Apply     []Tag     `json:"apply,omitempty"`
	OnMiss    []TagOp   `json:"on_miss,omitempty"`
	OnPartial []TagOp   `json:"on_partial,omitempty"`
	OnFull    []TagOp   `json:"on_full,omitempty"`
}

// Consequences pairs the three bands. Used both by riders and by the Skill Check agent,
// which pre-commits all three before the dice are rolled so it cannot soften a failure it
// has not yet seen.
type Consequences struct {
	OnMiss    []TagOp `json:"on_miss,omitempty"`
	OnPartial []TagOp `json:"on_partial,omitempty"`
	OnFull    []TagOp `json:"on_full,omitempty"`
}

// For returns the branch matching a band.
func (c Consequences) For(b Band) []TagOp {
	switch b {
	case Miss:
		return c.OnMiss
	case Partial:
		return c.OnPartial
	case Full:
		return c.OnFull
	default:
		return nil
	}
}

// For returns the rider's branch matching a band.
func (r Rider) For(b Band) []TagOp {
	return Consequences{OnMiss: r.OnMiss, OnPartial: r.OnPartial, OnFull: r.OnFull}.For(b)
}

// WorldRule is one entry of authored canon. Only the fields the engine needs live here;
// text and weight belong to the store and the prompt builder.
type WorldRule struct {
	ID     string `json:"id"`
	Active bool   `json:"active"`
	Rider  *Rider `json:"rider,omitempty"` // nil means pure flavour
}
