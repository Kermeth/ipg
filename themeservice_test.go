package main

import (
	"context"
	"path/filepath"
	"testing"

	"ipg/internal/store"
	"ipg/internal/theme"
)

func newThemeService(t *testing.T) (*ThemeService, context.Context) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return NewThemeService(st), context.Background()
}

func TestFreshInstallOffersTheBuiltInsAndDefaults(t *testing.T) {
	s, ctx := newThemeService(t)
	set, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Palettes) != len(theme.BuiltIn()) {
		t.Errorf("palettes = %d, want the built-ins", len(set.Palettes))
	}
	if set.ActiveID != theme.DefaultID {
		t.Errorf("activeId = %q", set.ActiveID)
	}
}

func TestSavingAPaletteMakesItActiveAndPersists(t *testing.T) {
	s, ctx := newThemeService(t)
	set, err := s.Save(ctx, theme.Palette{
		Name: "Warm Parchment", Action: "#ABC", Speech: "#fff", Plain: "#c0c0c0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if set.ActiveID != "warm-parchment" {
		t.Fatalf("activeId = %q, want the palette just saved", set.ActiveID)
	}
	saved := set.Palettes[len(set.Palettes)-1]
	if saved.BuiltIn {
		t.Error("a user palette was marked built-in")
	}
	// Normalisation happens on the way in, so what comes back is one representation.
	if saved.Action != "#aabbcc" {
		t.Errorf("action = %q, want the expanded form", saved.Action)
	}

	// Editing by id replaces rather than appends.
	before := len(set.Palettes)
	set, err = s.Save(ctx, theme.Palette{
		ID: saved.ID, Name: "Warm Parchment", Action: "#111111", Speech: "#fff", Plain: "#c0c0c0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Palettes) != before {
		t.Errorf("palettes = %d, want %d — editing appended instead of replacing", len(set.Palettes), before)
	}
	if set.Palettes[len(set.Palettes)-1].Action != "#111111" {
		t.Error("the edit did not land")
	}

	// A second palette with the same name gets its own id rather than overwriting the first.
	set, err = s.Save(ctx, theme.Palette{
		Name: "Warm Parchment", Action: "#222222", Speech: "#fff", Plain: "#c0c0c0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if set.ActiveID != "warm-parchment-2" {
		t.Errorf("second palette id = %q", set.ActiveID)
	}
}

// A built-in is a fixed point: a palette named Ink that is not Ink would make every
// description of the app's own defaults wrong.
func TestBuiltInsCannotBeEditedOrDeleted(t *testing.T) {
	s, ctx := newThemeService(t)
	if _, err := s.Save(ctx, theme.Palette{
		ID: theme.DefaultID, Name: "Ink", Action: "#fff", Speech: "#fff", Plain: "#fff",
	}); err == nil {
		t.Error("a built-in was overwritten")
	}
	if _, err := s.Delete(ctx, theme.DefaultID); err == nil {
		t.Error("a built-in was deleted")
	}
}

func TestDeletingTheActivePaletteFallsBackToTheDefault(t *testing.T) {
	s, ctx := newThemeService(t)
	set, err := s.Save(ctx, theme.Palette{Name: "Dusk", Action: "#aaa", Speech: "#fff", Plain: "#ccc"})
	if err != nil {
		t.Fatal(err)
	}
	if set.ActiveID != "dusk" {
		t.Fatalf("activeId = %q", set.ActiveID)
	}

	set, err = s.Delete(ctx, "dusk")
	if err != nil {
		t.Fatal(err)
	}
	if set.ActiveID != theme.DefaultID {
		t.Errorf("activeId = %q after deleting the active palette", set.ActiveID)
	}
	if containsPalette(set.Palettes, "dusk") {
		t.Error("the deleted palette is still listed")
	}
	if _, err := s.Delete(ctx, "dusk"); err == nil {
		t.Error("deleting a palette twice succeeded")
	}
}

func TestRejectsWhatIsNotAColour(t *testing.T) {
	s, ctx := newThemeService(t)
	// The value is written into a CSS custom property, so this is the boundary that matters.
	if _, err := s.Save(ctx, theme.Palette{
		Name: "Nope", Action: "#fff; background: url(http://example.invalid/)",
		Speech: "#fff", Plain: "#fff",
	}); err == nil {
		t.Error("a CSS declaration was accepted as a colour")
	}
	if _, err := s.SetActive(ctx, "does-not-exist"); err == nil {
		t.Error("an unknown palette was made active")
	}
}

// A preference blob must never be the thing that stops the settings screen opening.
func TestCorruptPaletteBlobDegradesToTheBuiltIns(t *testing.T) {
	s, ctx := newThemeService(t)
	if err := s.st.SetSetting(ctx, keyPalettes, "{not json at all"); err != nil {
		t.Fatal(err)
	}
	set, err := s.List(ctx)
	if err != nil {
		t.Fatalf("List failed on a corrupt blob: %v", err)
	}
	if len(set.Palettes) != len(theme.BuiltIn()) {
		t.Errorf("palettes = %d, want the built-ins", len(set.Palettes))
	}
	// And the next save repairs it.
	if _, err := s.Save(ctx, theme.Palette{Name: "Dusk", Action: "#aaa", Speech: "#fff", Plain: "#ccc"}); err != nil {
		t.Fatal(err)
	}
	if set, _ := s.List(ctx); len(set.Palettes) != len(theme.BuiltIn())+1 {
		t.Error("the blob was not repaired by saving")
	}
}
