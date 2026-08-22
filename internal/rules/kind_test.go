package rules

import (
	"strings"
	"testing"
)

// The bug this vocabulary exists to fix: for the whole of M0–M8, resolveCheck passed the
// literal "check" as the action kind, so a rider gated on "attack" or "cast" could never
// match — while the rule editor went on inviting authors to write exactly those. The rule was
// accepted, saved, shown as active, and inert.
func TestARiderGatedOnAnActionKindActuallyFires(t *testing.T) {
	rule := WorldRule{
		ID: "rul_magic", Active: true,
		Rider: &Rider{
			When:  Predicate{ActionKind: []string{KindCast}},
			Apply: []Tag{{Slug: "chaotic-magic", Label: "chaotic magic", Polarity: -1}},
		},
	}
	req := Request{Kind: KindCast, Seed: 1, Turn: 1, Actor: Participant{ID: "chr_1"}, Rules: []WorldRule{rule}}

	res := Resolve(req)
	if len(res.FiredRules) != 1 || res.FiredRules[0] != "rul_magic" {
		t.Fatalf("the rule did not fire: %+v", res.FiredRules)
	}
	if res.Outcome.Net != -1 {
		t.Errorf("net %d, want -1", res.Outcome.Net)
	}

	// And it stays off for everything else, which is the other half of the promise.
	req.Kind = KindAttack
	if got := Resolve(req); len(got.FiredRules) != 0 {
		t.Errorf("a spell rule fired on a sword swing: %+v", got.FiredRules)
	}

	// The old behaviour, pinned so it cannot come back: the literal the engine used to be
	// handed matches nothing in the vocabulary.
	req.Kind = "check"
	if got := Resolve(req); len(got.FiredRules) != 0 {
		t.Errorf(`"check" still matches an authored kind: %+v`, got.FiredRules)
	}
}

// A model asked to pick from eight boxes will occasionally answer with a ninth. A wrong kind
// fires the wrong rider, so anything unrecognised becomes "other" rather than being passed
// through to be matched against whatever an author happened to type.
func TestAnUnknownKindBecomesOther(t *testing.T) {
	for _, raw := range []string{"", "swing", "ATAQUE", "attack!", "  "} {
		if got := NormalizeKind(raw); got != KindOther {
			t.Errorf("NormalizeKind(%q) = %q, want %q", raw, got, KindOther)
		}
	}
	for _, k := range ActionKinds() {
		if got := NormalizeKind(strings.ToUpper(" " + k + " ")); got != k {
			t.Errorf("NormalizeKind(%q) = %q, want %q", k, got, k)
		}
	}
}

// The vocabulary is language-neutral for the same reason tag slugs are: a rider authored in a
// Spanish campaign has to fire on a Spanish campaign's rolls, and the only way that holds is
// if both sides use the English key.
func TestTheVocabularyIsLowercaseAscii(t *testing.T) {
	for _, k := range ActionKinds() {
		if k != strings.ToLower(k) || strings.TrimSpace(k) != k {
			t.Errorf("%q is not a usable key", k)
		}
		for _, r := range k {
			if r > 127 {
				t.Errorf("%q is not ASCII", k)
			}
		}
	}
}
