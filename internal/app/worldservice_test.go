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
	got, err := s.Update(ctx, w.ID, "Saltmarsh Bay", "a port", "The dead stay dead.\n")
	if err != nil || got.Name != "Saltmarsh Bay" || got.Description != "a port" || got.Rules != "The dead stay dead." {
		t.Fatalf("Update = %+v, %v", got, err)
	}
	if _, err := s.Delete(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("List after delete = %+v, %v", list, err)
	}
}

func TestWorldExportImport(t *testing.T) {
	f := newChatFixture(t)
	ws := NewWorldService(f.st)
	mira := f.npc(t, "Mira", "")
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	f.model.replies = []string{"Mira nods."}
	f.chat.Send(f.ctx, f.world.ID, "Hello.", mira.ID)

	data, name, err := ws.exportBytes(f.ctx, f.world.ID)
	if err != nil || name != "Saltmarsh" {
		t.Fatalf("export: %v %q", err, name)
	}
	w, err := ws.Import(f.ctx, string(data))
	if err != nil {
		t.Fatal(err)
	}
	if w.ID == f.world.ID || w.Name != "Saltmarsh (imported)" {
		t.Errorf("imported = %+v", w)
	}
	// The imported world plays on: its transcript, cast and presence came along.
	v, err := f.chat.View(f.ctx, w.ID)
	if err != nil || len(v.Messages) != 2 || len(v.Cast) != 2 || !entry(v.Cast, "Mira").Present {
		t.Fatalf("imported view: %v %+v", err, v)
	}
	f.model.replies = []string{"Mira smiles."}
	if v, err = f.chat.Send(f.ctx, w.ID, "Again.", v.Cast[1].ID); err != nil || len(v.Messages) != 4 {
		t.Errorf("playing the import: %v", err)
	}
	if _, err := ws.Import(f.ctx, `{"format":"nope"}`); apperr.CodeOf(err) != apperr.CodeNotAWorld {
		t.Errorf("not a world: %v", err)
	}
	if got := fileSafe(` A/B:"C"? `); got != "ABC" {
		t.Errorf("fileSafe = %q", got)
	}
}
