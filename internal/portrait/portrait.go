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

	// Decoders register themselves with image.Decode. GIF is included because a user
	// grabbing a picture off the web will sooner or later hand us one.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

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

	src, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decoding image: %w", err)
	}
	_ = format // decoded successfully; the format itself does not matter downstream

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
