package store

import (
	"context"
	"errors"
	"testing"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	st, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestMigrationsApplyTwice(t *testing.T) {
	st := openTest(t)
	// A second pass must see every version as applied and do nothing.
	if err := st.migrate(":memory:"); err != nil {
		t.Fatalf("re-migrate: %v", err)
	}
}

func TestAtomicAndPreviewShareOnlyTheScopedStore(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	check := func(s *Store, want string) {
		t.Helper()
		if got, err := s.Setting(ctx, "key", "unset"); err != nil || got != want {
			t.Fatalf("setting = %q, want %q (%v)", got, want, err)
		}
	}
	write := func(tx *Store) error {
		if err := tx.Atomic(ctx, func(inner *Store) error {
			return inner.SetSetting(ctx, "key", "changed")
		}); err != nil {
			return err
		}
		check(tx, "changed")
		return nil
	}
	if err := st.Preview(ctx, write); err != nil {
		t.Fatal(err)
	}
	check(st, "unset")
	fail := errors.New("write failed")
	if err := st.Atomic(ctx, func(tx *Store) error {
		if err := write(tx); err != nil {
			return err
		}
		return fail
	}); !errors.Is(err, fail) {
		t.Fatalf("rollback: %v", err)
	}
	check(st, "unset")
	if err := st.Atomic(ctx, write); err != nil {
		t.Fatal(err)
	}
	check(st, "changed")
}

func TestSettingsRoundTrip(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	if v, _ := st.Setting(ctx, "k", "def"); v != "def" {
		t.Fatalf("unset setting = %q, want def", v)
	}
	if err := st.SetSetting(ctx, "k", "v1"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, "k", "v2"); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.Setting(ctx, "k", "def"); v != "v2" {
		t.Fatalf("setting = %q, want v2", v)
	}
}

func TestWorldCRUD(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()

	if _, err := st.CreateWorld(ctx, "   ", ""); err == nil {
		t.Fatal("blank name accepted")
	}
	w, err := st.CreateWorld(ctx, " Saltmarsh ", "a port town")
	if err != nil {
		t.Fatal(err)
	}
	if w.Name != "Saltmarsh" {
		t.Errorf("name not trimmed: %q", w.Name)
	}

	got, err := st.World(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The seed is stored as a signed integer and must come back bit-for-bit.
	if got.Seed != w.Seed {
		t.Errorf("seed round-trip: got %d want %d", got.Seed, w.Seed)
	}

	if err := st.UpdateWorld(ctx, w.ID, "Saltmarsh Bay", "renamed", " The dead stay dead.\n"); err != nil {
		t.Fatal(err)
	}
	list, err := st.Worlds(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "Saltmarsh Bay" || list[0].Rules != "The dead stay dead." {
		t.Fatalf("Worlds = %+v, %v", list, err)
	}

	if err := st.DeleteWorld(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.World(ctx, w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v, want ErrNotFound", err)
	}
	if err := st.DeleteWorld(ctx, w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v, want ErrNotFound", err)
	}
}
