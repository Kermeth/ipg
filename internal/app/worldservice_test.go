package app

import (
	"context"
	"path/filepath"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

func newWorldService(t *testing.T) (*WorldService, context.Context) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return NewWorldService(st), context.Background()
}

func TestWorldServiceCodesItsFailures(t *testing.T) {
	s, ctx := newWorldService(t)

	if _, err := s.Create(ctx, "  ", ""); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("blank name: %v, want %s", err, apperr.CodeInvalidInput)
	}
	if _, err := s.Get(ctx, "wld_missing"); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("missing world: %v, want %s", err, apperr.CodeNotFound)
	}

	w, err := s.Create(ctx, "Saltmarsh", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Update(ctx, w.ID, "Saltmarsh Bay", "a port")
	if err != nil || got.Name != "Saltmarsh Bay" || got.Description != "a port" {
		t.Fatalf("Update = %+v, %v", got, err)
	}
	if err := s.Delete(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("List after delete = %+v, %v", list, err)
	}
}
