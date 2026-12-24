package app

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

// WorldService creates, lists and edits worlds — the container everything else hangs off.
type WorldService struct {
	st *store.Store
	// deleted is where a world is kept when it is deleted; "" keeps none (tests).
	deleted string
}

// SetDeletedDir says where deleted worlds are kept.
func SetDeletedDir(s *WorldService, dir string) { s.deleted = dir }

// NewWorldService builds the service over an open store.
func NewWorldService(st *store.Store) *WorldService { return &WorldService{st: st} }

// List returns every world, most recently updated first.
func (s *WorldService) List(ctx context.Context) ([]store.World, error) {
	ws, err := s.st.Worlds(ctx)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	return ws, nil
}

// Get returns one world.
func (s *WorldService) Get(ctx context.Context, id string) (store.World, error) {
	w, err := s.st.World(ctx, id)
	if err != nil {
		return store.World{}, codedStorageErr(err)
	}
	return w, nil
}

// Create makes a world. A blank name is refused as input, not as a storage failure.
func (s *WorldService) Create(ctx context.Context, name, description string) (store.World, error) {
	if blank(name) {
		return store.World{}, apperr.New(apperr.CodeInvalidInput, "world name is empty")
	}
	w, err := s.st.CreateWorld(ctx, name, description)
	if err != nil {
		return store.World{}, codedStorageErr(err)
	}
	return w, nil
}

// Update rewrites a world's name, description and rules (one a line).
func (s *WorldService) Update(ctx context.Context, id, name, description, rules string) (store.World, error) {
	if blank(name) {
		return store.World{}, apperr.New(apperr.CodeInvalidInput, "world name is empty")
	}
	if err := s.st.UpdateWorld(ctx, id, name, description, rules); err != nil {
		return store.World{}, codedStorageErr(err)
	}
	return s.Get(ctx, id)
}

// Delete removes a world and, by cascade, everything in it. The world is written to a file
// first, whose name it returns so BackupService.BringBack can undo it; a world that cannot be
// kept is not deleted.
func (s *WorldService) Delete(ctx context.Context, id string) (string, error) {
	file := ""
	if s.deleted != "" {
		data, name, err := s.exportBytes(ctx, id)
		if err != nil {
			return "", err
		}
		if file, err = keepDeletedWorld(s.deleted, name, data, time.Now()); err != nil {
			return "", apperr.Wrap(apperr.CodeBackupFailed, err)
		}
	}
	if err := s.st.DeleteWorld(ctx, id); err != nil {
		return "", codedStorageErr(err)
	}
	return file, nil
}

// ArchiveExtension is the file extension of an exported world.
const ArchiveExtension = ".ipgworld.json"

// exportBytes is a world's archive as JSON.
func (s *WorldService) exportBytes(ctx context.Context, worldID string) ([]byte, string, error) {
	w, err := s.st.World(ctx, worldID)
	if err != nil {
		return nil, "", codedStorageErr(err)
	}
	a, err := s.st.ExportWorld(ctx, worldID)
	if err != nil {
		return nil, "", codedStorageErr(err)
	}
	data, err := store.MarshalArchive(a)
	if err != nil {
		return nil, "", apperr.Wrap(apperr.CodeInternal, err)
	}
	return data, w.Name, nil
}

// Export asks where to save a world and writes it there. It returns the path, or "" when the
// user cancelled. Embeddings, tracker undo history, presets and settings are not included.
func (s *WorldService) Export(ctx context.Context, worldID string) (string, error) {
	data, name, err := s.exportBytes(ctx, worldID)
	if err != nil {
		return "", err
	}
	app := application.Get()
	if app == nil {
		return "", apperr.New(apperr.CodeInternal, "no app")
	}
	path, err := app.Dialog.SaveFile().
		SetFilename(fileSafe(name)+ArchiveExtension).
		AddFilter("ipg world", "*.json").
		PromptForSingleSelection()
	if err != nil || path == "" {
		return "", nil
	}
	if !strings.HasSuffix(strings.ToLower(path), ".json") {
		path += ArchiveExtension
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", apperr.Wrap(apperr.CodeStorage, err)
	}
	return path, nil
}

// Import adds the world in an exported file as a new world, with fresh ids, and returns it.
func (s *WorldService) Import(ctx context.Context, text string) (store.World, error) {
	a, err := store.ParseArchive([]byte(text))
	if err != nil {
		return store.World{}, apperr.New(apperr.CodeNotAWorld, "%v", err)
	}
	id, err := s.st.ImportWorld(ctx, a)
	if err != nil {
		if errors.Is(err, store.ErrNotAnArchive) {
			return store.World{}, apperr.New(apperr.CodeNotAWorld, "%v", err)
		}
		return store.World{}, codedStorageErr(err)
	}
	return s.Get(ctx, id)
}

// fileSafe makes a world name usable as a file name on every system.
func fileSafe(name string) string {
	r := strings.NewReplacer("<", "", ">", "", ":", "", "\"", "", "/", "", "\\", "", "|", "", "?", "", "*", "")
	name = strings.TrimSpace(r.Replace(name))
	if name == "" {
		return "world"
	}
	return name
}
