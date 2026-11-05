package world

import (
	"hash/fnv"
	"math"
)

// The map's drawing space (the frontend draws a 1000×640 canvas).
const (
	MapWidth  = 1000.0
	MapHeight = 640.0
	mapMargin = 40.0
	// minGap keeps a new place from landing on top of another.
	minGap = 60.0
)

// Point is a position on the map.
type Point struct{ X, Y float64 }

var compass = map[string]Point{
	"n": {0, -1}, "ne": {0.71, -0.71}, "e": {1, 0}, "se": {0.71, 0.71},
	"s": {0, 1}, "sw": {-0.71, 0.71}, "w": {-1, 0}, "nw": {-0.71, -0.71},
}

// Place finds where to draw a new place: beside the places it is near when any are on the map,
// leaning towards its compass direction; else out from the middle in that direction; else
// beside the current place; else near the middle. key makes the small scatter the same every
// time for the same place. It never lands within minGap of an existing place if it can help it.
func Place(dir string, near []Point, current *Point, existing []Point, key string) Point {
	c := Point{MapWidth / 2, MapHeight / 2}
	d, hasDir := compass[dir]
	var p Point
	switch {
	case len(near) > 0:
		for _, n := range near {
			p.X += n.X
			p.Y += n.Y
		}
		p.X /= float64(len(near))
		p.Y /= float64(len(near))
		if hasDir {
			p.X += d.X * 90
			p.Y += d.Y * 90
		}
	case hasDir:
		p = Point{c.X + d.X*260, c.Y + d.Y*200}
	case current != nil:
		p = *current
	default:
		p = c
	}
	// Scatter round the spot, turning until it is clear of the others, and further out when
	// the first ring is full. The map may have grown past the default canvas (a tidy spreads
	// it), so a place stays within whatever is drawn.
	angle := float64(hash(key)%360) * math.Pi / 180
	clamp := bounds(existing)
	best, bestGap := clamp(p), -1.0
	for step := range 48 {
		r := 70.0 * float64(1+step/16)
		if step == 0 && len(near) == 0 && !hasDir && current == nil {
			r = 0
		}
		a := angle + float64(step%16)*math.Pi/8
		cand := clamp(Point{p.X + r*math.Cos(a), p.Y + r*math.Sin(a)})
		if step == 0 && (len(near) > 0 || hasDir) {
			cand = clamp(p)
		}
		gap := nearest(cand, existing)
		if gap >= minGap {
			return cand
		}
		if gap > bestGap {
			best, bestGap = cand, gap
		}
	}
	return best
}

func nearest(p Point, others []Point) float64 {
	best := math.Inf(1)
	for _, o := range others {
		best = math.Min(best, math.Hypot(p.X-o.X, p.Y-o.Y))
	}
	return best
}

// bounds returns a clamp to the default canvas, widened to take in every existing place.
func bounds(existing []Point) func(Point) Point {
	minX, minY := mapMargin, mapMargin
	maxX, maxY := MapWidth-mapMargin, MapHeight-mapMargin-14
	for _, e := range existing {
		minX, maxX = math.Min(minX, e.X), math.Max(maxX, e.X)
		minY, maxY = math.Min(minY, e.Y), math.Max(maxY, e.Y)
	}
	return func(p Point) Point {
		return Point{X: math.Min(math.Max(p.X, minX), maxX), Y: math.Min(math.Max(p.Y, minY), maxY)}
	}
}

func hash(s string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(s))
	return h.Sum32()
}
