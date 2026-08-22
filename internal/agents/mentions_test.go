package agents

import "testing"

// The naive substring test finds "Kes" inside "Kessler" and puts the wrong person in the
// room — which then reaches the Narrator as someone with wants, standing in a scene they
// were never in.
func TestMentionsNeedsAWholeName(t *testing.T) {
	cases := []struct {
		text, name string
		want       bool
	}{
		{"Kes steps back from the fire.", "Kes", true},
		{"Kessler steps back from the fire.", "Kes", false},
		{"The smith glances at Kes.", "Kes", true},
		{`"Kes," he says, "put it down."`, "Kes", true},
		{"Kes's hand closes on the hilt.", "Kes", true},
		{"unkes", "Kes", false},
		{"Torvin and Sera Vane argue.", "Sera Vane", true},
		{"Torvin and Sera argue.", "Sera Vane", false},
		{"nothing here", "Kes", false},
		{"Kes", "", false},
	}

	for _, c := range cases {
		if got := Mentions(c.text, c.name); got != c.want {
			t.Errorf("Mentions(%q, %q) = %v, want %v", c.text, c.name, got, c.want)
		}
	}
}

// Matching follows SameName: case and a leading article must not decide whether someone is
// in the scene, because the cast and the prose will not agree on either.
func TestMentionsIgnoresCaseAndArticles(t *testing.T) {
	if !Mentions("the warden bars the door", "The Warden") {
		t.Error("an article and a capital hid the character")
	}
	if !Mentions("A shape moves: TORVIN.", "Torvin") {
		t.Error("shouting hid the character")
	}
}
