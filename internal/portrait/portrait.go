// Package portrait normalises a user-supplied image into something small enough to hand to
// the UI on every render.
//
// Pure, like internal/rules and internal/canon: bytes in, bytes out, no I/O and no clock.
// Everything about a portrait that could go wrong — an enormous file, a format nothing can
// decode, a wildly non-square photograph — is resolved here, so the store only ever holds a
// portrait that is already known to be displayable.
package portrait

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"

	// Decoders register themselves with image.Decode. GIF is included because a user
	// grabbing a picture off the web will sooner or later hand us one.
	_ "image/gif"
	_ "image/jpeg"
	// WebP is how image sites (Chub's expression packs among them) serve pictures.
	_ "golang.org/x/image/webp"

	"golang.org/x/image/draw"
)

// Size is the stored edge length in pixels.
//
// 256 is the largest the UI ever draws one — a scene panel — while a transcript avatar is
// around 40. Storing the display size rather than the original keeps a portrait at tens of
// kilobytes, which is what makes it affordable to send as a data URI.
const Size = 256

// MaxInput caps what will even be decoded.
//
// Decoding is where a hostile or simply enormous image costs memory: a 20000x20000 PNG
// expands to gigabytes of pixels long before anything asks how big it was. The limit is
// generous for a photograph and firmly below anything that could exhaust memory.
const MaxInput = 8 << 20 // 8 MiB

// MIME is the type every stored portrait has, since Normalize re-encodes.
const MIME = "image/jpeg"

// quality trades a little fidelity for size. At 256px, 85 is visually indistinguishable from
// 100 and roughly a third of the bytes.
const quality = 85

// Normalize decodes an image, crops it square about its centre, scales it to Size and
// re-encodes it as JPEG.
//
// Cropping rather than squashing: a face squashed into a square is worse than a face with its
// edges trimmed, and every portrait being the same shape is what lets the transcript stay
// aligned.
func Normalize(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("no image data")
	}
	if len(data) > MaxInput {
		return nil, fmt.Errorf("image is %d bytes, over the %d limit", len(data), MaxInput)
	}

	src, err := decode(data)
	if err != nil {
		return nil, err
	}

	square := centreSquare(src)

	dst := image.NewRGBA(image.Rect(0, 0, Size, Size))
	// CatmullRom rather than the cheaper kernels: this runs once per portrait, never in a
	// loop, and it is a face — the sharpness is the whole point of having one.
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, square, draw.Src, nil)

	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("encoding portrait: %w", err)
	}
	return out.Bytes(), nil
}

// centreSquare returns the largest square inside the image's bounds, centred.
func centreSquare(src image.Image) image.Rectangle {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == h {
		return b
	}
	if w > h {
		off := (w - h) / 2
		return image.Rect(b.Min.X+off, b.Min.Y, b.Min.X+off+h, b.Max.Y)
	}
	off := (h - w) / 2
	return image.Rect(b.Min.X, b.Min.Y+off, b.Max.X, b.Min.Y+off+w)
}

// Pixel limits, checked on the header before anything is decoded. A decoder allocates the
// whole picture from the size its header declares, so a file of a few kilobytes claiming
// 50000x50000 would ask for gigabytes: MaxInput bounds bytes, these bound pixels.
const (
	MaxSide   = 8192
	MaxPixels = 40_000_000
)

// decode reads an image that came from a stranger: its declared size is checked first, and
// a decoder that panics on malformed input is an unreadable image, not a crash.
func decode(data []byte) (img image.Image, err error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decoding image: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxSide || cfg.Height > MaxSide ||
		int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, fmt.Errorf("image is %dx%d, over the %d-pixel or %d-per-side limit", cfg.Width, cfg.Height, MaxPixels, MaxSide)
	}
	defer func() {
		if r := recover(); r != nil {
			img, err = nil, fmt.Errorf("decoding image: %v", r)
		}
	}()
	img, _, err = image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decoding image: %w", err)
	}
	return img, nil
}

// DecodeMap reads a map picture for reading its place names, under the same guards as every
// other picture from outside (MaxSide, MaxPixels, no decoder panic), and keeps it whole: the
// sections are cut from the full resolution.
func DecodeMap(data []byte) (image.Image, error) { return decode(data) }

// MapImageBox bounds a map picture kept as the map's background. Larger than a backdrop: a
// map is zoomed into, and its labels must stay readable there.
const MapImageBox = 4096

// NormalizeMapImage turns a decoded map picture (see DecodeMap) into the JPEG kept as the
// map's background, fitted within MapImageBox, and reports the size it was kept at.
func NormalizeMapImage(src image.Image) ([]byte, int, int, error) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, 0, fmt.Errorf("empty image")
	}
	if w > MapImageBox || h > MapImageBox {
		if w >= h {
			w, h = MapImageBox, max(1, h*MapImageBox/w)
		} else {
			w, h = max(1, w*MapImageBox/h), MapImageBox
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.Black, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, 0, 0, fmt.Errorf("encoding map image: %w", err)
	}
	return out.Bytes(), w, h, nil
}

// MIMEPNG is the type of an expression kept with its transparency.
const MIMEPNG = "image/png"

// NormalizeExpression is Normalize for an expression image, which is often a sprite: a tall,
// full-length figure on a transparent ground (SillyTavern's expression packs). A tall image
// is cropped square from the top, where the face is, rather than about its middle, and one
// with transparency stays a PNG so the figure keeps its outline. It returns the bytes and
// their type.
func NormalizeExpression(data []byte) ([]byte, string, error) {
	if len(data) == 0 {
		return nil, "", fmt.Errorf("no image data")
	}
	if len(data) > MaxInput {
		return nil, "", fmt.Errorf("image is %d bytes, over the %d limit", len(data), MaxInput)
	}
	src, err := decode(data)
	if err != nil {
		return nil, "", err
	}
	square := topSquare(src)
	dst := image.NewRGBA(image.Rect(0, 0, Size, Size))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, square, draw.Src, nil)
	var out bytes.Buffer
	if !dst.Opaque() {
		if err := png.Encode(&out, dst); err != nil {
			return nil, "", fmt.Errorf("encoding expression: %w", err)
		}
		return out.Bytes(), MIMEPNG, nil
	}
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, "", fmt.Errorf("encoding expression: %w", err)
	}
	return out.Bytes(), MIME, nil
}

// topSquare is centreSquare for a tall image taken from its top edge. A full-length sprite
// (at least spriteRatio times taller than wide) gets a tighter square, headWidth of its width,
// centred: its head, at the size of a face in a small avatar, rather than head and torso.
func topSquare(src image.Image) image.Rectangle {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if h <= w {
		return centreSquare(src)
	}
	if float64(h) >= spriteRatio*float64(w) {
		side := int(headWidth * float64(w))
		x := b.Min.X + (w-side)/2
		return image.Rect(x, b.Min.Y, x+side, b.Min.Y+side)
	}
	return image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+w)
}

// A tall image at least spriteRatio times taller than wide is a full-length sprite, whose
// head is about the middle headWidth of its width, at the top.
const (
	spriteRatio = 1.25
	headWidth   = 0.6
)

// SpriteBox is the largest a stage picture is kept at, either side: a figure standing on the
// stage is drawn a few hundred pixels tall, twice that on a high-density screen.
const SpriteBox = 1024

// NormalizeSprite keeps a whole picture for the stage: scaled down (never up) to fit SpriteBox
// either side, its proportions and transparency kept (PNG when it has any, JPEG otherwise).
func NormalizeSprite(data []byte) ([]byte, string, error) {
	if len(data) == 0 {
		return nil, "", fmt.Errorf("no image data")
	}
	if len(data) > MaxInput {
		return nil, "", fmt.Errorf("image is %d bytes, over the %d limit", len(data), MaxInput)
	}
	src, err := decode(data)
	if err != nil {
		return nil, "", err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > SpriteBox || h > SpriteBox {
		if w >= h {
			w, h = SpriteBox, max(1, h*SpriteBox/w)
		} else {
			w, h = max(1, w*SpriteBox/h), SpriteBox
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	var out bytes.Buffer
	if !dst.Opaque() {
		if err := png.Encode(&out, dst); err != nil {
			return nil, "", fmt.Errorf("encoding sprite: %w", err)
		}
		return out.Bytes(), MIMEPNG, nil
	}
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, "", fmt.Errorf("encoding sprite: %w", err)
	}
	return out.Bytes(), MIME, nil
}

// BackdropBox bounds a place's backdrop: wide enough for the stage on a large screen.
const BackdropBox = 1920

// NormalizeBackdrop scales a place's backdrop to fit in BackdropBox, keeping its shape and
// never enlarging it, and stores it as a JPEG: a backdrop is a scene, never see-through
// (transparency is laid over black).
func NormalizeBackdrop(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("no image data")
	}
	if len(data) > MaxInput {
		return nil, fmt.Errorf("image is %d bytes, over the %d limit", len(data), MaxInput)
	}
	src, err := decode(data)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > BackdropBox || h > BackdropBox {
		if w >= h {
			w, h = BackdropBox, max(1, h*BackdropBox/w)
		} else {
			w, h = max(1, w*BackdropBox/h), BackdropBox
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.Black, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("encoding backdrop: %w", err)
	}
	return out.Bytes(), nil
}
