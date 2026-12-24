package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

func TestDeletedWorldComesBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ipg-rp.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	worlds := NewWorldService(st)
	SetDeletedDir(worlds, DeletedDir(path))
	backups := NewBackupService(st, path, nil, func() {})
	w, _ := worlds.Create(ctx, `Salt: "Marsh"`, "Wet.")
	worlds.Update(ctx, w.ID, w.Name, "Wet.", "The dead stay dead.")
	sc, _ := st.OpenScene(ctx, w.ID)
	st.AppendMessage(ctx, store.NewMessage{WorldID: w.ID, SceneID: sc.ID, Role: store.RoleNarrator, Swipes: []string{"Rain."}})

	file, err := worlds.Delete(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d := backups.Status(ctx).Deleted; len(d) != 1 || d[0].File != file || d[0].Name != "Salt Marsh" {
		t.Fatalf("deleted = %+v", d)
	}
	if _, err := backups.BringBack(ctx, "../ipg-rp.db"); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Errorf("a file outside the folder: %v", err)
	}
	back, err := backups.BringBack(ctx, file)
	if err != nil || back.Name != w.Name || back.Rules != "The dead stay dead." {
		t.Fatalf("BringBack = %+v, %v", back, err)
	}
	if has, _ := st.HasMessages(ctx, back.ID); !has {
		t.Error("the story did not come back")
	}
	if d := backups.Status(ctx).Deleted; len(d) != 0 {
		t.Errorf("still listed: %+v", d)
	}
}

// A world that cannot be kept is not deleted.
func TestDeleteRefusedWhenTheWorldCannotBeKept(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	ctx := context.Background()
	worlds := NewWorldService(st)
	blocked := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocked, nil, 0o600)
	SetDeletedDir(worlds, filepath.Join(blocked, "deleted"))
	w, _ := worlds.Create(ctx, "Saltmarsh", "")
	if _, err := worlds.Delete(ctx, w.ID); apperr.CodeOf(err) != apperr.CodeBackupFailed {
		t.Errorf("Delete = %v", err)
	}
	if _, err := worlds.Get(ctx, w.ID); err != nil {
		t.Errorf("the world is gone: %v", err)
	}
}

func TestRestoreRestartsAndEmptyNeedsDamage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ipg-rp.db")
	st, _ := store.Open(path)
	defer st.Close()
	ctx := context.Background()
	st.CreateWorld(ctx, "W", "")
	restarts := 0
	s := NewBackupService(st, path, nil, func() { restarts++ })
	if err := s.Restore(ctx, ""); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("starting empty over a good database: %v", err)
	}
	status, err := s.BackUpNow(ctx)
	if err != nil || len(status.Backups) != 1 {
		t.Fatalf("BackUpNow = %+v, %v", status, err)
	}
	if err := s.Restore(ctx, status.Backups[0].Name); err != nil || restarts != 1 {
		t.Errorf("Restore: %v, %d restarts", err, restarts)
	}
}
