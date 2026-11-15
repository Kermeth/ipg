package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// latestMigration is the newest embedded migration's version.
func latestMigration(t *testing.T) int {
	t.Helper()
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	return ms[len(ms)-1].version
}

// forgetLatest makes the database at path record the newest migration as not applied, so
// the next Open finds it pending. Its effect stays, so re-applying it may fail; the backup is
// taken before that, which is the point.
func forgetLatest(t *testing.T, path string, version int) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version = ?`, version); err != nil {
		t.Fatal(err)
	}
}

func TestFirstRunMakesNoBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ipg-rp.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	if _, err := os.Stat(BackupDir(path)); !os.IsNotExist(err) {
		t.Fatalf("a fresh database was backed up: %v", err)
	}
}

// An update with a pending migration copies the database first, as it was before.
func TestUpdateBacksUpBeforeMigrating(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ipg-rp.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(t.Context(), "story", "kept"); err != nil {
		t.Fatal(err)
	}
	st.Close()
	v := latestMigration(t)
	forgetLatest(t, path, v)

	if st, err := Open(path); err == nil {
		st.Close()
	}

	backup := filepath.Join(BackupDir(path), fmt.Sprintf("ipg-rp-before-%03d.db", v))
	db, err := sql.Open("sqlite", backup)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var max int
	if err := db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&max); err != nil {
		t.Fatalf("reading the backup: %v", err)
	}
	if max != v-1 {
		t.Fatalf("backup is at version %d, want %d", max, v-1)
	}
	var story string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key = 'story'`).Scan(&story); err != nil || story != "kept" {
		t.Fatalf("backup lost the data: %q, %v", story, err)
	}
}

func TestPruneKeepsNewest(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"ipg-rp-before-007.db", "ipg-rp-before-012.db", "ipg-rp-before-020.db",
		"ipg-rp-before-029.db", "other-before-001.db"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pruneBackups(dir, "ipg-rp")
	left, _ := filepath.Glob(filepath.Join(dir, "*.db"))
	if len(left) != keepBackups+1 {
		t.Fatalf("left %v", left)
	}
	if _, err := os.Stat(filepath.Join(dir, "ipg-rp-before-007.db")); !os.IsNotExist(err) {
		t.Fatal("the oldest copy survived")
	}
	if _, err := os.Stat(filepath.Join(dir, "other-before-001.db")); err != nil {
		t.Fatal("another database's copy was pruned")
	}
}
