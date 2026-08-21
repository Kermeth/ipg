package agents

import "testing"

func TestProposedNameAcceptsPlausiblePeople(t *testing.T) {
	// Articles come off so "the bandit" and "Bandit" are one character, not two, and casing
	// is normalised for the same reason: the referee echoes whatever the player wrote.
	for answer, want := range map[string]string{
		"bandit":              "Bandit",
		"the bandit":          "Bandit",
		"The Bandit":          "Bandit",
		"  a  bandit  ":       "Bandit",
		"el bandido":          "Bandido",
		"Torvin":              "Torvin",
		"torvin blackhand":    "Torvin Blackhand",
		"the tavern keeper":   "Tavern Keeper",
		"d'Arcy":              "d'Arcy",
		"McRae":               "McRae",
		"Torvin of the Forge": "Torvin Of The Forge",
	} {
		if got := ProposedName(answer); got != want {
			t.Errorf("ProposedName(%q) = %q, want %q", answer, got, want)
		}
	}
}

// The only thing between an agent's free text and a permanent row in the cast. What it lets
// through does not crash anything — it accumulates, one character called "none" at a time.
func TestProposedNameRejectsWhatIsNotAPerson(t *testing.T) {
	for _, answer := range []string{
		"",
		" ",
		"none", "nobody", "no one", "nothing", "unknown", "n/a",
		"nadie", "ninguno", "nada",
		"target", "actor", "player", "scene",
		"x",   // too short to be anyone
		"the", // an article and nothing else
		"the bandit's sword arm, which is bleeding heavily", // a description
		"a very long name that simply keeps going and going past any sensible limit",
		"the man who was standing by the door earlier", // too many words
		"42",     // an id or a count
		"<none>", // punctuation a name would not contain
		"bandit; torvin",
	} {
		if got := ProposedName(answer); got != "" {
			t.Errorf("ProposedName(%q) = %q, want it refused", answer, got)
		}
	}
}

func TestSameNameIgnoresArticlesAndCase(t *testing.T) {
	same := [][2]string{
		{"the bandit", "Bandit"},
		{"Bandit", "bandit"},
		{"  the  Bandit ", "the bandit"},
		{"el bandido", "Bandido"},
	}
	for _, pair := range same {
		if !SameName(pair[0], pair[1]) {
			t.Errorf("SameName(%q, %q) = false, want true", pair[0], pair[1])
		}
	}

	if SameName("Torvin", "Mira") {
		t.Error("two different people matched")
	}
	// A walk-on named for a role must not collide with a person who happens to be one.
	if SameName("the bandit", "Bandit King") {
		t.Error("a longer name matched a shorter one")
	}
}

// An absence with a word after it. "Nobody Here" is two words, so the whole-phrase lookup in
// notAName missed it, and a live test caught a character called Nobody Here answering the
// player. The narrower first-word check must not cost a real name.
func TestAnAbsenceWithAWordAfterItIsStillAnAbsence(t *testing.T) {
	for _, absent := range []string{
		"Nobody Here", "No one there", "Nothing at all", "Unknown Figure",
		"Nadie aqui", "Ninguno de ellos",
	} {
		if got := ProposedName(absent); got != "" {
			t.Errorf("ProposedName(%q) = %q, want it refused", absent, got)
		}
	}
	// Narrow on purpose: a name may legitimately open with a word that alone means a
	// placeholder.
	for _, real := range []string{"Air Marshal Voss", "Player Two", "Target Vane", "Ground Captain"} {
		if got := ProposedName(real); got == "" {
			t.Errorf("ProposedName(%q) was refused; it is a person", real)
		}
	}
}
