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
