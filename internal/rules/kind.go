package rules

import (
	"slices"
	"strings"
)

// Action kinds: what sort of thing is being attempted.
//
// A closed, language-neutral vocabulary, for the same reason tag slugs are one. A rider
// authored in a Spanish campaign as "ataque" must still fire on an attack, and the only way
// that holds is if the kind the referee reports and the kind the author picks come from the
// same English list.
//
// This vocabulary was dead for the whole of M0–M8. Predicate.Matches has always compared
// against Request.Kind, the rule editor has always offered "The action is one of", and
// resolveCheck has always passed the literal string "check" — so every rider gated on an
// action kind was inert, silently, including the "Magic is chaotic" example the README
// advertises. The referee now says what it just adjudicated.
const (
	KindAttack   = "attack"
	KindPersuade = "persuade"
	// KindSeduce is an advance: flirting, propositioning, pressing an attraction — anything
	// whose subject is desire rather than argument.
	//
	// Split from KindPersuade rather than folded into it because the two answer to different
	// things. A room that is HUSHED helps a seduction and does nothing for a negotiation; a
	// crowded one ruins the first and barely touches the second; and closeness (npc_state) is a
	// modifier on an advance that has no business on a haggle. Without it every advance landed
	// in KindOther, which fires no rider and moves no disposition — the box that does nothing.
	//
	// It is in the vocabulary UNCONDITIONALLY, not gated on the campaign register. Flirtation
	// happens in every register, and an authored rider gating on `seduce` must not go silently
	// inert because somebody set the campaign back to standard. What the register gates is which
	// SLUGS a model is offered, never which kinds exist.
	KindSeduce   = "seduce"
	KindSneak    = "sneak"
	KindCast     = "cast"
	KindMove     = "move"
	KindCraft    = "craft"
	KindPerceive = "perceive"
	KindEndure   = "endure"
	// KindMend is tending, healing, repairing, calming — anything whose whole point is to
	// take a condition OFF somebody. It exists because a rider had no way to gate on healing
	// and because "other" is where a heal used to land, which is the box that fires nothing.
	KindMend = "mend"
	// KindOther is the honest answer, and the fallback for anything unrecognised. A model
	// forced to choose one of eight boxes for an action that fits none of them will pick a
	// wrong one, and a wrong kind fires the wrong rider.
	KindOther = "other"
)

// ActionKinds lists the vocabulary in the order it should be offered, most common first.
// Returned as a fresh slice: it feeds a UI picker, a grammar and a validator.
func ActionKinds() []string { return slices.Clone(actionKinds[:]) }

// actionKinds is the vocabulary itself, as a package array so NormalizeKind can scan it without
// allocating. ActionKinds hands out copies for the reason ValidRegisters does.
var actionKinds = [...]string{
	KindAttack, KindPersuade, KindSeduce, KindSneak, KindCast,
	KindMove, KindCraft, KindPerceive, KindEndure, KindMend, KindOther,
}

// NormalizeKind maps whatever was supplied onto the vocabulary, falling back to KindOther.
//
// Case and surrounding space are forgiven because the kind reaches here from three places —
// a model's answer, an authored rule and a test — and none of them should be able to break a
// roll with a capital letter.
func NormalizeKind(raw string) string { return normalizeFrom(raw, actionKinds[:], KindOther) }

// normalizeFrom maps raw onto one of a closed vocabulary, forgiving case and surrounding space,
// falling back when nothing matches.
//
// Shared by NormalizeKind and NormalizeRegister, which had written it out identically. The two
// contracts have to stay in step — whether case is forgiven, whether space is trimmed — and two
// copies of a rule are two chances for it to drift.
func normalizeFrom(raw string, valid []string, fallback string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	for _, candidate := range valid {
		if v == candidate {
			return candidate
		}
	}
	return fallback
}
