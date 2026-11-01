package agents

import (
	"strings"
	"testing"
)

// The pacing rule is enforced by the GRAMMAR, not only by the prompt: a move Go did not allow
// is unemittable rather than merely discouraged. That is the difference between a rule and a
// request when the thing being asked is a small quantized model.
func TestTheGrammarEnumeratesOnlyTheAllowedMoves(t *testing.T) {
	allowed := []string{"inflict-a-cost", "separate-them"}
	g := DirectorGrammar(allowed, false, nil)

	for _, slug := range allowed {
		if !strings.Contains(g, `"`+slug+`"`) {
			t.Errorf("%q is missing from the grammar:\n%s", slug, g)
		}
	}
	if strings.Contains(g, QuietMove) {
		t.Errorf("a move that was not allowed is emittable:\n%s", g)
	}

	// The three grammar constraints from grammar.go, all of them measured rather than
	// stylistic: no whitespace rule, no escaped backslash in a character class, and positive
	// classes only. A grammar KoboldCpp cannot parse is discarded SILENTLY and generation then
	// runs completely unconstrained.
	if strings.Contains(g, "ws ") || strings.Contains(g, `[ \t\n]`) {
		t.Errorf("the grammar has a whitespace rule:\n%s", g)
	}
	if strings.Contains(g, `\]`) || strings.Contains(g, `[^`) {
		t.Errorf("the grammar uses a negated or escaped class:\n%s", g)
	}
}

func TestNoAllowedMovesMeansNoGrammar(t *testing.T) {
	if g := DirectorGrammar(nil, true, nil); g != "" {
		t.Errorf("got a grammar for an empty move list:\n%s", g)
	}
}

// An unreachable model must not make a campaign unreplayable: the same seed and turn choose
// the same beat, exactly as they choose the same dice.
func TestTheFallbackIsDeterministic(t *testing.T) {
	allowed := []string{"inflict-a-cost", "separate-them", "take-away-their-footing"}
	first := FallbackMove(allowed, 42, 7)
	for range 5 {
		if got := FallbackMove(allowed, 42, 7); got != first {
			t.Fatalf("same seed and turn gave %q then %q", first, got)
		}
	}
	if !KnownMove(first) {
		t.Errorf("the fallback picked something outside the catalog: %q", first)
	}
	if FallbackMove(allowed, 42, 8) == first && FallbackMove(allowed, 43, 7) == first {
		t.Log("note: neither a different turn nor a different seed changed the beat")
	}
}

// Pressing hard is a decision. When nobody made one — no model, or an answer that could not be
// parsed — the world does not get to hurt the player by accident.
func TestTheFallbackPrefersQuietWhenItIsAllowed(t *testing.T) {
	allowed := AllowedMoves(bandNone, nil, PaceEven)
	if got := FallbackMove(allowed, 1, 1); got != QuietMove {
		t.Errorf("fallback chose %q with the quiet move available", got)
	}
	if got := FallbackMove(nil, 1, 1); got != "" {
		t.Errorf("fallback invented %q from an empty list", got)
	}
}

// The Director must be told what everyone wants, because most of the moves are made OF what
// people want — a move chosen without them is a move any scene could have made.
func TestTheDirectorPromptCarriesTheSceneAndItsRecentBeats(t *testing.T) {
	in := DirectorInput{
		NarrativeLang: "en",
		CharacterName: "Kess",
		Pressures:     "Sera Vane — wants the ledger back; distrusts Kess.",
		Present:       []string{"Sera Vane", "Torvin"},
		Band:          bandMiss,
		Outcome:       "2d6=5  -exhausted  = 4 -> MISS",
		Recent:        []string{"inflict-a-cost", "", "nonsense-slug"},
		PlayerInput:   "I reach for the ledger.",
	}
	allowed := []string{"separate-them", "take-away-their-footing"}
	sys := (&Director{}).systemPrompt(in, allowed)

	for _, want := range []string{
		"wants the ledger back", // the pressures
		"Sera Vane, Torvin",     // who a move may land on
		"-> MISS",               // what just happened
		"inflict-a-cost",        // what was already done
		"separate-them",         // the menu, with glosses
	} {
		if !strings.Contains(sys, want) {
			t.Errorf("the prompt is missing %q:\n%s", want, sys)
		}
	}
	// Empty and unknown slugs are blanks in the transcript, not beats: listing them teaches
	// the model that "" is a thing the world can do.
	if strings.Contains(sys, "nonsense-slug") {
		t.Errorf("an unrecognised recent move reached the prompt:\n%s", sys)
	}
	// A move it was not offered must not appear even as an example.
	if strings.Contains(sys, QuietMove) {
		t.Errorf("a disallowed move was described to the model:\n%s", sys)
	}
}

// With nobody else in the scene there is no one for a move to land on, and a prompt that does
// not say so gets a target invented for it.
func TestAnEmptySceneSaysSoExplicitly(t *testing.T) {
	sys := (&Director{}).systemPrompt(DirectorInput{CharacterName: "Kess"}, []string{QuietMove})
	if !strings.Contains(sys, "Leave the target empty") {
		t.Errorf("no instruction for an empty scene:\n%s", sys)
	}
}

// Whether anyone MAY answer is Go's decision, so the question is absent from the grammar
// rather than present and required to be empty. An unemittable field is the same guarantee as
// an unemittable move, and it keeps the answer as short as it was before the question existed
// on the great majority of turns where nobody is going to speak.
func TestTheSpeakerFieldExistsOnlyWhenSomebodyMayAnswer(t *testing.T) {
	allowed := []string{"inflict-a-cost"}

	if g := DirectorGrammar(allowed, false, nil); strings.Contains(g, "speaker") {
		t.Errorf("a speaker is emittable on a beat where nobody may answer:\n%s", g)
	}
	g := DirectorGrammar(allowed, true, nil)
	if !strings.Contains(g, `speaker`) {
		t.Errorf("the speaker field is missing:\n%s", g)
	}
	// The same three measured constraints as every other grammar here. A grammar KoboldCpp
	// cannot parse is discarded SILENTLY, and generation then runs unconstrained.
	if strings.Contains(g, "ws ") || strings.Contains(g, `[ \t\n]`) {
		t.Errorf("the grammar has a whitespace rule:\n%s", g)
	}
	if strings.Contains(g, `\]`) || strings.Contains(g, `[^`) {
		t.Errorf("the grammar uses a negated or escaped class:\n%s", g)
	}
}

// A model asked "who speaks?" with four names in front of it picks one every single time. The
// prompt therefore spends most of its words arguing for nobody: speech is for somebody with a
// reason, and a cast that comments on everything is both a second five-second generation per
// turn and a world of people who cannot keep quiet.
func TestTheSpeakerQuestionArguesForSilence(t *testing.T) {
	in := DirectorInput{CharacterName: "Aria", Present: []string{"Torvin", "Sera"}, MayVoice: true}

	q := speakerQuestion(in)
	if !strings.Contains(q, "Usually nobody") {
		t.Errorf("the question does not bias towards silence:\n%s", q)
	}
	for _, name := range in.Present {
		if !strings.Contains(q, name) {
			t.Errorf("%q is not offered as a possible speaker:\n%s", name, q)
		}
	}

	// Asked-and-refused is worse than not asked: a question whose only correct answer is
	// "nobody" is one a small model will answer wrongly.
	in.MayVoice = false
	if q := speakerQuestion(in); q != "" {
		t.Errorf("the question was asked on a beat where nobody may answer:\n%s", q)
	}
	in.MayVoice, in.Present = true, nil
	if q := speakerQuestion(in); q != "" {
		t.Errorf("the question was asked with nobody in the room:\n%s", q)
	}
}

// The step is a third question beside the move, and the whole safety argument for it is that a
// scene with no plan gets exactly the prompt and grammar this agent has always sent. Every
// measurement in director_live_test.go and register_live_test.go rests on that.
func TestWithNoPlanTheDirectorIsUnchanged(t *testing.T) {
	allowed := []string{"a-quiet-moment", "make-them-choose"}
	in := DirectorInput{CharacterName: "Kess", Present: []string{"Torvin"}, Band: "none"}

	d := &Director{}
	bare := d.systemPrompt(in, allowed)
	if strings.Contains(bare, "step") {
		t.Errorf("a scene with no plan is asked about steps:\n%s", bare)
	}
	if g := DirectorGrammar(allowed, false, nil); strings.Contains(g, "step") {
		t.Errorf("a scene with no plan can emit a step:\n%s", g)
	}

	// And with a plan, both grow the field.
	planned := in
	planned.Intent = "The factor means to be paid."
	planned.Steps = []DirectorStep{{Handle: "s1", Who: "Sera Vane", Intent: "name a price"}}
	withPlan := d.systemPrompt(planned, allowed)
	for _, want := range []string{"The factor means to be paid.", "s1", "Sera Vane", "name a price", NoStepHandle} {
		if !strings.Contains(withPlan, want) {
			t.Errorf("the Director is not told %q:\n%s", want, withPlan)
		}
	}
}

// step is generated FIRST, before the move, so the move is chosen to serve the step rather than
// the step being chosen to explain the move. Key order in a grammar is generation order.
func TestTheStepIsGeneratedBeforeTheMove(t *testing.T) {
	steps := []DirectorStep{{Handle: "s1", Intent: "name a price"}}
	g := DirectorGrammar([]string{"a-quiet-moment"}, true, steps)
	stepAt := strings.Index(g, `\"step\"`)
	moveAt := strings.Index(g, `\"move\"`)
	if stepAt < 0 || moveAt < 0 {
		t.Fatalf("both fields should be in the root:\n%s", g)
	}
	if stepAt > moveAt {
		t.Errorf("the move is generated before the step it is meant to serve:\n%s", g)
	}
}

// "None of these" is a handle rather than the empty alternative, which is the finding this
// codebase has now made four times: "" is the cheapest continuation straight after a key.
func TestTheNoStepAnswerIsAHandle(t *testing.T) {
	steps := []DirectorStep{{Handle: "s1", Intent: "name a price"}}
	g := DirectorGrammar([]string{"a-quiet-moment"}, false, steps)
	if !strings.Contains(g, `"`+NoStepHandle+`"`) {
		t.Errorf("there is no handle for a beat that advances nothing:\n%s", g)
	}
	if strings.Contains(g, `step ::= "" |`) || strings.Contains(g, `| ""`) {
		t.Errorf("the step rule has an empty alternative:\n%s", g)
	}
}

// A handle nothing matches, and the no-step handle itself, both come back as no step at all.
func TestKnownStepRejectsWhatWasNotOffered(t *testing.T) {
	steps := []DirectorStep{{Handle: "s1"}, {Handle: "s2"}}
	if !knownStep(steps, "s2") {
		t.Error("a step that was offered did not resolve")
	}
	for _, handle := range []string{"", NoStepHandle, "s9", "S1", "stp_1"} {
		if knownStep(steps, handle) {
			t.Errorf("%q resolved to a step", handle)
		}
	}
}

// The step list says plainly that most beats advance nothing, for the reason the speaker
// question spends a paragraph arguing for silence: a model shown four intentions and asked
// which one this beat serves will always find one.
func TestTheStepListArguesForNone(t *testing.T) {
	got := stepList([]DirectorStep{{Handle: "s1", Who: "Sera Vane", Intent: "name a price"}})
	if !strings.Contains(got, NoStepHandle) {
		t.Error("the list does not offer the none handle")
	}
	if !strings.Contains(got, "most beats") {
		t.Errorf("the list does not argue for answering none:\n%s", got)
	}
	// A step with no actor is the world's, and says so rather than showing a blank.
	world := stepList([]DirectorStep{{Handle: "s1", Intent: "the tide turns"}})
	if !strings.Contains(world, "the world") {
		t.Errorf("a step nobody owns has no owner named:\n%s", world)
	}
	if stepList(nil) != "" {
		t.Error("a scene with no plan renders a step list anyway")
	}
}
