package prompt

import "testing"

// A name written with a capital is matched only where it is capitalised, since a name can be a
// common word too: in Spanish "mira" is "looks at", and Mira is a name.
func TestNamesNeedTheirCapital(t *testing.T) {
	for _, tc := range []struct {
		text, name string
		want       bool
	}{
		{"Odo mira a Aria.", "Mira", false},
		{"Mira mira hacia la ventana.", "Mira", true},
		{"MIRA, ESPERA.", "Mira", true},
		{"Mira's knife.", "Mira", true},
		{"Odorous fumes.", "Odo", false},
		{"Aria saluda a Ángel.", "Ángel", true},
		{"un ángel de piedra", "Ángel", false},
		{"the dockhand nods", "dockhand", true}, // a name written in lowercase matches any case
	} {
		if got := namedIn(tc.text, tc.name); got != tc.want {
			t.Errorf("namedIn(%q, %q) = %v, want %v", tc.text, tc.name, got, tc.want)
		}
		if got := nameRegexp(tc.name).MatchString(tc.text); got != tc.want {
			t.Errorf("nameRegexp(%q) on %q = %v, want %v", tc.name, tc.text, got, tc.want)
		}
	}
	if !wordIn("Se Aleja por el callejón", "se aleja") {
		t.Error("exit cues must ignore case")
	}
}
