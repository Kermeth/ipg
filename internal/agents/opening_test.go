package agents

import (
	"strings"
	"testing"

	"ipg/internal/rules"
)

func TestOpeningPromptNamesThePlayerAndCarriesWhatSurvived(t *testing.T) {
	n := NewNarrator(nil)
	got := n.openingPrompt(OpeningInput{
		NarrativeLang: "es",
		Canon:         "The world is on the verge of apocalypse.",
		Brief:         "A crown without a head.",
		StorySoFar:    "- Trancos left the city.",
		LastScene:     "Trancos cornered the man who had been following him.",
		CharacterName: "Trancos",
		Persona:       "A ranger with a debt.",
		Tags:          []rules.Tag{{Slug: "wounded", Label: "herido", Polarity: -1}},
		Present:       []Presence{{Name: "Torvin", Tags: []rules.Tag{{Slug: "wounded", Label: "wounded", Polarity: -1}}}},
	})

	// A wound does not heal because a scene ended, and an opening that describes someone
	// unhurt contradicts the sheet on the very next line.
	if !strings.Contains(got, "-herido") {
		t.Errorf("tags missing from the opening prompt:\n%s", got)
	}
	// Naming the player rather than saying "them" is load-bearing everywhere, and most of all
	// here: there is no transcript yet, so a pronoun has nothing to attach to.
	if strings.Count(got, "Trancos") < 2 {
		t.Errorf("the player is not named often enough:\n%s", got)
	}
	if !strings.Contains(got, "Torvin") {
		t.Errorf("who is still around is missing:\n%s", got)
	}
	if !strings.Contains(got, "Trancos cornered the man") {
		t.Errorf("the scene that just ended is missing:\n%s", got)
	}
	// The directive trails, where a small model weights it most.
	if !strings.HasSuffix(strings.TrimSpace(got), languageDirective("es")) {
		t.Errorf("language directive is not last:\n%s", got)
	}
}

func TestOpeningPromptWithNobodyElsePresent(t *testing.T) {
	got := NewNarrator(nil).openingPrompt(OpeningInput{CharacterName: "Trancos"})
	if !strings.Contains(got, "No one else is with Trancos.") {
		t.Errorf("solitude not stated:\n%s", got)
	}
}

func TestSceneTitleIsHeldToAHeadline(t *testing.T) {
	long := "The Long And Winding Account Of What Happened In The Tavern That Night"
	if got := trimTitle(long); len(strings.Fields(got)) != 8 {
		t.Errorf("trimTitle(%q) = %q", long, got)
	}
	// A model told "no punctuation at the end" will still sometimes add it.
	if got := trimTitle("  A Quiet Word.  "); got != "A Quiet Word" {
		t.Errorf("trimTitle = %q", got)
	}
	if got := trimTitle(""); got != "" {
		t.Errorf("trimTitle(\"\") = %q", got)
	}
}

// A scene opening is where continuity is most easily lost: the transcript has just been
// cleared, so nothing else in the prompt remembers who was hurt when the last scene ended.
func TestOpeningCarriesEveryonesState(t *testing.T) {
	got := (&Narrator{}).openingPrompt(OpeningInput{
		CharacterName: "Trancos",
		Tags:          []rules.Tag{{Slug: "exhausted", Label: "exhausted", Polarity: -1}},
		Present: []Presence{
			{Name: "Torvin", Tags: []rules.Tag{
				{Slug: "wounded", Label: "wounded", Polarity: -1},
				{Slug: "armed", Label: "armed", Polarity: 1},
			}},
			{Name: "Mira"},
		},
	})

	// Each person's state travels with their name, not as a separate list nobody can attach.
	for _, want := range []string{
		"Torvin — -wounded, +armed",
		"Mira — nothing marking them",
		"-exhausted",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("opening prompt missing %q:\n%s", want, got)
		}
	}
	// The player's own state is attributed by name, since "them" collides with the "you" of
	// the instructions.
	if !strings.Contains(got, "Still affecting Trancos") {
		t.Errorf("the player's conditions are not attributed to them:\n%s", got)
	}
	// And the instruction to show it rather than list it, since a model handed a tag list will
	// otherwise recite one.
	if !strings.Contains(got, "do not name them as game terms") {
		t.Errorf("nothing tells it to show the state rather than list it:\n%s", got)
	}
	// Still optional: the cast is not obliged to follow the player into the next scene.
	if !strings.Contains(got, "may still be nearby") {
		t.Errorf("the cast was forced into the scene:\n%s", got)
	}
}

// The gear block has to actually reach this prompt, which is the first thing to rule out when
// a live measurement reports that it changed nothing.
func TestOpeningPromptCarriesTheGearBlock(t *testing.T) {
	n := &Narrator{}
	got := n.openingPrompt(OpeningInput{
		CharacterName: "Kess",
		Gear: GearBlock("Kess", []CarriedItem{
			{Name: "a mail shirt", States: []rules.Tag{{Slug: "broken", Label: "broken"}}},
		}),
	})
	if !strings.Contains(got, "a mail shirt") {
		t.Errorf("the gear never reached the opening prompt:\n%s", got)
	}
	if !strings.Contains(got, "does not work as it should") {
		t.Errorf("the damage line is missing from the opening prompt:\n%s", got)
	}
	// And carrying nothing leaves the prompt as it was before items existed.
	bare := n.openingPrompt(OpeningInput{CharacterName: "Kess"})
	if strings.Contains(bare, "has to hand") {
		t.Errorf("an empty inventory produced a section:\n%s", bare)
	}
}

// The pace reaches the one prompt that needs it, and leaves the others exactly as they were.
//
// PaceEven must render to nothing at all: every measurement recorded on this prompt — the gear
// arms, the person arms — was taken without this clause, and an opening that acquired a
// sentence would quietly invalidate them.
func TestThePaceRuleIsAbsentFromAnOrdinaryOpening(t *testing.T) {
	in := OpeningInput{CharacterName: "Aria", Canon: "- [tone] Grim"}
	base := NewNarrator(nil).openingPrompt(in)

	in.Pace = PaceEven
	if got := NewNarrator(nil).openingPrompt(in); got != base {
		t.Errorf("an even pace changed the opening prompt:\n%s", got)
	}
	// So does an unrecognised one, which is what makes migration 023's hardcoded default
	// harmless if it ever drifts from the Go vocabulary.
	in.Pace = "loud"
	if got := NewNarrator(nil).openingPrompt(in); got != base {
		t.Errorf("an unknown pace changed the opening prompt:\n%s", got)
	}
}

// And the two that are not even each say their own thing, in the position that was measured to
// matter: last of the content, under the prohibition it argues with.
func TestAPressingOpeningNamesTheRuleItOverrides(t *testing.T) {
	in := OpeningInput{CharacterName: "Aria", Pace: PacePressing}
	got := NewNarrator(nil).openingPrompt(in)

	// The clause it lifts is several paragraphs above it and is quoted rather than merely
	// contradicted, so a model reading top to bottom meets the exception attached to the rule.
	if !strings.Contains(got, "not springing a disaster") {
		t.Errorf("the pressing arm does not name the line it overrides:\n%s", got)
	}
	// The three prohibitions that survive at every pace. An opening that resolves something,
	// rolls, or decides what the player does is the defect openingSystem exists to prevent,
	// and lifting one clause must not lift those.
	for _, keep := range []string{"do not resolve it", "do not roll", "decision about it"} {
		if !strings.Contains(got, keep) {
			t.Errorf("the pressing arm dropped %q:\n%s", keep, got)
		}
	}
	// It sits after the cast and before the format directive: the OutcomeBlock position.
	if strings.Index(got, "opens in MOTION") < strings.Index(got, "## Others") {
		t.Error("the pace rule was rendered above the situation blocks, not below them")
	}

	// Calm asks for something rather than forbidding something. openingSystem already bans
	// disasters, so restating the ban would buy nothing — "nothing happens" is not a thing a
	// model can write, which is the pressure block's finding one prompt over.
	in.Pace = PaceCalm
	calm := NewNarrator(nil).openingPrompt(in)
	if !strings.Contains(calm, "BREATH") {
		t.Errorf("the calm arm is missing:\n%s", calm)
	}
	if strings.Contains(calm, "not springing a disaster") {
		t.Error("the calm arm quotes an override it does not make")
	}
}

// A threat with no body opens exactly as every threat opened before app/embody.go existed: a
// name and a line of prose. The negative assertion is the point — a flood and a deadline are
// threats and neither is in the cast, so nothing may be added for them.
func TestABodilessArrivalOpensAsItAlwaysDid(t *testing.T) {
	arrival := Arrival{Name: "The Rising Flood", Detail: "The lower levels are gone."}
	if arrival.HasBody() {
		t.Fatal("an arrival with no persona reported a body")
	}
	if got := arrivalBody(arrival); got != "" {
		t.Errorf("arrivalBody added %q to a threat that is not a person", got)
	}
	rule := openingPaceRule(PaceEven, "Kyros", arrival)
	if !strings.Contains(rule, "The Rising Flood") || !strings.Contains(rule, "lower levels") {
		t.Errorf("the standing arrival clause changed: %q", rule)
	}
}

// What an arriving BODY adds to the opening, and — the half that matters — what it fences.
//
// The strengths go in plainly, because they are what a person in the room would see. The
// weakness goes in under a prohibition, because a beat that introduces a monster by saying
// which blow will kill it has spent the discovery permanently and no later turn can put it
// back. Both are named as slugs and both carry openingSystem's standing ban on game terms.
func TestAnArrivingBodyShowsItsStrengthsAndFencesItsWeakness(t *testing.T) {
	arrival := Arrival{
		Name:    "Serpent Lord",
		Detail:  "It takes the delta villages one by one.",
		Persona: "A coiled thing the length of a barge, scales black with river silt",
		Strengths: []rules.Tag{
			{Slug: "huge", Polarity: 1},
			{Slug: "thick-hided", Polarity: 1},
		},
		Weakness: []rules.Tag{{Slug: "cold-blooded", Polarity: -1}},
	}
	if !arrival.HasBody() {
		t.Fatal("a persona did not read as a body")
	}
	rule := openingPaceRule(PacePressing, "Kyros", arrival)

	for _, want := range []string{
		"Serpent Lord", "delta villages", "A coiled thing", "huge", "thick-hided",
		"cold-blooded",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf("the opening prompt is missing %q", want)
		}
	}
	// The strengths are shown, never named.
	if !strings.Contains(rule, "SHOW and never to name") {
		t.Error("the strengths reached the prompt with no ban on naming them")
	}
	// And the weakness is fenced three ways, because one clause is not enough for a model that
	// has just been handed the answer.
	for _, want := range []string{
		"Do NOT say it is a weakness", "do not name it", "for the player to find",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf("the weakness is missing its fence: %q", want)
		}
	}

	// No signs. renderTags puts "(+1)" on everything everywhere else, and a number in front of
	// a paragraph is an invitation to put the number in the paragraph.
	if strings.Contains(rule, "(+1)") || strings.Contains(rule, "(-1)") {
		t.Error("a polarity reached the Narrator's prompt")
	}
}

// The body rides on the ARRIVAL arm, which outranks the pace, so a calm or even pace cannot
// silently drop it. A clock that filled and was not narrated is a clock that filled for nothing.
func TestAnArrivingBodySurvivesEveryPace(t *testing.T) {
	arrival := Arrival{
		Name: "Serpent Lord", Persona: "A coiled thing.",
		Weakness: []rules.Tag{{Slug: "cold-blooded", Polarity: -1}},
	}
	for _, pace := range ValidPaces() {
		rule := openingPaceRule(pace, "Kyros", arrival)
		if !strings.Contains(rule, "A coiled thing.") {
			t.Errorf("pace %q dropped the body", pace)
		}
		if !strings.Contains(rule, "has ARRIVED") {
			t.Errorf("pace %q dropped the arrival itself", pace)
		}
	}
}
