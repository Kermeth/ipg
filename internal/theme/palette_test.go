package theme

import "testing"

// The three colours end up in CSS custom properties on the document, so anything that is not
// a colour is markup handed to the browser. Hex is the one syntax that cannot also be a
// second declaration or a url().
func TestOnlyHexColoursAreAccepted(t *testing.T) {
	for _, bad := range []string{
		"", "red", "rebeccapurple", "rgb(1,2,3)", "var(--fg)",
		"#12345", "#1234567", "#gggggg", "url(x)",
		"#fff; background: url(http://evil/)",
		"#fff)", " #ff0000; }",
	} {
		if _, ok := NormalizeColor(bad); ok {
			t.Errorf("NormalizeColor(%q) was accepted", bad)
		}
	}

	for _, c := range []struct{ in, want string }{
		{"#FFF", "#ffffff"},
		{"#abc", "#aabbcc"},
		{"  #A1B2C3  ", "#a1b2c3"},
		{"#000000", "#000000"},
	} {
		got, ok := NormalizeColor(c.in)
		if !ok || got != c.want {
			t.Errorf("NormalizeColor(%q) = %q,%v want %q", c.in, got, ok, c.want)
		}
	}
}

func TestValidateNormalisesAndRejects(t *testing.T) {
	got, err := Validate(Palette{Name: "  Dusk  ", Action: "#ABC", Speech: "#123456", Plain: "#fff"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Dusk" {
		t.Errorf("name = %q", got.Name)
	}
	if got.Action != "#aabbcc" || got.Plain != "#ffffff" {
		t.Errorf("colours not normalised: %+v", got)
	}

	if _, err := Validate(Palette{Name: "  ", Action: "#fff", Speech: "#fff", Plain: "#fff"}); err == nil {
		t.Error("an unnamed palette was accepted")
	}
	if _, err := Validate(Palette{Name: "x", Action: "#fff", Speech: "nope", Plain: "#fff"}); err == nil {
		t.Error("a non-colour was accepted")
	}

	long := make([]rune, MaxNameRunes+20)
	for i := range long {
		long[i] = 'a'
	}
	trimmed, err := Validate(Palette{Name: string(long), Action: "#fff", Speech: "#fff", Plain: "#fff"})
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(trimmed.Name)) != MaxNameRunes {
		t.Errorf("name length = %d, want %d", len([]rune(trimmed.Name)), MaxNameRunes)
	}
}

// Action dimmer than plain, speech brighter: the three must be told apart by value and not
// only by hue, or the format is invisible to a colour-blind reader.
func TestBuiltInsAreValidAndOrdered(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range BuiltIn() {
		if !p.BuiltIn {
			t.Errorf("%s is not marked built-in", p.ID)
		}
		if seen[p.ID] {
			t.Errorf("duplicate built-in id %q", p.ID)
		}
		seen[p.ID] = true

		if _, err := Validate(p); err != nil {
			t.Errorf("built-in %s is invalid: %v", p.ID, err)
		}
		if lum(p.Action) >= lum(p.Plain) {
			t.Errorf("%s: action is not dimmer than plain", p.ID)
		}
		if lum(p.Speech) <= lum(p.Action) {
			t.Errorf("%s: speech is not brighter than action", p.ID)
		}
		// Against the app's near-black background every one of them has to be readable.
		if lum(p.Action) < 0.30 {
			t.Errorf("%s: action %s is too dark to read", p.ID, p.Action)
		}
	}
	if !IsBuiltIn(DefaultID) || Default().ID != DefaultID {
		t.Errorf("the default palette is not among the built-ins")
	}
	if IsBuiltIn("something-a-user-made") {
		t.Error("an unknown id was reported as built-in")
	}
}

// Relative luminance, near enough for an ordering assertion.
func lum(hex string) float64 {
	v := func(i int) float64 {
		var n int
		for _, r := range hex[i : i+2] {
			n *= 16
			switch {
			case r >= '0' && r <= '9':
				n += int(r - '0')
			default:
				n += int(r-'a') + 10
			}
		}
		return float64(n) / 255
	}
	return 0.2126*v(1) + 0.7152*v(3) + 0.0722*v(5)
}

func TestSlug(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Dusk", "dusk"},
		{"  Warm Parchment  ", "warm-parchment"},
		{"Ámbar y Niebla", "ámbar-y-niebla"},
		{"a/b\\c", "a-b-c"},
		{"...", ""},
		{"", ""},
	} {
		if got := Slug(c.in); got != c.want {
			t.Errorf("Slug(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
