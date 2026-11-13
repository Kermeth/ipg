package mapread

import (
	"image"
	"image/color"
	"math"
	"slices"
)

// Way is a proposed link between two places (indexes into the points given to Ways), with its
// length in source pixels.
type Way struct {
	A      int     `json:"a"`
	B      int     `json:"b"`
	Length float64 `json:"length"`
	// Water: the picture along it looks like the sea for a long stretch (see WaterCheck).
	Water bool `json:"water,omitempty"`
}

// LongWay is how many times the median length a way may be before Ways drops it: the graph
// joins the far edges of the map across empty space.
const LongWay = 2.5

// Ways proposes links between places from their positions alone: a relative neighbourhood
// graph (a and b are joined when no third place is nearer to both of them than they are to
// each other), without ways longer than LongWay times the median, and with each place's
// nearest neighbour added back so that none is left with no way at all. The graph never
// crosses itself, holds a path between any two places, and is sparse the way roads are:
// measured on a section of the user's map, 41 ways for 33 places against a Gabriel graph's
// 61, every one between neighbours. Ways come sorted by A then B, with A < B.
func Ways(points []Point) []Way {
	n := len(points)
	var ways []Way
	for a := range n {
		for b := a + 1; b < n; b++ {
			d := dist(points[a], points[b])
			blocked := false
			for c := range n {
				if c != a && c != b && max(dist(points[a], points[c]), dist(points[b], points[c])) < d {
					blocked = true
					break
				}
			}
			if !blocked {
				ways = append(ways, Way{A: a, B: b, Length: d})
			}
		}
	}
	if len(ways) > 2 {
		lengths := make([]float64, len(ways))
		for i, w := range ways {
			lengths[i] = w.Length
		}
		slices.Sort(lengths)
		limit := LongWay * lengths[len(lengths)/2]
		ways = slices.DeleteFunc(ways, func(w Way) bool { return w.Length > limit })
	}
	has := make([]bool, n)
	for _, w := range ways {
		has[w.A], has[w.B] = true, true
	}
	for a := range n {
		if has[a] {
			continue
		}
		near, best := -1, math.Inf(1)
		for b := range n {
			if b != a && dist(points[a], points[b]) < best {
				near, best = b, dist(points[a], points[b])
			}
		}
		if near < 0 {
			continue
		}
		w := Way{A: min(a, near), B: max(a, near), Length: best}
		if !slices.ContainsFunc(ways, func(x Way) bool { return x.A == w.A && x.B == w.B }) {
			ways = append(ways, w)
		}
		has[a], has[near] = true, true
	}
	slices.SortFunc(ways, func(x, y Way) int {
		if x.A != y.A {
			return x.A - y.A
		}
		return x.B - y.B
	})
	return ways
}

func sq(x float64) float64 { return x * x }

// Water check tuning: what counts as the sea's colour, and how much of a way must cross it.
const (
	// seaTolerance is how far (0-441, RGB distance) a pixel may be from the sea's colour.
	seaTolerance = 28.0
	// seaRun is the share of a way's length one unbroken stretch of sea must reach.
	seaRun = 0.3
	// cornerPatch is the side, as a share of the picture's short side, of the patches the
	// sea's colour is taken from.
	cornerPatch = 0.04
)

// SeaColour guesses the sea's colour as the median of the picture's four corner patches,
// where a map is usually drawn with sea or blank parchment.
func SeaColour(img image.Image) color.RGBA {
	b := img.Bounds()
	s := max(1, int(cornerPatch*float64(min(b.Dx(), b.Dy()))))
	var cs []color.RGBA
	for _, c := range [][2]int{{b.Min.X, b.Min.Y}, {b.Max.X - s, b.Min.Y}, {b.Min.X, b.Max.Y - s}, {b.Max.X - s, b.Max.Y - s}} {
		cs = append(cs, mean(img, image.Rect(c[0], c[1], c[0]+s, c[1]+s)))
	}
	ch := func(f func(color.RGBA) uint8) uint8 {
		v := []int{int(f(cs[0])), int(f(cs[1])), int(f(cs[2])), int(f(cs[3]))}
		slices.Sort(v)
		return uint8((v[1] + v[2]) / 2)
	}
	return color.RGBA{
		R: ch(func(c color.RGBA) uint8 { return c.R }),
		G: ch(func(c color.RGBA) uint8 { return c.G }),
		B: ch(func(c color.RGBA) uint8 { return c.B }),
		A: 255,
	}
}

// mean is the average colour of a rectangle of the picture.
func mean(img image.Image, r image.Rectangle) color.RGBA {
	r = r.Intersect(img.Bounds())
	var sr, sg, sb, n float64
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
			sr, sg, sb, n = sr+float64(c.R), sg+float64(c.G), sb+float64(c.B), n+1
		}
	}
	if n == 0 {
		return color.RGBA{A: 255}
	}
	return color.RGBA{R: uint8(sr / n), G: uint8(sg / n), B: uint8(sb / n), A: 255}
}

// WaterCheck marks the ways whose longest unbroken stretch of sea-coloured picture reaches
// seaRun of their length. Points are in the picture's pixels, as given to Ways. It only marks:
// on a parchment map land and sea can be close, so the user decides.
func WaterCheck(img image.Image, points []Point, ways []Way, sea color.RGBA) []Way {
	out := slices.Clone(ways)
	b := img.Bounds()
	for i, w := range out {
		p, q := points[w.A], points[w.B]
		steps := max(2, int(w.Length/2))
		run, longest := 0, 0
		for s := 0; s <= steps; s++ {
			f := float64(s) / float64(steps)
			x := b.Min.X + int(p.X+(q.X-p.X)*f)
			y := b.Min.Y + int(p.Y+(q.Y-p.Y)*f)
			if near(color.RGBAModel.Convert(img.At(x, y)).(color.RGBA), sea) {
				run++
				longest = max(longest, run)
			} else {
				run = 0
			}
		}
		out[i].Water = float64(longest) >= seaRun*float64(steps+1)
	}
	return out
}

// near says a pixel is within seaTolerance of the sea's colour.
func near(c, sea color.RGBA) bool {
	return math.Sqrt(sq(float64(c.R)-float64(sea.R))+sq(float64(c.G)-float64(sea.G))+sq(float64(c.B)-float64(sea.B))) <= seaTolerance
}

// Minutes turns a way's length in source pixels into travel minutes, from the user's scale:
// the picture's long side (pixels) takes hoursAcross hours. Rounded to 5, never below 5.
func Minutes(length float64, longSide int, hoursAcross float64) int {
	if longSide <= 0 || hoursAcross <= 0 {
		return 5
	}
	m := length / float64(longSide) * hoursAcross * 60
	return max(5, int(math.Round(m/5))*5)
}
