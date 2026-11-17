//go:build ignore

// Turns a folder of PNG frames (screenshots taken by Playwright while driving the app) into
// an animated GIF for the usage guide in docs/. The frames are scaled to a width, share one
// palette made from the colours they use most (the app's dark UI needs few), and each frame
// after the first stores only the pixels that changed, so a streaming reply stays small.
// Identical frames are merged into a longer one.
//
//	go run tools/docgif/main.go -in frames/turn -out docs/images/turn.gif -width 960 -delay 30
//
// -delay is in hundredths of a second per recorded frame; -hold is how long the last frame
// stays; -every keeps one frame in N (a smaller file at the same pace); -from and -to cut the
// sequence (frame numbers, -to exclusive; 0 means the end). A recording taken at two rates
// (fast while dice roll, slower while a reply streams) gives the later frames their own
// time with -after N -delay2 D, N counted in the folder like -from.
package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"sort"
)

func main() {
	in := flag.String("in", "", "folder of PNG frames, read in name order")
	out := flag.String("out", "", "GIF to write")
	width := flag.Int("width", 960, "output width in pixels (height keeps the aspect)")
	delay := flag.Int("delay", 30, "hundredths of a second per frame")
	hold := flag.Int("hold", 250, "hundredths of a second the last frame stays")
	every := flag.Int("every", 1, "keep one frame in N")
	from := flag.Int("from", 0, "first frame to keep")
	to := flag.Int("to", 0, "frame to stop before (0: the end)")
	after := flag.Int("after", -1, "frames from this one on use -delay2")
	delay2 := flag.Int("delay2", 50, "hundredths of a second per frame from -after on")
	flag.Parse()
	if *in == "" || *out == "" || *every < 1 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*in, *out, *width, *delay, *hold, *every, *from, *to, *after, *delay2); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(in, out string, width, delay, hold, every, from, to, after, delay2 int) error {
	names, err := filepath.Glob(filepath.Join(in, "*.png"))
	if err != nil {
		return err
	}
	sort.Strings(names)
	if to <= 0 || to > len(names) {
		to = len(names)
	}
	if from >= to {
		return fmt.Errorf("no frames in %s between %d and %d", in, from, to)
	}
	names = names[from:to]
	var frames []*image.RGBA
	var delays []int
	for i, n := range names {
		if i%every != 0 && i != len(names)-1 {
			continue
		}
		img, err := readPNG(n)
		if err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
		frames = append(frames, scale(img, width))
		d := delay
		if after >= 0 && from+i >= after {
			d = delay2
		}
		delays = append(delays, d*every)
	}
	pal := palette(frames)
	anim := &gif.GIF{}
	var prev *image.RGBA
	for i, f := range frames {
		if prev != nil && same(prev, f) {
			anim.Delay[len(anim.Delay)-1] += delays[i]
			continue
		}
		anim.Image = append(anim.Image, paletted(f, prev, pal))
		anim.Delay = append(anim.Delay, delays[i])
		anim.Disposal = append(anim.Disposal, gif.DisposalNone)
		prev = f
	}
	anim.Delay[len(anim.Delay)-1] += hold
	file, err := os.Create(out)
	if err != nil {
		return err
	}
	if err := gif.EncodeAll(file, anim); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	st, _ := os.Stat(out)
	fmt.Printf("%s: %d frames from %d, %d KB\n", out, len(anim.Image), len(names), st.Size()/1024)
	return nil
}

func readPNG(name string) (image.Image, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

// scale shrinks img to width by averaging the source pixels each output pixel covers.
func scale(img image.Image, width int) *image.RGBA {
	b := img.Bounds()
	if width <= 0 || width >= b.Dx() {
		width = b.Dx()
	}
	height := b.Dy() * width / b.Dx()
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		y0, y1 := b.Min.Y+y*b.Dy()/height, b.Min.Y+(y+1)*b.Dy()/height
		for x := 0; x < width; x++ {
			x0, x1 := b.Min.X+x*b.Dx()/width, b.Min.X+(x+1)*b.Dx()/width
			var r, g, bl, n uint32
			for sy := y0; sy < max(y1, y0+1); sy++ {
				for sx := x0; sx < max(x1, x0+1); sx++ {
					cr, cg, cb, _ := img.At(sx, sy).RGBA()
					r, g, bl, n = r+cr>>8, g+cg>>8, bl+cb>>8, n+1
				}
			}
			dst.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
		}
	}
	return dst
}

// palette takes the 255 most used colours (at 5 bits a channel) across every frame; index
// 255 is transparent, for the pixels a frame leaves as they were.
func palette(frames []*image.RGBA) color.Palette {
	count := map[uint16]int{}
	for _, f := range frames {
		for i := 0; i < len(f.Pix); i += 4 {
			count[key(f.Pix[i], f.Pix[i+1], f.Pix[i+2])]++
		}
	}
	keys := make([]uint16, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool { return count[keys[a]] > count[keys[b]] })
	if len(keys) > 255 {
		keys = keys[:255]
	}
	pal := make(color.Palette, 0, 256)
	for _, k := range keys {
		pal = append(pal, color.RGBA{uint8(k>>10) << 3, uint8(k>>5&31) << 3, uint8(k&31) << 3, 255})
	}
	for len(pal) < 255 {
		pal = append(pal, color.RGBA{0, 0, 0, 255})
	}
	return append(pal, color.RGBA{})
}

func key(r, g, b uint8) uint16 { return uint16(r>>3)<<10 | uint16(g>>3)<<5 | uint16(b>>3) }

// paletted maps f onto pal; pixels equal to prev's become transparent.
func paletted(f, prev *image.RGBA, pal color.Palette) *image.Paletted {
	dst := image.NewPaletted(f.Bounds(), pal)
	opaque := pal[:255]
	cache := map[uint16]uint8{}
	for i := 0; i < len(f.Pix); i += 4 {
		p := i / 4
		if prev != nil && f.Pix[i] == prev.Pix[i] && f.Pix[i+1] == prev.Pix[i+1] && f.Pix[i+2] == prev.Pix[i+2] {
			dst.Pix[p] = 255
			continue
		}
		k := key(f.Pix[i], f.Pix[i+1], f.Pix[i+2])
		idx, ok := cache[k]
		if !ok {
			idx = uint8(opaque.Index(color.RGBA{f.Pix[i], f.Pix[i+1], f.Pix[i+2], 255}))
			cache[k] = idx
		}
		dst.Pix[p] = idx
	}
	return dst
}

func same(a, b *image.RGBA) bool { return string(a.Pix) == string(b.Pix) }
