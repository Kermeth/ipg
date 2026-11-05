package world

import (
	"math"
)

// LayoutNode is a place to lay out: where it is now and how wide its name is drawn, in map
// units.
type LayoutNode struct {
	X, Y  float64
	Label float64
}

// LayoutEdge is a way between two nodes (indexes into the node list).
type LayoutEdge struct {
	A, B    int
	Minutes int
}

// How the map draws a place, in map units (frontend Map.svelte): a circle of NodeRadius with
// its name centred LabelGap below the centre at LabelSize.
const (
	NodeRadius = 22.0
	LabelSize  = 15.0
	LabelGap   = NodeRadius + 16
	// labelPad is the clear space kept round each place's box.
	labelPad = 10.0
)

// LabelWidth estimates how wide a name is drawn: the map has no font metrics to ask.
func LabelWidth(name string) float64 {
	w := 0.0
	for _, r := range name {
		switch {
		case r == ' ' || r == '\'' || r == 'i' || r == 'l' || r == 'j' || r == 't' || r == 'f' || r == 'I':
			w += 0.3
		case r == 'm' || r == 'w' || r == 'M' || r == 'W':
			w += 0.85
		case r >= 'A' && r <= 'Z':
			w += 0.66
		default:
			w += 0.53
		}
	}
	return w * LabelSize
}

// box is the space a place takes on the map: its circle and its name, relative to its centre.
func box(n LayoutNode) (halfW, top, bottom float64) {
	halfW = math.Max(NodeRadius, n.Label/2) + labelPad/2
	return halfW, -NodeRadius - labelPad/2, LabelGap + 4 + labelPad/2
}

// wayLength is how far apart two places joined by a way of the given minutes should sit: longer
// journeys further, but slowly, so a twelve-hour road does not fling a place off the map.
func wayLength(minutes int) float64 {
	return math.Min(150+45*math.Log2(1+float64(max(minutes, 0))/30), 360)
}

// Layout tidies a map. It starts from where the places are, so the map keeps its rough shape
// and its compass sense, and lets them settle: ways pull their two ends to a length that grows
// with the journey, every place pushes away those near it, and a weak pull to the middle keeps
// loose places from drifting off. A final pass pushes apart any two places whose circles or
// names still overlap. The result is moved so its top-left corner sits at the map's margin, or
// centred on the default canvas when it fits inside it. The same input gives the same output.
func Layout(nodes []LayoutNode, edges []LayoutEdge) []Point {
	n := len(nodes)
	p := make([]Point, n)
	for i, nd := range nodes {
		p[i] = Point{nd.X, nd.Y}
	}
	if n == 0 {
		return p
	}
	// Places drawn on top of each other have no direction to push in: fan them out.
	for i := range p {
		for j := range i {
			if math.Hypot(p[i].X-p[j].X, p[i].Y-p[j].Y) < 1 {
				a := float64(i) * 2.399963 // the golden angle
				p[i].X += 8 * math.Cos(a)
				p[i].Y += 8 * math.Sin(a)
				break
			}
		}
	}
	half := make([]float64, n)
	for i, nd := range nodes {
		h, _, _ := box(nd)
		half[i] = h
	}
	// Spread the start out first, so a crowded centre does not explode on the first step.
	spread(p, n)

	const (
		k     = 85.0  // the push between two places
		reach = 3 * k // places further apart than this do not push
		pull  = 1.2   // the spring of a way
		hold  = 0.015 // the pull to the middle
		steps = 500
	)
	disp := make([]Point, n)
	for step := range steps {
		temp := 60 * (1 - float64(step)/steps)
		temp = math.Max(temp, 1.5)
		for i := range disp {
			disp[i] = Point{}
		}
		for i := range n {
			for j := i + 1; j < n; j++ {
				dx, dy := p[i].X-p[j].X, p[i].Y-p[j].Y
				d := math.Max(math.Hypot(dx, dy), 0.01)
				// Measured between the edges of the places, so long names keep more room.
				gap := math.Max(d-0.6*(half[i]+half[j]), 1)
				if gap >= reach {
					continue
				}
				f := k * k / gap * (1 - gap/reach)
				ux, uy := dx/d, dy/d
				disp[i].X += ux * f
				disp[i].Y += uy * f
				disp[j].X -= ux * f
				disp[j].Y -= uy * f
			}
		}
		for _, e := range edges {
			if e.A == e.B || e.A < 0 || e.B < 0 || e.A >= n || e.B >= n {
				continue
			}
			dx, dy := p[e.B].X-p[e.A].X, p[e.B].Y-p[e.A].Y
			d := math.Max(math.Hypot(dx, dy), 0.01)
			f := pull * (d - wayLength(e.Minutes))
			ux, uy := dx/d, dy/d
			disp[e.A].X += ux * f
			disp[e.A].Y += uy * f
			disp[e.B].X -= ux * f
			disp[e.B].Y -= uy * f
		}
		c := centroid(p)
		for i := range p {
			disp[i].X += (c.X - p[i].X) * hold * k / 10
			// Pulled harder up and down, so the map comes out as wide as the screen it is on.
			disp[i].Y += (c.Y - p[i].Y) * hold * k / 10 * 1.8
			d := math.Hypot(disp[i].X, disp[i].Y)
			if d > temp {
				disp[i].X *= temp / d
				disp[i].Y *= temp / d
			}
			p[i].X += disp[i].X
			p[i].Y += disp[i].Y
		}
	}
	separate(p, nodes)
	return frame(p, nodes)
}

// spread scales the start about its centre until places average a comfortable distance from
// their nearest neighbour, so the settling starts from a map with room in it.
func spread(p []Point, n int) {
	if n < 2 {
		return
	}
	sum := 0.0
	for i := range p {
		best := math.Inf(1)
		for j := range p {
			if i != j {
				best = math.Min(best, math.Hypot(p[i].X-p[j].X, p[i].Y-p[j].Y))
			}
		}
		sum += best
	}
	avg := sum / float64(n)
	if avg >= 120 {
		return
	}
	s := math.Min(120/math.Max(avg, 1), 6)
	c := centroid(p)
	for i := range p {
		p[i].X = c.X + (p[i].X-c.X)*s
		p[i].Y = c.Y + (p[i].Y-c.Y)*s
	}
}

// separate pushes apart, along the axis that needs the least movement, any two places whose
// boxes overlap, until none do or it gives up.
func separate(p []Point, nodes []LayoutNode) {
	for range 400 {
		moved := false
		for i := range p {
			hi, ti, bi := box(nodes[i])
			for j := i + 1; j < len(p); j++ {
				hj, tj, bj := box(nodes[j])
				ox := hi + hj - math.Abs(p[i].X-p[j].X)
				// Vertical overlap between [y+top, y+bottom] spans.
				oy := math.Min(p[i].Y+bi, p[j].Y+bj) - math.Max(p[i].Y+ti, p[j].Y+tj)
				if ox <= 0 || oy <= 0 {
					continue
				}
				moved = true
				if ox < oy {
					s := ox/2 + 0.5
					if p[i].X < p[j].X || (p[i].X == p[j].X && i < j) {
						s = -s
					}
					p[i].X += s
					p[j].X -= s
				} else {
					s := oy/2 + 0.5
					if p[i].Y < p[j].Y || (p[i].Y == p[j].Y && i < j) {
						s = -s
					}
					p[i].Y += s
					p[j].Y -= s
				}
			}
		}
		if !moved {
			return
		}
	}
}

// frame moves the layout to the map's origin, or centres it on the default canvas when it fits.
func frame(p []Point, nodes []LayoutNode) []Point {
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for i, q := range p {
		h, t, b := box(nodes[i])
		minX, maxX = math.Min(minX, q.X-h), math.Max(maxX, q.X+h)
		minY, maxY = math.Min(minY, q.Y+t), math.Max(maxY, q.Y+b)
	}
	w, h := maxX-minX, maxY-minY
	dx, dy := mapMargin-minX, mapMargin-minY
	if w <= MapWidth-2*mapMargin {
		dx = (MapWidth-w)/2 - minX
	}
	if h <= MapHeight-2*mapMargin {
		dy = (MapHeight-h)/2 - minY
	}
	for i := range p {
		p[i].X = math.Round(p[i].X + dx)
		p[i].Y = math.Round(p[i].Y + dy)
	}
	return p
}

func centroid(p []Point) Point {
	var c Point
	for _, q := range p {
		c.X += q.X
		c.Y += q.Y
	}
	c.X /= float64(len(p))
	c.Y /= float64(len(p))
	return c
}
