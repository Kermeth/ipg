package app

import (
	"context"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

// WorldService creates, lists and edits worlds — the container everything else hangs off.
type WorldService struct {
	st *store.Store
}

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

// Update renames a world or rewrites its description.
func (s *WorldService) Update(ctx context.Context, id, name, description string) (store.World, error) {
	if blank(name) {
		return store.World{}, apperr.New(apperr.CodeInvalidInput, "world name is empty")
	}
	if err := s.st.UpdateWorld(ctx, id, name, description); err != nil {
		return store.World{}, codedStorageErr(err)
	}
	return s.Get(ctx, id)
}

// Delete removes a world and, by cascade, everything in it.
func (s *WorldService) Delete(ctx context.Context, id string) error {
	if err := s.st.DeleteWorld(ctx, id); err != nil {
		return codedStorageErr(err)
	}
	return nil
}
