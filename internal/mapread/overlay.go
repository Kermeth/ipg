package mapread

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
)

// Marking ways on the picture for a vision model to judge ("which numbered lines cross
// water?"): each way goes to one section (AssignWays), and a section is drawn with its ways
// as numbered lines (DrawWays). Measured on the user's map, the model finds most island
// crossings this way but flags about as many land routes, so its answer is a suggestion for
// the review, never applied on its own.

// AssignWays gives each way (pairs of indexes into points) to the section whose centre is
// nearest the way's middle: the result lists, per section of tiles, the ways it holds.
func AssignWays(tiles []Tile, points []Point, ways [][2]int) [][]int {
	out := make([][]int, len(tiles))
	for wi, w := range ways {
		if w[0] < 0 || w[1] < 0 || w[0] >= len(points) || w[1] >= len(points) || len(tiles) == 0 {
			continue
		}
		mx, my := (points[w[0]].X+points[w[1]].X)/2, (points[w[0]].Y+points[w[1]].Y)/2
		best, at := math.Inf(1), 0
		for ti, t := range tiles {
			d := math.Hypot(mx-float64(t.X0+t.X1)/2, my-float64(t.Y0+t.Y1)/2)
			if d < best {
				best, at = d, ti
			}
		}
		out[at] = append(out[at], wi)
	}
	return out
}

// Overlay drawing.
const (
	// OverlayMargin widens a section so its ways show whole, in source pixels.
	OverlayMargin = 160
	lineWidth     = 5
	digitScale    = 4
)

// LineColour is the colour ways are drawn in: magenta, which no map paints its land or sea.
var LineColour = color.RGBA{230, 0, 200, 255}

// OverlayRect is the part of a w x h picture drawn for a section: the section widened by
// OverlayMargin on every side, within the picture.
func OverlayRect(t Tile, w, h int) image.Rectangle {
	return image.Rect(max(0, t.X0-OverlayMargin), max(0, t.Y0-OverlayMargin), min(w, t.X1+OverlayMargin), min(h, t.Y1+OverlayMargin))
}

// DrawWays copies the rectangle r of src and draws the given ways on it as thick lines, each
// numbered 1, 2, … in a white box at its middle, in the order given.
func DrawWays(src image.Image, r image.Rectangle, points []Point, ways [][2]int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(img, img.Bounds(), src, src.Bounds().Min.Add(r.Min), draw.Src)
	ox, oy := float64(r.Min.X), float64(r.Min.Y)
	for _, w := range ways {
		a, b := points[w[0]], points[w[1]]
		line(img, a.X-ox, a.Y-oy, b.X-ox, b.Y-oy)
	}
	for i, w := range ways {
		a, b := points[w[0]], points[w[1]]
		number(img, int((a.X+b.X)/2-ox), int((a.Y+b.Y)/2-oy), i+1)
	}
	return img
}

func line(img *image.RGBA, x0, y0, x1, y1 float64) {
	n := int(math.Hypot(x1-x0, y1-y0)) + 1
	for i := 0; i <= n; i++ {
		f := float64(i) / float64(n)
		x, y := int(x0+(x1-x0)*f), int(y0+(y1-y0)*f)
		for dy := -lineWidth / 2; dy <= lineWidth/2; dy++ {
			for dx := -lineWidth / 2; dx <= lineWidth/2; dx++ {
				if p := image.Pt(x+dx, y+dy); p.In(img.Bounds()) {
					img.SetRGBA(p.X, p.Y, LineColour)
				}
			}
		}
	}
}

// glyphs is a 3x5 font for the digits.
var glyphs = [10][5]string{
	{"###", "#.#", "#.#", "#.#", "###"}, {".#.", "##.", ".#.", ".#.", "###"}, {"###", "..#", "###", "#..", "###"},
	{"###", "..#", "###", "..#", "###"}, {"#.#", "#.#", "###", "..#", "..#"}, {"###", "#..", "###", "..#", "###"},
	{"###", "#..", "###", "#.#", "###"}, {"###", "..#", "..#", "..#", "..#"}, {"###", "#.#", "###", "#.#", "###"},
	{"###", "#.#", "###", "..#", "###"},
}

func number(img *image.RGBA, cx, cy, n int) {
	s := fmt.Sprint(n)
	const k = digitScale
	w, h := len(s)*4*k+k, 7*k
	box := image.Rect(cx-w/2, cy-h/2, cx-w/2+w, cy-h/2+h)
	draw.Draw(img, box, image.White, image.Point{}, draw.Src)
	for i, ch := range s {
		g := glyphs[ch-'0']
		for row := range 5 {
			for col := range 3 {
				if g[row][col] == '#' {
					x, y := box.Min.X+k+i*4*k+col*k, box.Min.Y+k+row*k
					draw.Draw(img, image.Rect(x, y, x+k, y+k), image.Black, image.Point{}, draw.Src)
				}
			}
		}
	}
}
