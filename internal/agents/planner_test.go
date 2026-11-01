package agents

import (
	"strings"
	"testing"
)

func planPeople() []PlanPerson {
	return []PlanPerson{
		{Handle: "c1", Name: "Sera Vane", Wants: "to be paid before the tide turns"},
		{Handle: "c2", Name: "Torvin", Wants: "his forge back"},
	}
}

// Everything is validated as though no grammar had been applied, because a grammar KoboldCpp
// cannot parse is discarded with no error and generation then runs completely unconstrained.
func TestParsePlanKeepsAWellFormedAnswer(t *testing.T) {
	out := `{"intent":"The factor means to be paid before the tide turns.",
	         "endsWhen":"The debt is settled or the tide turns.",
	         "steps":[{"actor":"c1","intent":"name a price Kess cannot meet","attempt":true},
	                  {"actor":"world","intent":"the tide turns","attempt":false}]}`
	plan, err := ParsePlan(out, planPeople())
	if err != nil {
		t.Fatalf("ParsePlan: %v", err)
	}
	if plan.Intent == "" || plan.EndsWhen == "" {
		t.Fatalf("lost the prose: %+v", plan)
	}
	if len(plan.Steps) != 2 {
		t.Fatalf("got %d steps, want 2", len(plan.Steps))
	}
	if !plan.Steps[0].Attempt || plan.Steps[0].Actor != "c1" {
		t.Errorf("first step wrong: %+v", plan.Steps[0])
	}
}

// An actor nobody matches becomes the world's rather than being dropped: the intention is still
// a real thing that could happen in this scene, and what is wrong with it is only the name.
func TestAnUnknownActorBecomesTheWorlds(t *testing.T) {
	out := `{"intent":"Something is owed.","endsWhen":"It is paid.",
	         "steps":[{"actor":"c9","intent":"send for the harbourmaster","attempt":true}]}`
	plan, err := ParsePlan(out, planPeople())
	if err != nil {
		t.Fatalf("ParsePlan: %v", err)
	}
	if len(plan.Steps) != 1 {
		t.Fatalf("the step was dropped: %+v", plan.Steps)
	}
	if plan.Steps[0].Actor != WorldHandle {
		t.Errorf("actor %q, want the world", plan.Steps[0].Actor)
	}
	// And with nobody attached it cannot be an attempt: there is nobody to hold the dice.
	if plan.Steps[0].Attempt {
		t.Error("a step nobody is attempting survived as an attempt")
	}
}

// The world never attempts anything, however the model marks it.
func TestTheWorldNeverAttempts(t *testing.T) {
	out := `{"intent":"The tide is coming.","endsWhen":"It turns.",
	         "steps":[{"actor":"world","intent":"the tide turns","attempt":true}]}`
	plan, _ := ParsePlan(out, planPeople())
	if len(plan.Steps) != 1 || plan.Steps[0].Attempt {
		t.Fatalf("steps = %+v, want one that is not an attempt", plan.Steps)
	}
}

// MaxPlanSteps is a prompt budget before it is a statement about scenes: these render into the
// Director's prompt on every narrated beat.
func TestPlanIsCappedAtMaxSteps(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"intent":"A busy night.","endsWhen":"Dawn.","steps":[`)
	for i := 0; i < MaxPlanSteps+3; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"actor":"world","intent":"something happens","attempt":false}`)
	}
	b.WriteString(`]}`)

	plan, err := ParsePlan(b.String(), planPeople())
	if err != nil {
		t.Fatalf("ParsePlan: %v", err)
	}
	if len(plan.Steps) != MaxPlanSteps {
		t.Fatalf("got %d steps, want the cap of %d", len(plan.Steps), MaxPlanSteps)
	}
}

// An answer with nothing in it is not a plan, and must be distinguishable from a scene that
// never got one — the two look identical downstream and only one is worth logging.
func TestAnEmptyPlanIsRefused(t *testing.T) {
	for name, out := range map[string]string{
		"nothing at all":     `{"intent":"","endsWhen":"","steps":[]}`,
		"only blank steps":   `{"intent":"","endsWhen":"","steps":[{"actor":"world","intent":"  ","attempt":false}]}`,
		"not even json":      `the factor wants paying`,
		"an unexpected type": `{"intent":["a","b"],"endsWhen":"","steps":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParsePlan(out, planPeople()); err == nil {
				t.Error("accepted as a plan")
			}
		})
	}
}

// An intent with no steps is still a plan: the scene is about something even if the world has
// nothing specific queued.
func TestAnIntentWithNoStepsSurvives(t *testing.T) {
	out := `{"intent":"A quiet hour before the tide.","endsWhen":"It turns.","steps":[]}`
	plan, err := ParsePlan(out, planPeople())
	if err != nil {
		t.Fatalf("refused a plan with an intent in it: %v", err)
	}
	if plan.Intent == "" {
		t.Error("lost the intent")
	}
}

// The grammar enumerates the handles for this one call, AllowedMoves' discipline: a step about
// somebody who is not there is unemittable rather than merely discouraged.
func TestPlanGrammarEnumeratesTheActors(t *testing.T) {
	g := PlanGrammar(planPeople())
	for _, want := range []string{`\"c1\"`, `\"c2\"`, `\"` + WorldHandle + `\"`} {
		if !strings.Contains(g, want) {
			t.Errorf("the grammar cannot emit %s:\n%s", want, g)
		}
	}
	if strings.Contains(g, `\"c3\"`) {
		t.Error("the grammar can name somebody who was not offered")
	}
	// SPACED at the array boundary, the plot checker's measured exception: compact, the
	// cheapest continuation straight after `[` is `]`, which for a planner means a scene with
	// no plan wearing one.
	if !strings.Contains(g, "ws    ::=") && !strings.Contains(g, "ws ::=") {
		t.Errorf("the steps grammar lost its whitespace rule:\n%s", g)
	}
	// An escaped backslash in a character class makes KoboldCpp discard the grammar silently.
	if strings.Contains(g, `\\`) {
		t.Errorf("the grammar has an escaped backslash in it:\n%s", g)
	}
	// attempt is a bare boolean, so the model cannot answer "yes".
	if !strings.Contains(g, `bool  ::= "true" | "false"`) {
		t.Errorf("attempt is not constrained to a boolean:\n%s", g)
	}
}

// With nobody in the room the world's handle is still there, so the actor rule is never empty.
func TestPlanGrammarSurvivesAnEmptyRoom(t *testing.T) {
	g := PlanGrammar(nil)
	if !strings.Contains(g, `\"`+WorldHandle+`\"`) {
		t.Errorf("no actor can be named at all:\n%s", g)
	}
}

// The two tasks are one agent, and they have to ask for different things.
func TestThePlanAndReplanTasksDiffer(t *testing.T) {
	if planTask == replanTask {
		t.Fatal("planning and revising are the same instruction")
	}
	if !strings.Contains(replanTask, "Do not re-plan what already happened.") {
		t.Error("the revision does not say to leave settled things alone")
	}
}

// What the planner is told, and what it must not be.
func TestPlannerPrompt(t *testing.T) {
	p := &Planner{}
	in := PlanInput{
		NarrativeLang: "es",
		CharacterName: "Kess",
		Brief:         "A debt owed in a harbour town.",
		Canon:         "The tide runs hard at the turn.",
		Summary:       "Kess refused to pay.",
		Place:         "The Salt Cellar",
		People:        planPeople(),
		Objectives:    "Clear the debt (underway)",
		Threat:        "The harbourmaster's patience. He will not wait past the tide.",
		Pace:          PacePressing,
	}
	got := p.systemPrompt(in, planTask)

	for _, want := range []string{
		"Kess", "A debt owed in a harbour town.", "The tide runs hard at the turn.",
		"Kess refused to pay.", "The Salt Cellar", "Sera Vane", "c1",
		"to be paid before the tide turns", "Clear the debt (underway)",
		"The harbourmaster's patience", WorldHandle, "Spanish",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the planner is not told %q:\n%s", want, got)
		}
	}
	// The pace reaches it as an instruction about pressure, never as a beat count.
	if !strings.Contains(got, "pressing") {
		t.Errorf("the planner is not told how hard the scene may press:\n%s", got)
	}
}

// The clock is withheld, and it is the chronicler's withholding for a sharper reason: a planner
// shown how full a clock is plans the arrival, and when something lands is Go's to decide.
func TestThePlannerIsNeverShownAClock(t *testing.T) {
	p := &Planner{}
	got := p.systemPrompt(PlanInput{
		CharacterName: "Kess",
		Threat:        "The harbourmaster's patience. He will not wait past the tide.",
	}, planTask)
	for _, forbidden := range []string{"segments", "filled", "3 of 4", "clock"} {
		if strings.Contains(strings.ToLower(got), forbidden) {
			t.Errorf("the planner can see the clock (%q):\n%s", forbidden, got)
		}
	}
}

// A first pass has no plan to revise, so neither block renders and the user message says which
// question is being asked.
func TestAFirstPassCarriesNoCurrentPlan(t *testing.T) {
	p := &Planner{}
	in := PlanInput{CharacterName: "Kess"}
	if got := in.userMessage(); got != "Plan the scene." {
		t.Errorf("user message = %q", got)
	}
	in.Happened = "Kess walked out."
	if got := in.userMessage(); got != "Replan the scene." {
		t.Errorf("revision user message = %q", got)
	}
	if strings.Contains(p.systemPrompt(PlanInput{CharacterName: "Kess"}, planTask), "The plan so far") {
		t.Error("a first pass renders an empty current-plan section")
	}
}
