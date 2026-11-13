package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestMapImageRoundTrip(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	w, _ := st.CreateWorld(ctx, "Saltmarsh", "")
	if i, err := st.MapImageInfo(ctx, w.ID); err != nil || i.Has || i.Version != 0 {
		t.Fatalf("fresh: %+v %v", i, err)
	}
	v, err := st.SetMapImage(ctx, w.ID, "image/jpeg", []byte{1, 2, 3}, 0, 0, 1977, 2620)
	if err != nil || v != 1 {
		t.Fatalf("set: %d %v", v, err)
	}
	i, _ := st.MapImageInfo(ctx, w.ID)
	if !i.Has || i.W != 1977 || i.H != 2620 || i.Version != 1 {
		t.Errorf("info %+v", i)
	}
	mime, data, _ := st.MapImage(ctx, w.ID)
	if mime != "image/jpeg" || len(data) != 3 {
		t.Errorf("image %q %v", mime, data)
	}
	if err := st.ClearMapImage(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	if i, _ := st.MapImageInfo(ctx, w.ID); i.Has || i.Version != 2 {
		t.Errorf("cleared %+v", i)
	}
	if _, err := st.MapImageInfo(ctx, "wld_nope"); err != ErrNotFound {
		t.Errorf("missing world: %v", err)
	}
}
