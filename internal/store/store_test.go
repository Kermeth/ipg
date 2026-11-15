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

	if err := st.UpdateWorld(ctx, w.ID, "Saltmarsh Bay", "renamed"); err != nil {
		t.Fatal(err)
	}
	list, err := st.Worlds(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "Saltmarsh Bay" {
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
