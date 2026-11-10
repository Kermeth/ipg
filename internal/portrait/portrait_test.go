package portrait

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

// gradient builds a test image with no fixture file, so the test carries its own input.
func gradient(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatalf("encoding fixture: %v", err)
	}
	return b.Bytes()
}

func TestNormalizeProducesFixedSizeJPEG(t *testing.T) {
	// Every accepted format must come out as the same square JPEG, since the UI assumes one
	// shape and the store records one MIME type.
	cases := map[string][]byte{
		"png": encodePNG(t, gradient(640, 400)),
		"jpeg": func() []byte {
			var b bytes.Buffer
			if err := jpeg.Encode(&b, gradient(300, 900), nil); err != nil {
				t.Fatalf("encoding jpeg fixture: %v", err)
			}
			return b.Bytes()
		}(),
		"gif": func() []byte {
			var b bytes.Buffer
			if err := gif.Encode(&b, gradient(120, 120), nil); err != nil {
				t.Fatalf("encoding gif fixture: %v", err)
			}
			return b.Bytes()
		}(),
	}

	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			out, err := Normalize(in)
			if err != nil {
				t.Fatalf("Normalize: %v", err)
			}

			img, format, err := image.Decode(bytes.NewReader(out))
			if err != nil {
				t.Fatalf("decoding result: %v", err)
			}
			if format != "jpeg" {
				t.Errorf("format = %q, want jpeg", format)
			}
			if got := img.Bounds().Dx(); got != Size {
				t.Errorf("width = %d, want %d", got, Size)
			}
			if got := img.Bounds().Dy(); got != Size {
				t.Errorf("height = %d, want %d", got, Size)
			}
		})
	}
}

func TestNormalizeCropsRatherThanSquashes(t *testing.T) {
	// A wide image and the centre crop of that same image must normalise to the same picture.
	// If Normalize squashed instead of cropping, the two would differ.
	wide := gradient(400, 100)
	cropped := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			cropped.Set(x, y, wide.At(150+x, y))
		}
	}

	fromWide, err := Normalize(encodePNG(t, wide))
	if err != nil {
		t.Fatalf("Normalize(wide): %v", err)
	}
	fromCrop, err := Normalize(encodePNG(t, cropped))
	if err != nil {
		t.Fatalf("Normalize(cropped): %v", err)
	}
	if !bytes.Equal(fromWide, fromCrop) {
		t.Error("wide image did not normalise to its own centre crop: it was squashed, not cropped")
	}
}

func TestNormalizeIsIdempotent(t *testing.T) {
	// Re-normalising an already normalised portrait must not shrink or re-crop it again,
	// because a portrait read back and written again would otherwise decay each round.
	once, err := Normalize(encodePNG(t, gradient(800, 600)))
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	twice, err := Normalize(once)
	if err != nil {
		t.Fatalf("Normalize twice: %v", err)
	}

	img, _, err := image.Decode(bytes.NewReader(twice))
	if err != nil {
		t.Fatalf("decoding: %v", err)
	}
	if img.Bounds().Dx() != Size || img.Bounds().Dy() != Size {
		t.Errorf("second pass changed the size: %v", img.Bounds())
	}
}

func TestNormalizeRejectsGarbage(t *testing.T) {
	cases := map[string][]byte{
		"empty":     {},
		"not image": []byte("this is a text file, not a picture at all"),
		"truncated": encodePNG(t, gradient(64, 64))[:40],
		"oversize":  make([]byte, MaxInput+1),
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Normalize(in); err == nil {
				t.Error("want an error, got none")
			}
		})
	}
}

func TestNormalizeRejectsOversizeBeforeDecoding(t *testing.T) {
	// The size check must come first: the point of the limit is to avoid decoding, so an
	// over-limit input that IS a valid image must still be refused.
	big := make([]byte, MaxInput+1)
	copy(big, encodePNG(t, gradient(64, 64)))
	if _, err := Normalize(big); err == nil {
		t.Fatal("oversize input was accepted")
	}
}

func TestNormalizeExpressionKeepsTheTopAndTheTransparency(t *testing.T) {
	// A tall sprite: a red head at the top, a blue body below, on a transparent ground.
	sprite := image.NewRGBA(image.Rect(0, 0, 100, 300))
	for y := 0; y < 300; y++ {
		for x := 30; x < 70; x++ {
			c := color.RGBA{B: 255, A: 255}
			if y < 60 {
				c = color.RGBA{R: 255, A: 255}
			}
			sprite.Set(x, y, c)
		}
	}
	out, mime, err := NormalizeExpression(encodePNG(t, sprite))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if mime != MIMEPNG || err != nil {
		t.Fatalf("mime %q, err %v", mime, err)
	}
	if img.Bounds().Dx() != Size || img.Bounds().Dy() != Size {
		t.Fatalf("size = %v", img.Bounds())
	}
	if r, _, _, _ := img.At(Size/2, Size/10).RGBA(); r>>8 < 200 {
		t.Errorf("the head is not at the top")
	}
	if _, _, _, a := img.At(2, 2).RGBA(); a != 0 {
		t.Errorf("the ground lost its transparency")
	}

	// An opaque picture is still a JPEG.
	if _, mime, err := NormalizeExpression(encodePNG(t, gradient(300, 200))); err != nil || mime != MIME {
		t.Errorf("opaque: mime %q, err %v", mime, err)
	}
}

// pngHeader is a PNG that declares a size and holds no pixels: what a decompression bomb
// looks like to a decoder that trusts its header.
func pngHeader(w, h uint32) []byte {
	chunk := func(kind string, body []byte) []byte {
		out := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
		out = append(out, kind...)
		out = append(out, body...)
		return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(append([]byte(kind), body...)))
	}
	ihdr := binary.BigEndian.AppendUint32(nil, w)
	ihdr = binary.BigEndian.AppendUint32(ihdr, h)
	ihdr = append(ihdr, 8, 6, 0, 0, 0)
	out := []byte("\x89PNG\r\n\x1a\n")
	out = append(out, chunk("IHDR", ihdr)...)
	out = append(out, chunk("IDAT", []byte{0x78, 0x9c, 0x03, 0x00, 0x00, 0x00, 0x00, 0x01})...)
	return append(out, chunk("IEND", nil)...)
}

func TestDeclaredSizeIsCheckedBeforeDecoding(t *testing.T) {
	for name, data := range map[string][]byte{
		"bomb":       pngHeader(50000, 50000),
		"too wide":   pngHeader(MaxSide+1, 10),
		"too many":   pngHeader(7000, 7000),
		"zero sized": pngHeader(0, 10),
	} {
		if _, err := Normalize(data); err == nil {
			t.Errorf("%s: portrait accepted", name)
		}
		if _, _, err := NormalizeExpression(data); err == nil {
			t.Errorf("%s: expression accepted", name)
		}
		if _, err := NormalizeBackdrop(data); err == nil {
			t.Errorf("%s: backdrop accepted", name)
		}
	}
}

func TestNormalizeSpriteKeepsTheWholeFigure(t *testing.T) {
	sprite := image.NewRGBA(image.Rect(0, 0, 800, 1200))
	for y := 0; y < 1200; y++ {
		sprite.Set(400, y, color.RGBA{R: 255, A: 255})
	}
	out, mime, err := NormalizeSprite(encodePNG(t, sprite))
	if err != nil || mime != MIMEPNG {
		t.Fatalf("mime %q, err %v", mime, err)
	}
	img, _ := png.Decode(bytes.NewReader(out))
	if b := img.Bounds(); b.Dx() != 682 || b.Dy() != SpriteBox {
		t.Errorf("size = %v", b)
	}
	// A small picture is not blown up.
	out, _, _ = NormalizeSprite(encodePNG(t, gradient(300, 200)))
	if img, _, _ := image.Decode(bytes.NewReader(out)); img.Bounds().Dx() != 300 {
		t.Errorf("small = %v", img.Bounds())
	}
}

func TestNormalizeBackdropFitsAndFlattens(t *testing.T) {
	wide := image.NewRGBA(image.Rect(0, 0, 3840, 1600)) // see-through everywhere
	out, err := NormalizeBackdrop(encodePNG(t, wide))
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("not a JPEG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != BackdropBox || b.Dy() != 800 {
		t.Errorf("size = %v", b)
	}
	if r, g, b, _ := img.At(10, 10).RGBA(); r+g+b > 3*0x0800 {
		t.Errorf("transparency not laid over black: %v %v %v", r, g, b)
	}
	out, _ = NormalizeBackdrop(encodePNG(t, gradient(640, 360)))
	if img, _ := jpeg.Decode(bytes.NewReader(out)); img.Bounds().Dx() != 640 {
		t.Errorf("small = %v", img.Bounds())
	}
}
