package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func openFile(t *testing.T, path string) *Store {
	t.Helper()
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func names(t *testing.T, st *Store) (out []string) {
	t.Helper()
	ws, err := st.Worlds(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range ws {
		out = append(out, w.Name)
	}
	return out
}

func TestDailyBackupAndRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ipg-rp.db")
	ctx, day := context.Background(), time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	st := openFile(t, path)
	if err := DailyBackup(path, day); err != nil || len(Backups(path)) != 0 {
		t.Fatalf("an empty app was backed up: %v %v", Backups(path), err)
	}
	st.CreateWorld(ctx, "Kept", "")
	for range 2 { // the second the same day changes nothing
		if err := DailyBackup(path, day); err != nil {
			t.Fatal(err)
		}
	}
	bs := Backups(path)
	if len(bs) != 1 || bs[0].Kind != BackupDaily {
		t.Fatalf("backups = %+v", bs)
	}
	st.CreateWorld(ctx, "Later", "")
	if err := PlanRestore(path, bs[0].Name); err != nil {
		t.Fatal(err)
	}
	st.Close()
	if err := ApplyRestore(path, day); err != nil {
		t.Fatal(err)
	}
	st = openFile(t, path)
	if got := names(t, st); len(got) != 1 || got[0] != "Kept" {
		t.Errorf("after the restore: %v", got)
	}
	st.Close()
	// What it replaced is a backup too, and can be put back.
	var replaced string
	for _, b := range Backups(path) {
		if b.Kind == BackupReplaced {
			replaced = b.Name
		}
	}
	if err := PlanRestore(path, replaced); err != nil {
		t.Fatal(err)
	}
	if err := ApplyRestore(path, day.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	st = openFile(t, path)
	defer st.Close()
	if got := names(t, st); len(got) != 2 {
		t.Errorf("after undoing the restore: %v", got)
	}
	for i := range 10 {
		if err := DailyBackup(path, day.AddDate(0, 0, i)); err != nil {
			t.Fatal(err)
		}
	}
	daily := 0
	for _, b := range Backups(path) {
		if b.Kind == BackupDaily {
			daily++
		}
	}
	if daily != keepOf[BackupDaily] {
		t.Errorf("kept %d daily copies", daily)
	}
}

func TestDamagedDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ipg-rp.db")
	if err := os.WriteFile(path, make([]byte, 8192), 0o600); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(path, []byte("this is certainly not a database, not even close to being one..."), 0o600)
	if _, err := Open(path); !IsDamaged(err) {
		t.Fatalf("Open = %v, want a damaged file", err)
	}
	// A damaged backup is refused before anything is touched.
	os.MkdirAll(BackupDir(path), 0o755)
	bad := "ipg-rp-daily-20261201.db"
	os.WriteFile(filepath.Join(BackupDir(path), bad), []byte("neither is this one, whatever its name says about it being so"), 0o600)
	if err := PlanRestore(path, bad); !errors.Is(err, ErrBackupDamaged) {
		t.Errorf("a damaged backup: %v", err)
	}
	if err := PlanRestore(path, "../ipg-rp.db"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a path outside the backups: %v", err)
	}
	// Starting empty sets the damaged file aside.
	if err := PlanRestore(path, ""); err != nil {
		t.Fatal(err)
	}
	if err := ApplyRestore(path, time.Now()); err != nil {
		t.Fatal(err)
	}
	st := openFile(t, path)
	st.Close()
	if bs := Backups(path); len(bs) != 2 {
		t.Errorf("the damaged file was not kept: %+v", bs)
	}
}
