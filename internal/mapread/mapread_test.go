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

func TestWaterCheckMarksAWayAcrossTheSea(t *testing.T) {
	// Pale sea everywhere, two dark islands on the left and right, one dark land strip below.
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	sea, land := color.RGBA{220, 210, 180, 255}, color.RGBA{70, 80, 50, 255}
	for y := range 200 {
		for x := range 400 {
			c := sea
			if x < 80 || x > 320 || (y > 140 && y < 180) {
				c = land
			}
			img.SetRGBA(x, y, c)
		}
	}
	// The corners are land in this picture, so the sea's colour is given rather than guessed.
	pts := []Point{{40, 60}, {360, 60}, {40, 160}, {360, 160}}
	ways := WaterCheck(img, pts, []Way{{A: 0, B: 1, Length: 320}, {A: 2, B: 3, Length: 320}}, sea)
	if !ways[0].Water || ways[1].Water {
		t.Errorf("%+v", ways)
	}
	// The sea's colour from the corners of a picture framed by sea.
	framed := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for y := range 100 {
		for x := range 100 {
			c := sea
			if x > 30 && x < 70 && y > 30 && y < 70 {
				c = land
			}
			framed.SetRGBA(x, y, c)
		}
	}
	if got := SeaColour(framed); got != sea {
		t.Errorf("sea colour %v", got)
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
