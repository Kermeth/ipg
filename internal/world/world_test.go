package world

import (
	"math"
	"testing"
)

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

func TestLayout(t *testing.T) {
	// A crowded map: a dozen places piled in the middle, a chain of ways, a few loose ones.
	names := []string{"Gludio", "Ruins of Despair", "Talking Island", "Elven Ruins", "Dion",
		"Fields of Massacre", "Execution Grounds", "Orc Village", "Imperial Tomb", "Giant's Cave",
		"Faeron", "Hot Springs", "Hot Springs"}
	nodes := make([]LayoutNode, len(names))
	for i, n := range names {
		nodes[i] = LayoutNode{X: 500 + float64(i%3)*10, Y: 320 + float64(i%2)*10, Label: LabelWidth(n)}
	}
	edges := []LayoutEdge{{0, 1, 30}, {0, 2, 120}, {2, 3, 120}, {4, 5, 60}, {4, 6, 30}, {7, 8, 720}}
	p := Layout(nodes, edges)
	if q := Layout(nodes, edges); q[3] != p[3] || q[11] != p[11] {
		t.Error("not deterministic")
	}
	// No two places or names overlap.
	for i := range p {
		hi, ti, bi := box(nodes[i])
		for j := i + 1; j < len(p); j++ {
			hj, tj, bj := box(nodes[j])
			ox := hi + hj - 2 - math.Abs(p[i].X-p[j].X)
			oy := math.Min(p[i].Y+bi, p[j].Y+bj) - math.Max(p[i].Y+ti, p[j].Y+tj) - 2
			if ox > 0 && oy > 0 {
				t.Errorf("%s at %+v overlaps %s at %+v", names[i], p[i], names[j], p[j])
			}
		}
	}
	// Ways keep their places near each other, longer journeys further apart.
	d := func(a, b int) float64 { return math.Hypot(p[a].X-p[b].X, p[a].Y-p[b].Y) }
	for _, e := range edges {
		if got := d(e.A, e.B); got > 2.5*wayLength(e.Minutes) {
			t.Errorf("%s-%s %.0f apart, want about %.0f", names[e.A], names[e.B], got, wayLength(e.Minutes))
		}
	}
	// It fits on the canvas when it can.
	for i, q := range p {
		if q.X < 0 || q.Y < 0 || q.X > MapWidth || q.Y > MapHeight {
			t.Errorf("%s off the canvas at %+v", names[i], q)
		}
	}
	if len(Layout(nil, nil)) != 0 || len(Layout([]LayoutNode{{X: 3, Y: 4}}, nil)) != 1 {
		t.Error("small maps")
	}
}

func TestCompassReadsTheMapAsDrawn(t *testing.T) {
	for _, c := range []struct {
		x, y float64
		want string
	}{{0, -100, "north"}, {100, -100, "north-east"}, {100, 0, "east"}, {0, 100, "south"}, {-100, 90, "south-west"}, {-100, 0, "west"}, {5, 5, ""}} {
		if got := Compass(0, 0, c.x, c.y); got != c.want {
			t.Errorf("Compass to (%v, %v) = %q, want %q", c.x, c.y, got, c.want)
		}
	}
}
