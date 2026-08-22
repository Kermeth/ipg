package agents

import "testing"

// The whole reason these exist separately from ProposedName: it refuses descriptions, and an
// item IS one. Reusing it would have thrown away every correct answer.
func TestAnItemIsAllowedToBeADescription(t *testing.T) {
	for _, raw := range []string{
		"a rusted iron key",
		"the Ledger of the Copper Kettle",
		"half-empty flask of lamp oil",
		"Torvin's hammer",
		"three days' rations",
	} {
		if got := ProposedItemName(raw); got == "" {
			t.Errorf("ProposedItemName(%q) refused a good item name", raw)
		}
	}

	// And the article stays, because "rusted iron key" is not what anyone says.
	if got := ProposedItemName("a rusted iron key"); got != "a rusted iron key" {
		t.Errorf("ProposedItemName kept %q, want the article and the casing intact", got)
	}
	// ProposedName, meanwhile, would have taken it apart — which is correct for a character
	// and wrong here. Pinned so the two cannot be quietly merged later.
	if ProposedName("a rusted iron key") == ProposedItemName("a rusted iron key") {
		t.Error("the character validator and the item validator now agree; one of them is wrong")
	}
}

// A place keeps its article: the sign outside says The Drowned Crow.
func TestAPlaceKeepsItsArticleAndGetsTitleCased(t *testing.T) {
	cases := map[string]string{
		"the drowned crow":     "The Drowned Crow",
		"The Drowned Crow":     "The Drowned Crow",
		"harbour customs shed": "Harbour Customs Shed",
		"St. Aldric's Gate":    "St. Aldric's Gate",
	}
	for raw, want := range cases {
		if got := ProposedPlaceName(raw); got != want {
			t.Errorf("ProposedPlaceName(%q) = %q, want %q", raw, got, want)
		}
	}
}

// An objective is a phrase with a verb in it, so it is allowed to be longer and must not be
// title-cased into a headline.
func TestAnObjectiveIsAPhraseNotAName(t *testing.T) {
	got := ProposedObjectiveTitle("recover the harbour ledger before the audit")
	want := "Recover the harbour ledger before the audit"
	if got != want {
		t.Errorf("ProposedObjectiveTitle = %q, want %q", got, want)
	}
	// Six words is the cap for a place and an item; an objective needs the room.
	if ProposedPlaceName("recover the harbour ledger before the audit") != "" {
		t.Error("a six-word phrase was accepted as a place name")
	}
}

// The failure these guard against is not a crash. It is a campaign that slowly fills with a
// place called "none", an item called "the item" and an objective called "TBD".
func TestPlaceholdersAreRefusedByEveryValidator(t *testing.T) {
	empty := []string{
		"", "  ", ".", "none", "None.", "the item", "an object", "unknown",
		"TBD", "n/a", "the place", "location", "objective", "goal", "123", "42",
		"nada", "el objeto", "desconocido",
	}
	for _, raw := range empty {
		if got := ProposedPlaceName(raw); got != "" {
			t.Errorf("ProposedPlaceName(%q) = %q, want refusal", raw, got)
		}
		if got := ProposedItemName(raw); got != "" {
			t.Errorf("ProposedItemName(%q) = %q, want refusal", raw, got)
		}
		if got := ProposedObjectiveTitle(raw); got != "" {
			t.Errorf("ProposedObjectiveTitle(%q) = %q, want refusal", raw, got)
		}
	}
}

// A model that has written around the answer instead of writing it — a list, an explanation,
// a hedge — is recognisable by its punctuation, and none of it belongs in a stored name.
func TestWritingAroundTheAnswerIsRefused(t *testing.T) {
	for _, raw := range []string{
		"The Drowned Crow, a tavern",
		"Place: the harbour",
		`"The Drowned Crow"`,
		"the key (rusted)",
		"a key / a lockpick",
		"The Drowned Crow; also the docks",
		"Perhaps the harbour? Hard to say.",
	} {
		if got := ProposedPlaceName(raw); got != "" {
			t.Errorf("ProposedPlaceName(%q) = %q, want refusal", raw, got)
		}
		if got := ProposedItemName(raw); got != "" {
			t.Errorf("ProposedItemName(%q) = %q, want refusal", raw, got)
		}
	}
}

// A single trailing full stop is a model finishing a sentence nobody asked for, and throwing
// away a good answer over it would be strictness with no benefit.
func TestOneTrailingFullStopIsForgiven(t *testing.T) {
	if got := ProposedPlaceName("The Drowned Crow."); got != "The Drowned Crow" {
		t.Errorf("got %q", got)
	}
	if got := ProposedItemName("a rusted iron key."); got != "a rusted iron key" {
		t.Errorf("got %q", got)
	}
	if got := ProposedObjectiveTitle("Recover the ledger."); got != "Recover the ledger" {
		t.Errorf("got %q", got)
	}
}

// Length is the cheap first filter: a model writing prose runs past it in one sentence.
func TestAnAnswerThatBecameASentenceIsRefused(t *testing.T) {
	sentence := "The tavern by the harbour where the players first met the factor and her clerk"
	if got := ProposedPlaceName(sentence); got != "" {
		t.Errorf("ProposedPlaceName accepted a sentence: %q", got)
	}
	if got := ProposedItemName(sentence); got != "" {
		t.Errorf("ProposedItemName accepted a sentence: %q", got)
	}
	if got := ProposedObjectiveTitle(sentence); got != "" {
		t.Errorf("ProposedObjectiveTitle accepted a sentence: %q", got)
	}
}
