package prompt

import "testing"

func TestMatchPlace(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{"The Old Mill", "old mill.", true},
		{"The Old Mill", "Abandoned Mill", true},
		{"Rusty Anchor", "The Rusty Anchor Inn", true},
		{"Silver Fox Tavern", "Silver Fox Inn", true},
		{"The tavern", "Rusty Anchor Inn", true},
		{"Whispering Woods", "The Whispering Forest", true},
		{"Miller's Rest", "Millers Rest", true},
		{"Ravenholm", "Ravenholme", true},
		{"Taberna del Ancla", "La Posada del Ancla", true},
		{"El molino viejo", "Molino abandonado", true},
		{"Sotano", "El Sótano", true},

		{"North Gate", "South Gate", false},
		{"Market Square", "Town Square", false},
		{"The Mill", "Mill Cellar", false},
		{"Giran", "The Docks of Giran", false},
		{"Durnhal", "Ruinas de Durnhal", false},
		{"Old Bridge", "New Bridge", false},
		{"Warehouse 1", "Warehouse 2", false},
		{"Pier", "Pier 2", false},
		{"Silver Fox Inn", "Rusty Anchor Inn", false},
		{"El molino", "El sótano del molino", false},
		{"", "The Mill", false},
		{"...", "", false},
	} {
		for _, p := range [][2]string{{tc.a, tc.b}, {tc.b, tc.a}} {
			if got := MatchPlace(p[0], []string{p[1]}) == 0; got != tc.same {
				t.Errorf("%q and %q: same = %v, want %v", p[0], p[1], got, tc.same)
			}
		}
	}
	if i := MatchPlace("Old Mill", []string{"Abandoned Mill", "The Old Mill"}); i != 1 {
		t.Errorf("the same name should win over a close one, got %d", i)
	}
}
