package app

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"ipg/internal/store"
)

// emptyDB is a database with every migration applied, made once. Applying them takes about
// 50 ms, which most tests here would otherwise pay each.
var emptyDB = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "ipg-test")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "empty.db")
	st, err := store.Open(path)
	if err != nil {
		return nil, err
	}
	// Closing folds the write-ahead log into the file.
	if err := st.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

// openTestStore opens a fresh database of the test's own, closed when it ends.
func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	data, err := emptyDB()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ipg.db")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}
