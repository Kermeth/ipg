package app

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
)

func TestPlacesHaveBackdrops(t *testing.T) {
	f := newChatFixture(t)
	ps := NewPortraitService(f.st)
	inn, err := f.st.CreateLocation(f.ctx, f.world.ID, "Inn", "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	v, err := ps.SetBackdrop(f.ctx, inn.ID, pngDataURL(t, 2400, 1200))
	if err != nil || v != 1 {
		t.Fatalf("set: v %d, err %v", v, err)
	}
	l, _ := f.st.Location(f.ctx, inn.ID)
	if !l.HasBackdrop || l.BackdropVersion != 1 {
		t.Errorf("location = %+v", l)
	}
	if uri, _ := ps.GetBackdrop(f.ctx, inn.ID); !strings.HasPrefix(uri, "data:image/jpeg;base64,") {
		t.Errorf("backdrop = %.40q", uri)
	}
	if _, err := ps.SetBackdrop(f.ctx, inn.ID, "data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte("<svg/>"))); err == nil {
		t.Error("not an image was stored")
	}

	// From a link, through the guarded fetch.
	var asked string
	ps.fetch = func(_ context.Context, link string) ([]byte, error) {
		asked = link
		raw, _ := decodeDataURL(pngDataURL(t, 64, 32))
		return raw, nil
	}
	if v, err := ps.FetchBackdrop(f.ctx, inn.ID, " https://img.example/inn.jpg "); err != nil || v != 2 || asked != "https://img.example/inn.jpg" {
		t.Errorf("fetch: v %d, err %v, asked %q", v, err, asked)
	}

	// A stored type that is not one the app writes never reaches the page.
	if _, err := f.st.DB().ExecContext(f.ctx, `UPDATE locations SET backdrop_mime = 'text/html' WHERE id = ?`, inn.ID); err != nil {
		t.Fatal(err)
	}
	if uri, _ := ps.GetBackdrop(f.ctx, inn.ID); !strings.HasPrefix(uri, "data:image/jpeg;") {
		t.Errorf("junk type came out: %.40q", uri)
	}

	if err := ps.ClearBackdrop(f.ctx, inn.ID); err != nil {
		t.Fatal(err)
	}
	l, _ = f.st.Location(f.ctx, inn.ID)
	if uri, _ := ps.GetBackdrop(f.ctx, inn.ID); l.HasBackdrop || l.BackdropVersion != 3 || uri != "" {
		t.Errorf("cleared: %+v %q", l, uri)
	}
	if _, err := ps.SetBackdrop(f.ctx, "loc_missing", pngDataURL(t, 10, 10)); err == nil {
		t.Error("stored a backdrop for no place")
	}
}
