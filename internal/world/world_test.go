package world

import "testing"

func TestClock(t *testing.T) {
	cases := []struct {
		min   int
		start string
		want  string
	}{
		{480, "", "Day 1, 08:00 (morning)"},
		{MinutesPerDay + 14*60 + 20, "", "Day 2, 14:20 (afternoon)"},
		{2*MinutesPerDay + 23*60, "", "Day 3, 23:00 (night)"},
		{MinutesPerDay + 14*60 + 20, "1892-03-13", "Monday 14 March 1892, 14:20 (afternoon)"},
		{-5, "", "Day 1, 00:00 (night)"},
		{6 * 60, "not a date", "Day 1, 06:00 (dawn)"},
	}
	for _, c := range cases {
		if got := At(c.min, c.start).String(); got != c.want {
			t.Errorf("At(%d, %q) = %q, want %q", c.min, c.start, got, c.want)
		}
	}
	if c := At(MinutesPerDay, "2024-02-28"); c.Date != "2024-02-29" || c.Day != 2 {
		t.Errorf("leap day: %+v", c)
	}
	if _, err := ParseDate("2024-13-01"); err == nil {
		t.Error("month 13 accepted")
	}
}

func TestDuration(t *testing.T) {
	for m, want := range map[int]string{
		0: "no time", 1: "1 minute", 10: "10 minutes", 60: "1 hour", 90: "1 hour 30 minutes",
		MinutesPerDay + 125: "1 day 2 hours", 2 * MinutesPerDay: "2 days",
	} {
		if got := Duration(m); got != want {
			t.Errorf("Duration(%d) = %q, want %q", m, got, want)
		}
	}
}

func TestDistances(t *testing.T) {
	// a-b 10, b-c 10, a-c 30: the way through b is quicker. d is cut off.
	edges := []Edge{{"a", "b", 10}, {"b", "c", 10}, {"a", "c", 30}, {"d", "d", 5}}
	if got := Distance("a", "c", edges); got != 20 {
		t.Errorf("a->c = %d", got)
	}
	if got := Distance("c", "a", edges); got != 20 {
		t.Errorf("undirected c->a = %d", got)
	}
	if got := Distance("a", "d", edges); got != Unreachable {
		t.Errorf("a->d = %d", got)
	}
	if got := Distance("a", "a", edges); got != 0 {
		t.Errorf("a->a = %d", got)
	}
	n := Neighbours("a", edges)
	if len(n) != 2 || n[0].ID != "b" || n[1].ID != "c" {
		t.Errorf("neighbours = %+v", n)
	}
}

func TestPlace(t *testing.T) {
	// Out from the middle in its direction when nothing near it is on the map.
	p := Place("sw", nil, nil, nil, "gludio")
	if p.X >= MapWidth/2 || p.Y <= MapHeight/2 {
		t.Errorf("sw placed at %+v", p)
	}
	// Beside its neighbours, and clear of what is there.
	a, b := Point{300, 300}, Point{340, 300}
	p = Place("", []Point{a, b}, nil, []Point{a, b}, "x")
	if d := nearest(p, []Point{a, b}); d < minGap || nearest(p, []Point{{320, 300}}) > 200 {
		t.Errorf("near placed at %+v (gap %.0f)", p, d)
	}
	// The same key lands in the same spot; it stays on the canvas.
	if Place("", nil, &Point{990, 630}, nil, "k") != Place("", nil, &Point{990, 630}, nil, "k") {
		t.Error("not deterministic")
	}
	if q := Place("e", []Point{{980, 600}}, nil, nil, "edge"); q.X > MapWidth-mapMargin || q.Y > MapHeight-mapMargin {
		t.Errorf("off the canvas: %+v", q)
	}
}
