package rules

import "slices"

// The register a campaign is played in.
//
// A closed, language-neutral vocabulary, for the reason action kinds and tag slugs are: a
// campaign authored in Spanish must select the same catalog slice as one authored in English,
// and the only way that holds is if the value stored and the values compared come from the same
// English list.
//
// It lives HERE rather than in store or agents because both of the other two need it and
// neither may import the other: internal/agents filters its move catalog on it and renders a
// directive from it, internal/app validates it on the way in and out of storage, and both
// already import internal/rules for the catalogs it selects between.
const (
	// RegisterStandard is every campaign written before this existed and every one that does
	// not ask for anything else. Nothing renders, nothing is offered, no move is added.
	RegisterStandard = "standard"
	// RegisterIntimate widens what a model is OFFERED — the intimate slice of the condition
	// and trait catalogs, the intimate Director moves, and the register directive.
	RegisterIntimate = "intimate"
)

// registers is the vocabulary itself. A package array so NormalizeRegister can scan it without
// allocating — it runs from prompt assembly on every turn, through IsIntimate.
var registers = [...]string{RegisterStandard, RegisterIntimate}

// ValidRegisters lists the vocabulary in the order it should be offered. Returned as a fresh
// slice: it feeds a UI picker and a validator, and neither may edit the vocabulary by writing
// through it.
func ValidRegisters() []string { return slices.Clone(registers[:]) }

// NormalizeRegister maps whatever was supplied onto the vocabulary, falling back to
// RegisterStandard.
//
// The fallback direction is the whole safety property. A register reaches here from storage, a
// form and a test, and an unrecognised value must narrow what a model is offered rather than
// widen it — a typo that silently turned the intimate vocabulary on for every campaign would be
// the opposite of what anybody asked for.
func NormalizeRegister(raw string) string {
	return normalizeFrom(raw, registers[:], RegisterStandard)
}

// IsIntimate is the one question every consumer actually asks. A helper rather than a bare
// comparison because it normalizes first: the callers are prompt assembly and catalog
// selection, and neither should have to remember that an empty string means standard.
func IsIntimate(register string) bool {
	return NormalizeRegister(register) == RegisterIntimate
}
