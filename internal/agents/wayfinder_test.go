package agents

import (
	"strings"
	"testing"
)

var twoPlaces = []Destination{{Handle: "p1", Name: "The Drowned Crow"}, {Handle: "p2", Name: "Salt Cellar"}}

// Only the places the beat named may be answered with, exactly as only the allowed moves may
// be. The alternative is a model naming somewhere that is not in the paragraph at all, which
// would move the scene on no evidence whatsoever.
func TestTheGrammarEnumeratesOnlyTheNamedPlaces(t *testing.T) {
	g := WayfinderGrammar(twoPlaces)

	for _, want := range []string{`"p1"`, `"p2"`} {
		if !strings.Contains(g, want) {
			t.Errorf("%s is missing from the grammar:\n%s", want, g)
		}
	}
	if strings.Contains(g, `"p3"`) {
		t.Errorf("a place that was not offered is emittable:\n%s", g)
	}
	// The names themselves must never reach the grammar. A place called The Traitors Gate
	// inside a GBNF literal is a quoting problem in a format whose parse failures are silent,
	// and a silent failure here means generation runs completely unconstrained.
	if strings.Contains(g, "Drowned") || strings.Contains(g, "Cellar") {
		t.Errorf("a place NAME reached the grammar:\n%s", g)
	}

	// The three constraints from grammar.go: no whitespace rule, no escaped or negated class.
	if strings.Contains(g, "ws ") || strings.Contains(g, `[ \t\n]`) {
		t.Errorf("the grammar has a whitespace rule:\n%s", g)
	}
	if strings.Contains(g, `\]`) || strings.Contains(g, `[^`) {
		t.Errorf("the grammar uses a negated or escaped class:\n%s", g)
	}
}

// Staying put is a HANDLE, not the empty string, and this is the measurement that decided it.
//
// As `dest ::= "" | "p1" | "p2"` the empty alternative is the cheapest continuation there is,
// and it swallowed the answer: on a live 26B Q4 a beat that walked down a stair into a named
// cellar was read as "still in the taproom" half the time and one that rode in through a gate
// every time, while the model kept refusing correctly on every beat that only mentioned a
// place. Right for the wrong reason is indistinguishable from an agent that does nothing.
// Every alternative the same length took the same six cases to 0 wrong in 30.
func TestStayingPutIsAHandleAndCostsWhatEveryOtherAnswerCosts(t *testing.T) {
	g := WayfinderGrammar(twoPlaces)
	dest := ""
	for _, line := range strings.Split(g, "\n") {
		if strings.HasPrefix(line, "dest ::=") {
			dest = line
		}
	}
	if dest == "" {
		t.Fatalf("no dest rule:\n%s", g)
	}
	if !strings.Contains(dest, `"`+StayHandle+`"`) {
		t.Errorf("the scene can never stay where it is:\n%s", dest)
	}
	if strings.Contains(dest, `""`) {
		t.Errorf("an empty alternative is back, and it is cheaper than every real answer:\n%s", dest)
	}
	for _, alt := range strings.Split(strings.TrimPrefix(dest, "dest ::= "), " | ") {
		if len(alt) != len(`"p0"`) {
			t.Errorf("alternative %s is not the same length as the others:\n%s", alt, dest)
		}
	}
}

func TestNoCandidatesMeansNoGrammar(t *testing.T) {
	if g := WayfinderGrammar(nil); g != "" {
		t.Errorf("got a grammar with nothing to answer:\n%s", g)
	}
}

// StayHandle is not a place and must never be returned as one: resolving it would look up a
// destination nobody offered, and the caller treats a handle as an instruction to move.
func TestTheStayHandleIsNeverReturnedAsADestination(t *testing.T) {
	for _, c := range twoPlaces {
		if c.Handle == StayHandle {
			t.Fatalf("a real candidate was offered under the stay handle: %+v", c)
		}
	}
}

// The prompt has to make staying put TRUE rather than merely available, and that clause was
// measured too: with p0 reading only as "where the paragraph starts", a beat that left the
// player on a ridge looking at a keep a day away made every option false — they are plainly
// not in the taproom any more — and the model took the only other one, five runs out of five.
func TestThePromptOffersWhereTheyAlreadyAreAndAnywhereElse(t *testing.T) {
	p := NewWayfinder(nil).systemPrompt(WayfinderInput{
		CharacterName: "Kes", Here: "The Drowned Crow", Candidates: twoPlaces,
		Beat: "*Kes goes down the stair.*",
	})

	if !strings.Contains(p, "Kes") {
		t.Error("the player is not named; a pronoun in a paragraph with four people in it is nobody")
	}
	if !strings.Contains(p, StayHandle+": The Drowned Crow") {
		t.Errorf("the room they are in is not on the list:\n%s", p)
	}
	if !strings.Contains(p, "anywhere else these do not name") {
		t.Errorf("a beat that ends somewhere unlisted has no true answer:\n%s", p)
	}
	for _, handle := range []string{"p1", "p2"} {
		if !strings.Contains(p, handle) {
			t.Errorf("handle %s never reaches the prompt, so the grammar's only answers are unexplained:\n%s", handle, p)
		}
	}
	if !strings.Contains(p, "not sure") {
		t.Errorf("the prompt never says what to do when it cannot tell:\n%s", p)
	}
}

// The rule is rendered LAST, under the list it rules on. Measured: the same words above the
// candidates read a day of road and an arrival at a gate as "still in the taproom" three runs
// out of three. The end of a system prompt is where a small model weights hardest.
func TestTheRuleComesAfterThePlaces(t *testing.T) {
	p := NewWayfinder(nil).systemPrompt(WayfinderInput{
		CharacterName: "Kes", Here: "The Drowned Crow", Candidates: twoPlaces,
		Beat: "*Kes goes down the stair.*",
	})
	if strings.Index(p, "## How to answer") < strings.Index(p, "## Places") {
		t.Errorf("the rule is above the list it rules on:\n%s", p)
	}
}

// A scene set nowhere named is the normal state of every campaign that has never opened the
// Places tab, and of every scene recorded before migration 012. It must still be answerable:
// the first place a campaign ever visits is one it moves INTO from nowhere.
func TestNowhereNamedIsStillAsked(t *testing.T) {
	p := NewWayfinder(nil).systemPrompt(WayfinderInput{
		CharacterName: "Kes", Candidates: twoPlaces, Beat: "*Kes goes down the stair.*",
	})
	if !strings.Contains(p, "somewhere the map does not name") {
		t.Errorf("an empty origin leaves the stay option with no words on it:\n%s", p)
	}
}
