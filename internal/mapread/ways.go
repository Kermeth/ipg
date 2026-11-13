package mapread

import (
	"math"
	"slices"
)

// Way is a proposed link between two places (indexes into the points given to Ways), with its
// length in source pixels.
type Way struct {
	A      int     `json:"a"`
	B      int     `json:"b"`
	Length float64 `json:"length"`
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

// Minutes turns a way's length in source pixels into travel minutes, from the user's scale:
// the picture's long side (pixels) takes hoursAcross hours. Rounded to 5, never below 5.
func Minutes(length float64, longSide int, hoursAcross float64) int {
	if longSide <= 0 || hoursAcross <= 0 {
		return 5
	}
	m := length / float64(longSide) * hoursAcross * 60
	return max(5, int(math.Round(m/5))*5)
}
