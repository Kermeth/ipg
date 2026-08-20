package agents

import (
	"strings"
	"testing"
)

func canonRules() []CanonRule {
	return []CanonRule{
		{ID: "rul_magic", Text: "Magic is chaotic and always costs the caster something"},
		{ID: "rul_dead", Text: "The dead never return"},
	}
}

func TestProblemsMustCiteARealRule(t *testing.T) {
	raw := `{"problems":[
	  {"rule":"rul_dead","detail":"The miller was raised from the dead"},
	  {"rule":"rul_invented","detail":"Something about a rule that does not exist"},
	  {"rule":"","detail":"A vague unease about the plot"}
	]}`

	got := parseProblems(raw, canonRules())
	if len(got) != 1 {
		t.Fatalf("expected only the real citation, got %+v", got)
	}
	if got[0].Rule != "rul_dead" {
		t.Errorf("kept the wrong problem: %+v", got[0])
	}
}

// A citation with no explanation is the vague unease this design exists to refuse.
func TestProblemsWithoutDetailAreDropped(t *testing.T) {
	raw := `{"problems":[{"rule":"rul_magic","detail":"   "}]}`
	if got := parseProblems(raw, canonRules()); len(got) != 0 {
		t.Errorf("empty detail survived: %+v", got)
	}
}

func TestNoProblemsIsTheNormalCase(t *testing.T) {
	if got := parseProblems(`{"problems":[]}`, canonRules()); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	// Unparseable output must not manufacture problems.
	if got := parseProblems("I could not analyse that.", canonRules()); len(got) != 0 {
		t.Errorf("prose produced problems: %+v", got)
	}
}

func TestPlotCheckSkipsWhenThereIsNothingToCheck(t *testing.T) {
	p := &PlotCheck{} // nil client: must not be called
	if got := p.Check(nil, PlotCheckInput{NewFacts: []string{"something"}}); got != nil {
		t.Error("ran with no canon authored")
	}
	if got := p.Check(nil, PlotCheckInput{Rules: canonRules()}); got != nil {
		t.Error("ran with no new facts")
	}
}

func TestPlotCheckPromptCitesRuleIDs(t *testing.T) {
	sys := (&PlotCheck{}).systemPrompt(PlotCheckInput{
		NarrativeLang: "en", Rules: canonRules(),
	})
	for _, want := range []string{"id rul_magic", "id rul_dead", "Cite the id", "conservative"} {
		if !strings.Contains(sys, want) {
			t.Errorf("prompt missing %q:\n%s", want, sys)
		}
	}
}
