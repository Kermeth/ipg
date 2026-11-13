// Package mapread turns a picture of a map into places and ways, from what a vision model
// reads off it one section at a time. It never talks to a model: it cuts the picture into
// overlapping sections (Tiles), puts each section's readings back on the whole picture
// (Global), throws away a section answer that looks invented (Suspicious), merges the
// readings of one label made by several sections (Merge), and proposes ways between the
// places from geometry (Ways), since a model cannot be trusted to follow roads. Whether a way
// crosses the sea is left to the user: measured on their map, no colour tells sea from land
// (an island's land is paler than the sea beside it, a strait darker than a forest).
//
// Measured on the user's map with Gemma 4 26B-A4B: the whole picture read at once comes back
// invented, a section of ~650 source pixels comes back right, labels cut by a section edge
// come back cut ("Nest" for "Spider Nest"), and links between places are guessed. Positions
// in a section are on a 0-1000 scale, the model's own. Pure.
package mapread

import "math"

// Scale is the coordinate range a section is read in, on both axes.
const Scale = 1000.0

// Point is a position on the whole picture, in source pixels.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Tile is one section of the picture, in source pixels (X1 and Y1 exclusive). The Cut flags
// say which sides cut through the picture, as opposed to lying on its border: a label near a
// cut side may be cut short, one near the border may not.
type Tile struct {
	Index int  `json:"index"`
	X0    int  `json:"x0"`
	Y0    int  `json:"y0"`
	X1    int  `json:"x1"`
	Y1    int  `json:"y1"`
	CutL  bool `json:"cutL"`
	CutT  bool `json:"cutT"`
	CutR  bool `json:"cutR"`
	CutB  bool `json:"cutB"`
}

// W and H are the tile's size in source pixels.
func (t Tile) W() int { return t.X1 - t.X0 }
func (t Tile) H() int { return t.Y1 - t.Y0 }

// Contains says a point lies in the tile at least margin pixels inside its cut sides.
func (t Tile) Contains(p Point, margin float64) bool {
	return p.X >= float64(t.X0) && p.X < float64(t.X1) && p.Y >= float64(t.Y0) && p.Y < float64(t.Y1) &&
		t.edgeDistance(p) >= margin
}

// edgeDistance is how far p lies inside the tile's cut sides, in source pixels; the
// picture's own border does not count. A tile with no cut side is the whole picture.
func (t Tile) edgeDistance(p Point) float64 {
	d := math.Inf(1)
	if t.CutL {
		d = min(d, p.X-float64(t.X0))
	}
	if t.CutR {
		d = min(d, float64(t.X1)-p.X)
	}
	if t.CutT {
		d = min(d, p.Y-float64(t.Y0))
	}
	if t.CutB {
		d = min(d, float64(t.Y1)-p.Y)
	}
	return d
}

// Tiles cuts a w x h picture into square sections of about side pixels overlapping by about
// overlap (a fraction of side, 0 to 0.5), in reading order (rows top to bottom). The sections
// are spread evenly, so the last row and column end on the picture's edge; a picture no
// larger than side on an axis gets one section across that axis.
func Tiles(w, h, side int, overlap float64) []Tile {
	if w <= 0 || h <= 0 || side <= 0 {
		return nil
	}
	overlap = min(max(overlap, 0), 0.5)
	xs, xe := spans(w, side, overlap)
	ys, ye := spans(h, side, overlap)
	var out []Tile
	for j := range ys {
		for i := range xs {
			out = append(out, Tile{
				Index: len(out), X0: xs[i], Y0: ys[j], X1: xe[i], Y1: ye[j],
				CutL: xs[i] > 0, CutT: ys[j] > 0, CutR: xe[i] < w, CutB: ye[j] < h,
			})
		}
	}
	return out
}

// spans lays sections of side pixels along an axis of n pixels, overlapping by at least
// overlap, starts and ends.
func spans(n, side int, overlap float64) ([]int, []int) {
	if n <= side {
		return []int{0}, []int{n}
	}
	step := float64(side) * (1 - overlap)
	count := int(math.Ceil(float64(n-side)/step)) + 1
	starts, ends := make([]int, count), make([]int, count)
	for i := range count {
		starts[i] = int(math.Round(float64(i) * float64(n-side) / float64(count-1)))
		ends[i] = starts[i] + side
	}
	return starts, ends
}

// Reading is one label a section's answer gives, on the section's 0-Scale axes.
type Reading struct {
	Name string  `json:"name"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

// Global puts a reading of tile t on the whole picture.
func Global(t Tile, r Reading) Point {
	return Point{
		X: float64(t.X0) + r.X/Scale*float64(t.W()),
		Y: float64(t.Y0) + r.Y/Scale*float64(t.H()),
	}
}

// Defaults for cutting a map, measured on the user's map with Gemma 4 26B-A4B: a section of
// about 650 source pixels reads right, the whole picture reads invented. Tune with
// prompt.TestLiveMapRead.
const (
	DefaultSide    = 650
	DefaultOverlap = 0.2
)

// Quarter cuts a section of a w x h picture into four overlapping quarters, for a second
// read of a section whose answer looked invented. Indexes are -1: they are not in the grid.
func Quarter(t Tile, w, h int) []Tile {
	half := max(t.W(), t.H()) / 2
	var out []Tile
	for _, q := range Tiles(t.W(), t.H(), half+half/5, DefaultOverlap) {
		x0, y0 := t.X0+q.X0, t.Y0+q.Y0
		x1, y1 := t.X0+q.X1, t.Y0+q.Y1
		out = append(out, Tile{Index: -1, X0: x0, Y0: y0, X1: x1, Y1: y1,
			CutL: x0 > 0, CutT: y0 > 0, CutR: x1 < w, CutB: y1 < h})
	}
	return out
}
