package rules

import "strings"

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
func ActionKinds() []string {
	return []string{
		KindAttack, KindPersuade, KindSneak, KindCast,
		KindMove, KindCraft, KindPerceive, KindEndure, KindMend, KindOther,
	}
}

// NormalizeKind maps whatever was supplied onto the vocabulary, falling back to KindOther.
//
// Case and surrounding space are forgiven because the kind reaches here from three places —
// a model's answer, an authored rule and a test — and none of them should be able to break a
// roll with a capital letter.
func NormalizeKind(raw string) string {
	k := strings.ToLower(strings.TrimSpace(raw))
	for _, valid := range ActionKinds() {
		if k == valid {
			return valid
		}
	}
	return KindOther
}
