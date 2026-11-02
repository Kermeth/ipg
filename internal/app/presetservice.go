package app

import (
	"context"
	"encoding/json"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/preset"
	"ipg/internal/store"
)

// keyActivePreset is the settings key holding the active preset's id.
const keyActivePreset = "preset.active"

// maxPresetUpload caps an imported preset file as a string. Presets are text; 4 MiB is far
// beyond any real one.
const maxPresetUpload = 4 << 20

// PresetService owns presets: the built-in seeded copy, user edits, imports, and which one is
// active. Presets are global, shared by every world.
type PresetService struct {
	st *store.Store
}

// NewPresetService builds the service over an open store.
func NewPresetService(st *store.Store) *PresetService { return &PresetService{st: st} }

// PresetSummary is one row of the preset list.
type PresetSummary struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
	// Outdated means this preset was seeded from an older built-in and can be reset to the
	// current one.
	Outdated bool `json:"outdated"`
}

// PresetView is one preset for the editor.
type PresetView struct {
	PresetSummary
	Preset preset.Preset `json:"preset"`
}

// PresetImport is the result of importing a SillyTavern preset.
type PresetImport struct {
	View     PresetView       `json:"view"`
	Warnings []preset.Warning `json:"warnings"`
}

// List returns every preset, seeding the built-in on first use.
func (s *PresetService) List(ctx context.Context) ([]PresetSummary, error) {
	rows, err := ensurePresets(ctx, s.st)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	active, err := activePresetID(ctx, s.st, rows)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	out := make([]PresetSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, summarise(r, active))
	}
	return out, nil
}

// Get returns one preset for editing.
func (s *PresetService) Get(ctx context.Context, id string) (PresetView, error) {
	return s.view(ctx, id)
}

// Save stores an edited preset. The pick-one rule and a chat-history marker are enforced here,
// whatever the editor sent.
func (s *PresetService) Save(ctx context.Context, id string, p preset.Preset) (PresetView, error) {
	if blank(p.Name) {
		return PresetView{}, apperr.New(apperr.CodeInvalidInput, "preset name is empty")
	}
	row, err := s.st.Preset(ctx, id)
	if err != nil {
		return PresetView{}, codedStorageErr(err)
	}
	p = p.Normalise()
	data, err := json.Marshal(p)
	if err != nil {
		return PresetView{}, apperr.Wrap(apperr.CodeInternal, err)
	}
	if _, err := s.st.UpdatePreset(ctx, id, p.Name, string(data), row.BuiltinVersion); err != nil {
		return PresetView{}, codedStorageErr(err)
	}
	return s.view(ctx, id)
}

// Duplicate copies a preset under a new name.
func (s *PresetService) Duplicate(ctx context.Context, id string) (PresetView, error) {
	v, err := s.view(ctx, id)
	if err != nil {
		return PresetView{}, err
	}
	v.Preset.Name = strings.TrimSpace(v.Preset.Name) + " (copy)"
	return s.create(ctx, v.Preset, 0)
}

// NewFromBuiltin adds a fresh copy of the built-in preset.
func (s *PresetService) NewFromBuiltin(ctx context.Context) (PresetView, error) {
	return s.create(ctx, preset.Default(), preset.BuiltinVersion)
}

// ResetToBuiltin replaces a preset's content with the current built-in, keeping its name.
func (s *PresetService) ResetToBuiltin(ctx context.Context, id string) (PresetView, error) {
	row, err := s.st.Preset(ctx, id)
	if err != nil {
		return PresetView{}, codedStorageErr(err)
	}
	p := preset.Default()
	p.Name = row.Name
	data, _ := json.Marshal(p.Normalise())
	if _, err := s.st.UpdatePreset(ctx, id, row.Name, string(data), preset.BuiltinVersion); err != nil {
		return PresetView{}, codedStorageErr(err)
	}
	return s.view(ctx, id)
}

// AddBuiltinBlocks brings blocks the built-in has gained into a preset seeded from an older
// one, each next to where the built-in has it, without touching anything the user changed.
func (s *PresetService) AddBuiltinBlocks(ctx context.Context, id string) (PresetView, error) {
	row, err := s.st.Preset(ctx, id)
	if err != nil {
		return PresetView{}, codedStorageErr(err)
	}
	p, err := decodePreset(row)
	if err != nil {
		return PresetView{}, apperr.Wrap(apperr.CodeInternal, err)
	}
	p = preset.Merge(p, preset.Default())
	data, _ := json.Marshal(p.Normalise())
	if _, err := s.st.UpdatePreset(ctx, id, row.Name, string(data), preset.BuiltinVersion); err != nil {
		return PresetView{}, codedStorageErr(err)
	}
	return s.view(ctx, id)
}

// Delete removes a preset. The last one cannot go: something must always be active.
func (s *PresetService) Delete(ctx context.Context, id string) error {
	rows, err := ensurePresets(ctx, s.st)
	if err != nil {
		return codedStorageErr(err)
	}
	if len(rows) <= 1 {
		return apperr.New(apperr.CodeInvalidInput, "cannot delete the last preset")
	}
	if err := s.st.DeletePreset(ctx, id); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// SetActive makes a preset the one generations use.
func (s *PresetService) SetActive(ctx context.Context, id string) error {
	if _, err := s.st.Preset(ctx, id); err != nil {
		return codedStorageErr(err)
	}
	if err := s.st.SetSetting(ctx, keyActivePreset, id); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// Import reads a SillyTavern chat-completion preset (its JSON text) and stores it as a new
// preset. fileName names it, since ST keeps a preset's name only in its file name.
func (s *PresetService) Import(ctx context.Context, text, fileName string) (PresetImport, error) {
	if len(text) > maxPresetUpload {
		return PresetImport{}, apperr.New(apperr.CodeNotAPreset, "file too large")
	}
	name := strings.TrimSpace(strings.TrimSuffix(fileName, ".json"))
	if name == "" {
		name = "Imported preset"
	}
	p, warnings, err := preset.Import([]byte(text), name)
	if err != nil {
		return PresetImport{}, apperr.New(apperr.CodeNotAPreset, "%v", err)
	}
	v, err := s.create(ctx, p, 0)
	if err != nil {
		return PresetImport{}, err
	}
	if warnings == nil {
		warnings = []preset.Warning{}
	}
	return PresetImport{View: v, Warnings: warnings}, nil
}

func (s *PresetService) create(ctx context.Context, p preset.Preset, builtinVersion int) (PresetView, error) {
	p = p.Normalise()
	data, err := json.Marshal(p)
	if err != nil {
		return PresetView{}, apperr.Wrap(apperr.CodeInternal, err)
	}
	row, err := s.st.CreatePreset(ctx, p.Name, string(data), builtinVersion)
	if err != nil {
		return PresetView{}, codedStorageErr(err)
	}
	return s.view(ctx, row.ID)
}

func (s *PresetService) view(ctx context.Context, id string) (PresetView, error) {
	row, err := s.st.Preset(ctx, id)
	if err != nil {
		return PresetView{}, codedStorageErr(err)
	}
	p, err := decodePreset(row)
	if err != nil {
		return PresetView{}, apperr.Wrap(apperr.CodeInternal, err)
	}
	rows, err := s.st.Presets(ctx)
	if err != nil {
		return PresetView{}, codedStorageErr(err)
	}
	active, err := activePresetID(ctx, s.st, rows)
	if err != nil {
		return PresetView{}, codedStorageErr(err)
	}
	return PresetView{PresetSummary: summarise(row, active), Preset: p}, nil
}

func summarise(r store.StoredPreset, activeID string) PresetSummary {
	return PresetSummary{
		ID:       r.ID,
		Name:     r.Name,
		Active:   r.ID == activeID,
		Outdated: r.BuiltinVersion > 0 && r.BuiltinVersion < preset.BuiltinVersion,
	}
}

func decodePreset(r store.StoredPreset) (preset.Preset, error) {
	var p preset.Preset
	if err := json.Unmarshal([]byte(r.Data), &p); err != nil {
		return preset.Preset{}, err
	}
	p.Name = r.Name
	return p.Normalise(), nil
}

// ensurePresets seeds the built-in when there are no presets at all, and returns the list.
func ensurePresets(ctx context.Context, st *store.Store) ([]store.StoredPreset, error) {
	rows, err := st.Presets(ctx)
	if err != nil || len(rows) > 0 {
		return rows, err
	}
	p := preset.Default().Normalise()
	data, _ := json.Marshal(p)
	if _, err := st.CreatePreset(ctx, p.Name, string(data), preset.BuiltinVersion); err != nil {
		return nil, err
	}
	return st.Presets(ctx)
}

// activePresetID resolves the active preset, falling back to the first when the setting points
// at nothing (a deleted preset, or a fresh install).
func activePresetID(ctx context.Context, st *store.Store, rows []store.StoredPreset) (string, error) {
	id, err := st.Setting(ctx, keyActivePreset, "")
	if err != nil {
		return "", err
	}
	for _, r := range rows {
		if r.ID == id {
			return id, nil
		}
	}
	if len(rows) == 0 {
		return "", nil
	}
	return rows[0].ID, nil
}

// loadActivePreset is what a generation uses. Any failure falls back to the built-in: a broken
// preset row must never stop the story.
func loadActivePreset(ctx context.Context, st *store.Store) preset.Preset {
	rows, err := ensurePresets(ctx, st)
	if err != nil {
		return preset.Default()
	}
	id, err := activePresetID(ctx, st, rows)
	if err != nil {
		return preset.Default()
	}
	for _, r := range rows {
		if r.ID == id {
			if p, err := decodePreset(r); err == nil {
				return p
			}
		}
	}
	return preset.Default()
}
