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

// A whole-name test finds "Sera Vane" in the roster and never in the dialogue, because nobody
// in a scene calls her that. A rule keyed on being named would then fire for one-word names and
// for nobody else, which is a rule that looks like it works.
func TestAPersonIsNamedByEitherHalfOfTheirName(t *testing.T) {
	for _, tc := range []struct {
		prose, name string
		want        bool
	}{
		{`"Tell the truth, Sera, how much did they pay you?"`, "Sera Vane", true},
		{`"Vane sold us out and you know it."`, "Sera Vane", true},
		{"*He will not look at Sera Vane.*", "Sera Vane", true},
		{"*He sets the tongs down and says nothing.*", "Sera Vane", false},
		// Articles are stripped first, so the article itself is never the part that matches.
		{"*He watches the warden's hands.*", "The Warden", true},
		{"*The door is shut and the room is quiet.*", "The Warden", false},
		// Too short to stand alone: a three-letter part is a word before it is a name.
		{"*He taps the tin cup twice.*", "Tin Marrow", false},
		// The bounded match still holds inside a part, so Kes does not find Kessler.
		{"*Kessler leans back.*", "Kes Ardhu", false},
	} {
		if got := MentionsPerson(tc.prose, tc.name); got != tc.want {
			t.Errorf("MentionsPerson(%q, %q) = %v, want %v", tc.prose, tc.name, got, tc.want)
		}
	}
}
