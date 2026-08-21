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
		Present:       []string{"Torvin"},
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
