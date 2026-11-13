package mapread

import (
	"image"
	"image/color"
	"slices"
	"testing"
)

func TestTilesCoverThePictureWithOverlap(t *testing.T) {
	tiles := Tiles(2000, 2600, 650, 0.2)
	if len(tiles) == 0 {
		t.Fatal("no tiles")
	}
	cols := 0
	for _, tl := range tiles {
		if tl.Y0 == 0 {
			cols++
		}
		if tl.W() != 650 || tl.H() != 650 {
			t.Errorf("tile %d is %dx%d", tl.Index, tl.W(), tl.H())
		}
	}
	rows := len(tiles) / cols
	if cols != 4 || rows != 5 {
		t.Errorf("%d columns, %d rows", cols, rows)
	}
	// Every pixel is covered, and neighbours overlap by at least the asked share.
	for _, p := range []Point{{0, 0}, {1999, 2599}, {1000, 1300}, {649, 10}, {1999, 0}} {
		in := false
		for _, tl := range tiles {
			in = in || tl.Contains(p, 0)
		}
		if !in {
			t.Errorf("%v is in no tile", p)
		}
	}
	if over := tiles[0].X1 - tiles[1].X0; over < 130 {
		t.Errorf("overlap %d px, want at least 130", over)
	}
	last := tiles[len(tiles)-1]
	if last.X1 != 2000 || last.Y1 != 2600 || last.CutR || last.CutB || !last.CutL || !last.CutT {
		t.Errorf("last tile %+v", last)
	}
	if one := Tiles(400, 300, 650, 0.2); len(one) != 1 || one[0].W() != 400 || one[0].CutL || one[0].CutR {
		t.Errorf("small picture: %+v", one)
	}
}

func TestGlobalPutsAReadingOnThePicture(t *testing.T) {
	tl := Tile{X0: 494, Y0: 1624, X1: 1146, Y1: 2148}
	p := Global(tl, Reading{X: 500, Y: 250})
	if p.X != 820 || p.Y != 1755 {
		t.Errorf("%+v", p)
	}
}

func TestSuspiciousCatchesAnInventedAnswer(t *testing.T) {
	stacked := []Reading{{"Ashwood", 435, 555}, {"Darkwood", 437, 556}, {"Deepwood", 432, 551}}
	if bad, why := Suspicious(stacked); !bad || why != ReasonStacked {
		t.Errorf("stacked: %v %q", bad, why)
	}
	var sorted []Reading
	for i, n := range []string{"Amber Fields", "Arid Plains", "Badlands", "Barrens", "Bramblewood", "Canyon Pass", "Cedar Grove", "Cinder Peak"} {
		sorted = append(sorted, Reading{n, float64(i * 100), float64(900 - i*100)})
	}
	if bad, why := Suspicious(sorted); !bad || why != ReasonSorted {
		t.Errorf("sorted: %v %q", bad, why)
	}
	real := []Reading{{"Stonebridge", 215, 18}, {"Altar of Rites", 174, 186}, {"Mossy Barracks", 242, 454},
		{"Town of Harrow", 397, 558}, {"Harrow Castle", 358, 443}, {"Grey Marsh", 575, 574}, {"Ruined Bend", 215, 744},
		{"Hill Fort", 113, 944}, {"East Watch", 965, 836}}
	if bad, why := Suspicious(real); bad {
		t.Errorf("a real answer thrown away: %q", why)
	}
}

// Two sections overlapping on the middle column, 1000x500 picture, 600 px sections.
func pair() []Tile { return Tiles(1000, 500, 600, 0.2) }

// at reads a picture point back as tile coordinates.
func at(tl Tile, x, y float64) Reading {
	return Reading{X: (x - float64(tl.X0)) / float64(tl.W()) * Scale, Y: (y - float64(tl.Y0)) / float64(tl.H()) * Scale}
}

func read(tl Tile, name string, x, y float64) TileReading {
	r := at(tl, x, y)
	r.Name = name
	return TileReading{Tile: tl.Index, Reading: r}
}

func TestMergeRepairsANameCutByAnEdge(t *testing.T) {
	ts := pair()
	if len(ts) != 2 || ts[0].X1 <= ts[1].X0 {
		t.Fatalf("tiles %+v", ts)
	}
	// The left tile's edge cuts "Spider Nest" to "Nest"; the right tile reads it whole.
	got := Merge(ts, []TileReading{
		read(ts[0], "Nest", 590, 200),
		read(ts[1], "Spider Nest", 585, 202),
		read(ts[0], "ilmere Lake", 595, 400),
		read(ts[1], "Fellmere Lake", 590, 401),
	})
	if len(got) != 2 {
		t.Fatalf("%d places: %+v", len(got), got)
	}
	if got[0].Name != "Spider Nest" || got[0].Reads != 2 || got[0].Spelling || got[0].Edge {
		t.Errorf("first: %+v", got[0])
	}
	if got[1].Name != "Fellmere Lake" || got[1].Spelling {
		t.Errorf("second: %+v", got[1])
	}
}

func TestMergeFlagsSpellingsEdgesAndSingles(t *testing.T) {
	ts := pair()
	got := Merge(ts, []TileReading{
		// One label, two spellings, both well inside their sections.
		read(ts[0], "Windawood Manor", 500, 100),
		read(ts[1], "Windavoid Manor", 502, 99),
		// Read by the left section only, though the right one covers it well: may be invented.
		read(ts[0], "Phantom Keep", 500, 300),
		// Read only right at the left section's cut side.
		read(ts[0], "Tower of Glass", 598, 450),
		// Left of the overlap: only the left section sees it, nothing odd.
		read(ts[0], "Quiet Farm", 100, 250),
	})
	by := map[string]Candidate{}
	for _, c := range got {
		by[c.Name] = c
	}
	// One place, whichever spelling was read further from an edge, the other offered.
	manor, ok := by["Windawood Manor"]
	other := "Windavoid Manor"
	if !ok {
		manor, other = by["Windavoid Manor"], "Windawood Manor"
	}
	if !manor.Spelling || !slices.Equal(manor.Alternatives, []string{other}) || manor.Reads != 2 || len(got) != 4 {
		t.Errorf("spelling: %+v (%d places)", manor, len(got))
	}
	if c := by["Phantom Keep"]; !c.Single {
		t.Errorf("single: %+v", c)
	}
	if c := by["Tower of Glass"]; !c.Edge {
		t.Errorf("edge: %+v", c)
	}
	if c := by["Quiet Farm"]; c.Single || c.Edge || c.Spelling {
		t.Errorf("plain place flagged: %+v", c)
	}
}

func TestMergeKeepsAlikeNamesApartWhenFar(t *testing.T) {
	ts := pair()
	got := Merge(ts, []TileReading{
		read(ts[0], "Town of Harrow", 100, 100),
		read(ts[0], "Town of Harlow", 400, 400),
		read(ts[1], "Harrow Castle", 900, 100),
		read(ts[1], "Barrow Castle", 905, 104), // a near spelling right beside it: one place
		read(ts[0], "", 300, 300),
		read(ts[0], "X", 310, 300),
		{Tile: 0, Reading: Reading{Name: "Off the Map", X: 1200, Y: 50}},
	})
	if len(got) != 3 {
		t.Fatalf("%d places: %+v", len(got), got)
	}
}

func TestWaysJoinNeighboursAndSkipTheFar(t *testing.T) {
	// A row of four villages and one far islet.
	pts := []Point{{0, 0}, {100, 0}, {200, 0}, {300, 0}, {2000, 0}}
	ways := Ways(pts)
	want := []Way{{A: 0, B: 1}, {A: 1, B: 2}, {A: 2, B: 3}, {A: 3, B: 4}}
	if len(ways) != len(want) {
		t.Fatalf("ways %+v", ways)
	}
	for i, w := range want {
		if ways[i].A != w.A || ways[i].B != w.B {
			t.Errorf("way %d = %+v, want %+v", i, ways[i], w)
		}
	}
	// A triangle's long side is dropped when the third corner is nearer to both ends.
	tri := Ways([]Point{{0, 0}, {100, 0}, {50, 30}})
	if len(tri) != 2 || tri[0].B != 2 || tri[1].A != 1 {
		t.Errorf("triangle: %+v", tri)
	}
	// A square with a centre: the centre blocks the diagonals.
	sq := Ways([]Point{{0, 0}, {100, 0}, {0, 100}, {100, 100}, {50, 50}})
	for _, w := range sq {
		if (w.A == 0 && w.B == 3) || (w.A == 1 && w.B == 2) {
			t.Errorf("diagonal through the centre: %+v", w)
		}
	}
}

func TestMinutes(t *testing.T) {
	for _, c := range []struct {
		length float64
		want   int
	}{{1000, 300}, {100, 30}, {1, 5}, {512, 155}} {
		if got := Minutes(c.length, 2000, 10); got != c.want {
			t.Errorf("Minutes(%v) = %d, want %d", c.length, got, c.want)
		}
	}
	if Minutes(100, 0, 10) != 5 {
		t.Error("no scale should be the floor")
	}
}

func TestQuarterReadsASectionAgainSmaller(t *testing.T) {
	tl := Tile{X0: 1300, Y0: 0, X1: 1950, Y1: 650, CutL: true, CutB: true, CutR: true}
	qs := Quarter(tl, 1950, 2600)
	if len(qs) != 4 {
		t.Fatalf("%d quarters: %+v", len(qs), qs)
	}
	for _, q := range qs {
		if q.X0 < tl.X0 || q.Y0 < tl.Y0 || q.X1 > tl.X1 || q.Y1 > tl.Y1 || q.W() >= tl.W() || q.Index != -1 {
			t.Errorf("quarter %+v outside or as large as %+v", q, tl)
		}
	}
	// The quarter on the picture's right border is not cut there; the one inside is.
	if last := qs[3]; last.CutR || !last.CutL || !last.CutB {
		t.Errorf("last quarter %+v", last)
	}
	if !SameLabel("Spider Nest", "nest") || SameLabel("Town of Harrow", "Mossy Barracks") || Key(" Town  of  Dion. ") != "town of dion" || Key("The Patriot’s Rest") != "patriots rest" {
		t.Error("names")
	}
}

func TestMergeRulesMeasuredOnARealMap(t *testing.T) {
	ts := pair()
	got := Merge(ts, []TileReading{
		// One label read twice ~140 px apart by two sections, "The" on one reading only.
		read(ts[0], "The Ice Keep", 540, 60),
		read(ts[1], "Ice Keep", 545, 195),
		// Cut and misread at once, beside the whole reading.
		read(ts[0], "Windawood", 590, 250),
		read(ts[1], "Windadwood Manor", 586, 280),
		// Cut inside its words.
		read(ts[0], "Necrop Sacrif", 595, 360),
		read(ts[1], "Necropolis of Sacrifice", 600, 420),
		// A series stays a series, however close.
		read(ts[0], "Stronghold I", 100, 100),
		read(ts[0], "Stronghold II", 180, 120),
		read(ts[0], "Stronghold III", 140, 60),
		// A tie of spellings goes to the one whose word other places share.
		read(ts[0], "Oro Village", 560, 300),
		read(ts[1], "Orc Village", 566, 304),
		read(ts[0], "Orc Barracks", 250, 450),
	})
	var names []string
	for _, c := range got {
		names = append(names, c.Name)
	}
	slices.Sort(names)
	want := []string{"Ice Keep", "Necropolis of Sacrifice", "Orc Barracks", "Orc Village", "Stronghold I",
		"Stronghold II", "Stronghold III", "Windadwood Manor"}
	if !slices.Equal(names, want) {
		// "The Ice Keep" is the same place and may name it.
		alt := slices.Clone(want)
		alt[0] = "The Ice Keep"
		slices.Sort(alt)
		if !slices.Equal(names, alt) {
			t.Errorf("places %q\nwant   %q", names, want)
		}
	}
	for _, c := range got {
		if c.Name == "Orc Village" && !slices.Equal(c.Alternatives, []string{"Oro Village"}) {
			t.Errorf("orc village: %+v", c)
		}
		if c.Name == "Windadwood Manor" && c.Spelling {
			t.Errorf("a cut reading offered as a spelling: %+v", c)
		}
	}
}

func TestAssignAndDrawWays(t *testing.T) {
	ts := pair() // 1000x500, two sections
	pts := []Point{{50, 100}, {150, 120}, {850, 300}, {950, 320}, {480, 250}, {520, 260}}
	ways := [][2]int{{0, 1}, {2, 3}, {4, 5}}
	got := AssignWays(ts, pts, ways)
	n := 0
	for _, ws := range got {
		n += len(ws)
	}
	if n != 3 || len(got[0]) == 0 || len(got[1]) == 0 {
		t.Errorf("each way once, to its nearest section: %v", got)
	}
	src := image.NewRGBA(image.Rect(0, 0, 1000, 500))
	r := OverlayRect(ts[0], 1000, 500)
	if r.Min.X != 0 || r.Max.X > 1000 || r.Max.Y != 500 {
		t.Errorf("overlay rect %v", r)
	}
	img := DrawWays(src, r, pts, [][2]int{{0, 1}})
	if c := img.RGBAAt(100, 110); c != LineColour && c != (color.RGBA{255, 255, 255, 255}) && c != (color.RGBA{0, 0, 0, 255}) {
		t.Errorf("no line or label at the way's middle: %v", c)
	}
	if c := img.RGBAAt(60, 102); c != LineColour {
		t.Errorf("line pixel %v", c)
	}
}
