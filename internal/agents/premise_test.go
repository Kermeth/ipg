package agents

import (
	"strings"
	"testing"
)

func TestPremiseFilesTheFourFields(t *testing.T) {
	got, err := ParsePremise(`{"name":"The Hollow Crown","character_name":"Kess Varr",` +
		`"brief":"The capital rots outward and the levy roads are no longer patrolled.",` +
		`"persona":"A sellsword working off a debt she never signed for."}`)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "The Hollow Crown" {
		t.Errorf("name = %q", got.Name)
	}
	if got.CharacterName != "Kess Varr" {
		t.Errorf("character name = %q", got.CharacterName)
	}
	if !strings.Contains(got.Brief, "levy roads") {
		t.Errorf("brief = %q", got.Brief)
	}
	if !strings.Contains(got.Persona, "sellsword") {
		t.Errorf("persona = %q", got.Persona)
	}
}

// Every key may be "", and it is the most important rule in the grammar: notes that say nothing
// about the player must have a way to say nothing. An invented name reads as authored, and the
// author is one click from pressing Create on it.
func TestPremiseKeepsEmptyFieldsEmpty(t *testing.T) {
	got, err := ParsePremise(`{"name":"Ashes of the Levy Road","character_name":"","brief":"The tolls have not been collected in two years.","persona":""}`)
	if err != nil {
		t.Fatal(err)
	}
	if got.CharacterName != "" || got.Persona != "" {
		t.Errorf("a blank character was filled in: %+v", got)
	}
	if got.Name == "" || got.Brief == "" {
		t.Errorf("the world half was lost: %+v", got)
	}
}

// The player character is a person, so the person rule applies: notes are full of descriptions
// and "a weary sellsword" must never become somebody's name. A refusal drops that one field and
// keeps the rest, because the form has a name box the author is already looking at.
func TestAPremiseRefusesADescriptionAsTheCharacterName(t *testing.T) {
	got, err := ParsePremise(`{"name":"The Hollow Crown","character_name":"a weary sellsword with a debt",` +
		`"brief":"The capital rots outward.","persona":"She owes the guild more than she can pay."}`)
	if err != nil {
		t.Fatal(err)
	}
	if got.CharacterName != "" {
		t.Errorf("a description became a name: %q", got.CharacterName)
	}
	if got.Name == "" || got.Brief == "" || got.Persona == "" {
		t.Errorf("one bad field took the good ones with it: %+v", got)
	}
}

// A truncated answer degrades key by key rather than failing outright, which is what closeJSON
// buys everywhere it is used. Four short keys make this unlikely; it costs one branch to be
// certain.
func TestATruncatedPremiseKeepsWhatArrived(t *testing.T) {
	got, err := ParsePremise(`{"name":"The Hollow Crown","character_name":"Kess Varr","brief":"The capital rots`)
	if err != nil {
		t.Fatalf("a truncated premise did not repair: %v", err)
	}
	if !got.Repaired {
		t.Error("the repair was not reported")
	}
	if got.Name != "The Hollow Crown" || got.CharacterName != "Kess Varr" {
		t.Errorf("the complete keys were lost to the incomplete one: %+v", got)
	}
}

// Garbage must still fail. closeJSON repairs truncation and nothing else — a repair that
// invented valid JSON out of nonsense would be far worse than a clean failure.
func TestNonsenseIsStillAnError(t *testing.T) {
	if _, err := ParsePremise("I would be delighted to help you name your campaign!"); err == nil {
		t.Error("prose parsed as a premise")
	}
}

// A campaign's title is not a place's and not a person's. It keeps its article, keeps its own
// casing, and refuses the same placeholders — a campaign called "Untitled" is the failure this
// whole family of validators exists to prevent.
func TestProposedCampaignName(t *testing.T) {
	for raw, want := range map[string]string{
		"The Hollow Crown":       "The Hollow Crown",
		"Ashes of the Levy Road": "Ashes of the Levy Road",
		// Casing is left alone past the first letter: title-casing a Spanish title produces a
		// headline in a language that does not write them that way.
		"las cenizas del camino": "Las cenizas del camino",
		"Untitled":               "",
		"campaign":               "",
		"TBD":                    "",
		"The Campaign":           "",
		"":                       "",
		// A sentence is not a title. The punctuation is the tell.
		"A grim campaign about a rotting kingdom, its guilds, and the roads between them": "",
	} {
		if got := ProposedCampaignName(raw); got != want {
			t.Errorf("ProposedCampaignName(%q) = %q, want %q", raw, got, want)
		}
	}
}

// The prompt says which half is missing rather than warning that either might be, because a
// blanket caution invites a model to treat both as thin.
//
// And it never tells the model to leave a field empty, in either branch. That is not a style
// preference: measured six ways, an instruction to blank SOME fields made a real model blank
// ALL of them, including the two it had notes for. The world-only case is handled by the
// grammar simply not having the character keys in it.
func TestThePremisePromptNamesTheMissingHalf(t *testing.T) {
	noCharacter := (&Premiser{}).systemPrompt(PremiseInput{WorldNotes: "A rotting kingdom."})
	if !strings.Contains(noCharacter, "cover the world only") {
		t.Errorf("the missing character was not called out:\n%s", noCharacter)
	}
	noWorld := (&Premiser{}).systemPrompt(PremiseInput{CharacterNotes: "A sellsword named Kess."})
	if !strings.Contains(noWorld, "cover the player character only") {
		t.Errorf("the missing world was not called out:\n%s", noWorld)
	}
	both := (&Premiser{}).systemPrompt(PremiseInput{
		WorldNotes: "A rotting kingdom.", CharacterNotes: "A sellsword named Kess.",
	})
	if strings.Contains(both, "These notes cover") {
		t.Errorf("a complete form was told something was missing:\n%s", both)
	}
	// No branch may tell it to blank anything. This is the one that regressed twice.
	for _, prompt := range []string{noCharacter, noWorld} {
		if strings.Contains(prompt, `as ""`) || strings.Contains(prompt, "Leave ") {
			t.Errorf("a branch instructs the model to blank a field:\n%s", prompt)
		}
	}
}

// The grammar a call is answered in depends on what was written. A form with no character notes
// gets one with no character keys, because telling the model to leave them empty demonstrably
// makes it empty everything.
func TestTheWorldOnlyGrammarHasNoCharacterKeys(t *testing.T) {
	worldOnly := premiseGrammarFor(PremiseInput{WorldNotes: "A rotting kingdom."})
	for _, key := range []string{"character_name", "persona"} {
		if strings.Contains(worldOnly, key) {
			t.Errorf("the world-only grammar can still emit %q:\n%s", key, worldOnly)
		}
	}
	full := premiseGrammarFor(PremiseInput{
		WorldNotes: "A rotting kingdom.", CharacterNotes: "A sellsword named Kess.",
	})
	for _, key := range []string{"character_name", "persona"} {
		if !strings.Contains(full, key) {
			t.Errorf("the full grammar lost %q:\n%s", key, full)
		}
	}

	// The title is generated LAST in both, and it is the one field that cannot come back empty.
	// Asked for first it did exactly that, twelve times out of twelve: a title compresses the
	// premise, so the premise has to have been written before it.
	for _, g := range []string{worldOnly, full} {
		if strings.Index(g, `name\":`) < strings.Index(g, `brief\":`) {
			t.Errorf("the title is generated before the premise it compresses:\n%s", g)
		}
		if strings.Contains(g, `title   ::= "\"\""`) {
			t.Errorf("the title can be emitted empty:\n%s", g)
		}
	}
}

// The two sets of notes reach the model LABELLED. Unlabelled, a paragraph about a rain-soaked
// city and a paragraph about a sellsword read as one description, and the sellsword's home town
// becomes the campaign's premise.
func TestBothSetsOfNotesAreLabelled(t *testing.T) {
	msg := PremiseInput{
		WorldNotes:     "The guilds rule the capital.",
		CharacterNotes: "Kess owes them money.",
	}.userMessage()

	for _, want := range []string{
		"## Notes about the world", "The guilds rule the capital.",
		"## Notes about the player character", "Kess owes them money.",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("the user message is missing %q:\n%s", want, msg)
		}
	}
}
