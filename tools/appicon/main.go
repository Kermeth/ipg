//go:build ignore

// Draws the ipg app icon: a parchment page with written lines (the story) under a map pin
// (the world), on a dark rounded square. Standard library only; shapes are signed distance
// functions, supersampled 4x4 per pixel for smooth edges.
//
//	go run tools/appicon/main.go build/appicon.png          # 1024 px, then:
//	cd build && wails3 generate icons -input appicon.png -windowsfilename windows/icon.ico -macfilename darwin/icons.icns
//	go run tools/appicon/main.go frontend/public/icon.png 256   # the favicon
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

var size = 1024

type vec struct{ x, y float64 }

func sub(a, b vec) vec     { return vec{a.x - b.x, a.y - b.y} }
func length(a vec) float64 { return math.Hypot(a.x, a.y) }
func rot(p, c vec, a float64) vec {
	s, co := math.Sin(a), math.Cos(a)
	d := sub(p, c)
	return vec{c.x + d.x*co - d.y*s, c.y + d.x*s + d.y*co}
}

// roundedBox is negative inside a box centred at c with half-size h and corner radius r.
func roundedBox(p, c, h vec, r float64) float64 {
	q := vec{math.Abs(p.x-c.x) - h.x + r, math.Abs(p.y-c.y) - h.y + r}
	out := length(vec{math.Max(q.x, 0), math.Max(q.y, 0)})
	return out + math.Min(math.Max(q.x, q.y), 0) - r
}

func circle(p, c vec, r float64) float64 { return length(sub(p, c)) - r }

// inPin: a map pin, a circle whose sides run down by tangents to a point.
func inPin(p, c vec, r float64, tip vec) bool {
	if circle(p, c, r) <= 0 {
		return true
	}
	// Tangent points from the tip to the circle.
	d := length(sub(c, tip))
	if d <= r {
		return false
	}
	ang := math.Asin(r / d)
	base := math.Atan2(c.y-tip.y, c.x-tip.x)
	t := math.Sqrt(d*d - r*r)
	a := vec{tip.x + t*math.Cos(base-ang), tip.y + t*math.Sin(base-ang)}
	b := vec{tip.x + t*math.Cos(base+ang), tip.y + t*math.Sin(base+ang)}
	return inTriangle(p, tip, a, b)
}

func inTriangle(p, a, b, c vec) bool {
	s := func(p1, p2, p3 vec) float64 { return (p1.x-p3.x)*(p2.y-p3.y) - (p2.x-p3.x)*(p1.y-p3.y) }
	d1, d2, d3 := s(p, a, b), s(p, b, c), s(p, c, a)
	neg := d1 < 0 || d2 < 0 || d3 < 0
	pos := d1 > 0 || d2 > 0 || d3 > 0
	return !(neg && pos)
}

type rgba struct{ r, g, b, a float64 }

func over(dst rgba, src rgba) rgba {
	a := src.a + dst.a*(1-src.a)
	if a == 0 {
		return rgba{}
	}
	return rgba{
		(src.r*src.a + dst.r*dst.a*(1-src.a)) / a,
		(src.g*src.a + dst.g*dst.a*(1-src.a)) / a,
		(src.b*src.a + dst.b*dst.a*(1-src.a)) / a,
		a,
	}
}

func hex(h uint32, a float64) rgba {
	return rgba{float64(h>>16&255) / 255, float64(h>>8&255) / 255, float64(h&255) / 255, a}
}

func mix(a, b rgba, t float64) rgba {
	t = math.Min(math.Max(t, 0), 1)
	return rgba{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t, a.a + (b.a-a.a)*t}
}

// sample is the colour at one point of the unit square.
func sample(p vec) rgba {
	var c rgba
	// Background: a dark indigo rounded square.
	if roundedBox(p, vec{0.5, 0.5}, vec{0.46, 0.46}, 0.2) <= 0 {
		c = mix(hex(0x2c3170, 1), hex(0x101229, 1), (p.x+p.y)/2)
	} else {
		return c
	}
	// The page, tilted a little, with a soft shadow.
	pc := vec{0.44, 0.56}
	angle := -0.12
	q := rot(p, pc, -angle)
	if sh := roundedBox(rot(p, vec{pc.x + 0.02, pc.y + 0.03}, -angle), vec{pc.x + 0.02, pc.y + 0.03}, vec{0.24, 0.28}, 0.04); sh < 0.04 {
		c = over(c, rgba{0, 0, 0, 0.35 * math.Min(1, (0.04-sh)/0.04)})
	}
	if roundedBox(q, pc, vec{0.24, 0.28}, 0.04) <= 0 {
		c = over(c, mix(hex(0xf4ead0, 1), hex(0xe2d3ad, 1), (q.y-0.28)/0.56))
		// Written lines.
		for i, w := range []float64{0.30, 0.34, 0.26, 0.32, 0.18} {
			y := 0.40 + float64(i)*0.075
			if roundedBox(q, vec{0.30 + w/2 - 0.08, y}, vec{w / 2, 0.012}, 0.012) <= 0 {
				c = over(c, hex(0xb9a87c, 1))
			}
		}
	}
	// The map pin, with a shadow on the page.
	pin, tip := vec{0.66, 0.34}, vec{0.66, 0.66}
	// A soft, flattened shadow where the point meets the page.
	if d := math.Hypot((p.x-0.67)/0.075, (p.y-0.665)/0.022); d < 1 {
		c = over(c, rgba{0.1, 0.08, 0.05, 0.45 * (1 - d) * (1 - d)})
	}
	if inPin(p, pin, 0.16, tip) {
		c = over(c, mix(hex(0x8d98ff, 1), hex(0x5463ea, 1), (p.y-0.18)/0.48))
		if circle(p, pin, 0.065) <= 0 {
			c = over(c, hex(0xf4ead0, 1))
		}
	}
	return c
}

func main() {
	if len(os.Args) > 2 {
		fmt.Sscan(os.Args[2], &size)
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 4
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var acc rgba
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					p := vec{(float64(x) + (float64(sx)+0.5)/ss) / float64(size), (float64(y) + (float64(sy)+0.5)/ss) / float64(size)}
					s := sample(p)
					// Average premultiplied.
					acc.r += s.r * s.a
					acc.g += s.g * s.a
					acc.b += s.b * s.a
					acc.a += s.a
				}
			}
			n := float64(ss * ss)
			a := acc.a / n
			var out color.NRGBA
			if a > 0 {
				out = color.NRGBA{
					R: uint8(math.Round(acc.r / acc.a * 255)),
					G: uint8(math.Round(acc.g / acc.a * 255)),
					B: uint8(math.Round(acc.b / acc.a * 255)),
					A: uint8(math.Round(a * 255)),
				}
			}
			img.SetNRGBA(x, y, out)
		}
	}
	f, err := os.Create(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
}
