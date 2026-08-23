package rules

// Detail is one roll's arithmetic, in the shape a screen can render it.
//
// Readout already renders the same numbers, but as a single line of slugs built for prompts,
// logs and tests. The comment above it has claimed since M0 that "the UI builds its own
// version from Result.Modifiers using Label" — and the UI never could, because only the
// finished string ever crossed the boundary. This is the structure that claim assumed.
//
// It is deliberately NOT rules.Result. Effects, RejectedOps and IgnoredSlugs are the store's
// business and the log's; putting them on the screen would show the player a list of things
// the model got wrong, and putting them in the transcript would persist it.
type Detail struct {
	// Kind is what the referee said was being attempted, so a modifier that fired because of
	// the kind ("Magic is chaotic") has something visible to have fired from.
	Kind string `json:"kind"`
	// Target is the name of whoever it was aimed at, empty for an action on nobody. A name,
	// not an id: this is read by a person, and by then the id may belong to a walk-on the
	// scene end has already forgotten.
	Target string `json:"target"`
	// Actor is the name of whoever ATTEMPTED it, empty when that was the player.
	//
	// Empty for the player rather than their name, so every roll recorded before an NPC could
	// act reads correctly as theirs. Without this the roll box shows dice and modifiers with
	// no way to tell whose they were — and when a healer rolls to close the player's wound,
	// whose roll it was is the first thing the player wants to know.
	Actor string `json:"actor"`

	Dice      [2]int     `json:"dice"`
	Modifiers []Modifier `json:"modifiers"`
	Net       int        `json:"net"`
	Total     int        `json:"total"`
	// Band is the tier as its NAME. The Band type is an int, and a 1 in a stored JSON blob is
	// a number whose meaning lives in a Go source file the reader of that blob has not got.
	Band string `json:"band"`

	// The thresholds this roll was banded against, carried rather than looked up.
	//
	// A stored roll has to explain itself with what is in it: if the curve is ever retuned,
	// a turn from before the change must still read as the roll it actually was, not as that
	// roll re-judged by rules nobody applied to it.
	PartialFrom int `json:"partialFrom"`
	FullFrom    int `json:"fullFrom"`
}

// Describe packages a resolved check for the screen.
func Describe(kind, actor, target string, r Result) Detail {
	mods := r.Modifiers
	if mods == nil {
		// A roll with no modifiers is ordinary — an unmarked character attempting something
		// plain — and it must reach the frontend as an empty list rather than as null, which
		// is the one shape every call site there has to remember to guard.
		mods = []Modifier{}
	}
	return Detail{
		Kind: kind, Actor: actor, Target: target,
		Dice: r.Outcome.Dice, Modifiers: mods,
		Net: r.Outcome.Net, Total: r.Outcome.Total, Band: r.Outcome.Band.String(),
		PartialFrom: partialFrom, FullFrom: fullFrom,
	}
}

// Inverted reports whether a modifier's value was flipped on its way onto the roll.
//
// True only for a target's tags, which are read from the actor's point of view: wounded(-1)
// on a bandit is +1 to whoever is swinging at them. It is the least obvious rule in the
// engine and, until the roll reached the screen as a structure, the least visible.
func (m Modifier) Inverted() bool { return m.Source == SourceTargetTag }
