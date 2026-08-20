package portrait

import (
	"bytes"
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
