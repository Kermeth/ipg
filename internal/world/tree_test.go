package world

import (
	"slices"
	"testing"
)

func TestTree(t *testing.T) {
	tr := Tree{"bar": "tavern", "tavern": "city", "castle": "city", "city": "", "village": ""}
	if got := tr.Chain("bar"); !slices.Equal(got, []string{"bar", "tavern", "city"}) {
		t.Errorf("chain = %v", got)
	}
	if tr.Root("bar") != "city" || tr.Root("village") != "village" || tr.Root("") != "" {
		t.Error("wrong roots")
	}
	if !tr.Holds("city", "bar") || !tr.Holds("bar", "bar") || tr.Holds("bar", "city") {
		t.Error("wrong holds")
	}
	for _, c := range []struct {
		a, b, x, y string
		ok         bool
	}{
		{"bar", "castle", "tavern", "castle", true},
		{"bar", "village", "city", "village", true},
		{"tavern", "castle", "tavern", "castle", true},
		{"bar", "city", "", "", false},
		{"bar", "bar", "", "", false},
	} {
		if x, y, ok := tr.Lift(c.a, c.b); x != c.x || y != c.y || ok != c.ok {
			t.Errorf("Lift(%s, %s) = %q %q %v", c.a, c.b, x, y, ok)
		}
	}
	loop := Tree{"a": "b", "b": "a"}
	if got := loop.Chain("a"); len(got) != 2 {
		t.Errorf("a loop gives %v", got)
	}
}

// A deep room is reached only through its neighbours: the way in is an ordinary edge.
func TestDistanceAcrossLevels(t *testing.T) {
	edges := []Edge{{"dungeon", "village", 60}, {"dungeon", "room1", 1}, {"room1", "room2", 2}, {"room2", "room3", 5}}
	if d := Distance("village", "room3", edges); d != 68 {
		t.Errorf("village to room3 = %d", d)
	}
}
