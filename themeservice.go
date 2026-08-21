package main

import (
	"context"
	"encoding/json"
	"fmt"

	"ipg/internal/apperr"
	"ipg/internal/store"
	"ipg/internal/theme"
)

// Theme settings keys.
const (
	keyPalette  = "ui.palette"  // the active palette's id
	keyPalettes = "ui.palettes" // custom palettes, as a JSON array
)

// MaxCustomPalettes caps how many a user can keep.
//
// Not a storage concern — the blob is tiny — but a picker with a hundred entries is a picker
// nobody chooses from, and a limit is kinder than a list that quietly becomes unusable.
const MaxCustomPalettes = 24

// PaletteSet is every palette the UI can offer, plus which one is in use.
//
// Mutations return the whole set rather than an acknowledgement, so the screen never has to
// reconstruct what the backend now believes — the same shape AddTrait uses for tags.
type PaletteSet struct {
	Palettes []theme.Palette `json:"palettes"`
	// ActiveID is the palette actually in force. It is resolved, not merely echoed: a
	// selection pointing at a palette that has since been deleted comes back as the default,
	// so the UI can never show a dangling choice.
	ActiveID string `json:"activeId"`
}

// ThemeService owns the colours the transcript is read in.
type ThemeService struct {
	st *store.Store
}

// NewThemeService builds the service over an open store.
func NewThemeService(st *store.Store) *ThemeService { return &ThemeService{st: st} }

// List returns the built-in palettes followed by the user's own.
func (s *ThemeService) List(ctx context.Context) (PaletteSet, error) {
	custom, err := s.custom(ctx)
	if err != nil {
		return PaletteSet{}, err
	}
	active, err := s.st.Setting(ctx, keyPalette, theme.DefaultID)
	if err != nil {
		return PaletteSet{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	all := append(theme.BuiltIn(), custom...)
	if !containsPalette(all, active) {
		active = theme.DefaultID
	}
	return PaletteSet{Palettes: all, ActiveID: active}, nil
}

// SetActive records which palette the transcript is read in.
func (s *ThemeService) SetActive(ctx context.Context, id string) (PaletteSet, error) {
	set, err := s.List(ctx)
	if err != nil {
		return PaletteSet{}, err
	}
	if !containsPalette(set.Palettes, id) {
		return PaletteSet{}, apperr.New(apperr.CodeNotFound, "no palette %q", id)
	}
	if err := s.st.SetSetting(ctx, keyPalette, id); err != nil {
		return PaletteSet{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	set.ActiveID = id
	return set, nil
}

// Save creates or updates one of the user's own palettes and makes it active.
//
// Made active on save because saving a palette is how you look at it: a colour choice that
// does not immediately show itself is a colour choice made blind.
func (s *ThemeService) Save(ctx context.Context, p theme.Palette) (PaletteSet, error) {
	valid, err := theme.Validate(p)
	if err != nil {
		return PaletteSet{}, apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	// A built-in is a fixed point every campaign can be read in. Editing one would leave the
	// app with a palette named Ink that is not Ink; the UI offers "duplicate" instead.
	if theme.IsBuiltIn(valid.ID) {
		return PaletteSet{}, apperr.New(apperr.CodeInvalidInput, "%q is built in", valid.ID)
	}
	valid.BuiltIn = false

	custom, err := s.custom(ctx)
	if err != nil {
		return PaletteSet{}, err
	}

	if valid.ID == "" {
		valid.ID = s.freshID(valid.Name, custom)
	}
	replaced := false
	for i := range custom {
		if custom[i].ID == valid.ID {
			custom[i] = valid
			replaced = true
			break
		}
	}
	if !replaced {
		if len(custom) >= MaxCustomPalettes {
			return PaletteSet{}, apperr.New(apperr.CodeInvalidInput,
				"at most %d custom palettes", MaxCustomPalettes)
		}
		custom = append(custom, valid)
	}

	if err := s.putCustom(ctx, custom); err != nil {
		return PaletteSet{}, err
	}
	return s.SetActive(ctx, valid.ID)
}

// Delete removes one of the user's palettes.
//
// Deleting the active one falls back to the default rather than leaving the transcript
// pointing at nothing.
func (s *ThemeService) Delete(ctx context.Context, id string) (PaletteSet, error) {
	if theme.IsBuiltIn(id) {
		return PaletteSet{}, apperr.New(apperr.CodeInvalidInput, "%q is built in", id)
	}
	custom, err := s.custom(ctx)
	if err != nil {
		return PaletteSet{}, err
	}

	kept := make([]theme.Palette, 0, len(custom))
	found := false
	for _, p := range custom {
		if p.ID == id {
			found = true
			continue
		}
		kept = append(kept, p)
	}
	if !found {
		return PaletteSet{}, apperr.New(apperr.CodeNotFound, "no palette %q", id)
	}
	if err := s.putCustom(ctx, kept); err != nil {
		return PaletteSet{}, err
	}

	active, err := s.st.Setting(ctx, keyPalette, theme.DefaultID)
	if err != nil {
		return PaletteSet{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	if active == id {
		if err := s.st.SetSetting(ctx, keyPalette, theme.DefaultID); err != nil {
			return PaletteSet{}, apperr.Wrap(apperr.CodeStorage, err)
		}
	}
	return s.List(ctx)
}

// custom reads the user's palettes.
//
// A blob that will not parse is treated as no palettes rather than as a failure. This app
// writes that blob itself, so the case is close to impossible; if it ever happens, a theme
// preference must not be the thing that stops the settings screen from opening — and the next
// save overwrites it with something valid.
func (s *ThemeService) custom(ctx context.Context) ([]theme.Palette, error) {
	raw, err := s.st.Setting(ctx, keyPalettes, "")
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeStorage, err)
	}
	if raw == "" {
		return []theme.Palette{}, nil
	}
	var out []theme.Palette
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []theme.Palette{}, nil
	}
	// Validate on the way out as well as in: a palette that reached storage before a rule
	// existed must not be handed to the document as a colour.
	kept := make([]theme.Palette, 0, len(out))
	for _, p := range out {
		valid, err := theme.Validate(p)
		if err != nil || p.ID == "" || theme.IsBuiltIn(p.ID) {
			continue
		}
		valid.ID, valid.BuiltIn = p.ID, false
		kept = append(kept, valid)
	}
	return kept, nil
}

func (s *ThemeService) putCustom(ctx context.Context, palettes []theme.Palette) error {
	raw, err := json.Marshal(palettes)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, err)
	}
	if err := s.st.SetSetting(ctx, keyPalettes, string(raw)); err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	return nil
}

// freshID derives an id from the name, suffixing until it collides with nothing.
func (s *ThemeService) freshID(name string, custom []theme.Palette) string {
	base := theme.Slug(name)
	if base == "" {
		base = "palette"
	}
	taken := func(id string) bool {
		return theme.IsBuiltIn(id) || containsPalette(custom, id)
	}
	if !taken(base) {
		return base
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s-%d", base, n)
		if !taken(candidate) {
			return candidate
		}
	}
}

func containsPalette(palettes []theme.Palette, id string) bool {
	if id == "" {
		return false
	}
	for _, p := range palettes {
		if p.ID == id {
			return true
		}
	}
	return false
}
