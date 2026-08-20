package store

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestPortraitRoundTrip(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	// A character starts with no portrait, and that is not an error: most of the cast will
	// never have one.
	mime, data, err := s.Portrait(ctx, pc.ID)
	if err != nil {
		t.Fatalf("Portrait on a bare character: %v", err)
	}
	if mime != "" || len(data) != 0 {
		t.Fatalf("expected no portrait, got %q and %d bytes", mime, len(data))
	}

	first := []byte("pretend-jpeg-one")
	v1, err := s.SetPortrait(ctx, pc.ID, "image/jpeg", first)
	if err != nil {
		t.Fatalf("SetPortrait: %v", err)
	}
	if v1 != 1 {
		t.Errorf("first version = %d, want 1", v1)
	}

	mime, data, err = s.Portrait(ctx, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if mime != "image/jpeg" || !bytes.Equal(data, first) {
		t.Fatalf("read back %q / %q", mime, data)
	}

	// The version has to move on every write, or the frontend's id+version cache would keep
	// serving the face that was just replaced.
	v2, err := s.SetPortrait(ctx, pc.ID, "image/jpeg", []byte("pretend-jpeg-two"))
	if err != nil {
		t.Fatal(err)
	}
	if v2 <= v1 {
		t.Errorf("version did not advance: %d then %d", v1, v2)
	}

	loaded, err := s.PlayerCharacter(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.HasPortrait || loaded.PortraitVersion != v2 {
		t.Errorf("character reports hasPortrait=%v version=%d, want true/%d",
			loaded.HasPortrait, loaded.PortraitVersion, v2)
	}
}

func TestClearPortraitAdvancesVersion(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	v, err := s.SetPortrait(ctx, pc.ID, "image/jpeg", []byte("face"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ClearPortrait(ctx, pc.ID); err != nil {
		t.Fatalf("ClearPortrait: %v", err)
	}

	mime, data, err := s.Portrait(ctx, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if mime != "" || len(data) != 0 {
		t.Errorf("portrait survived clearing: %q / %d bytes", mime, len(data))
	}

	loaded, err := s.PlayerCharacter(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.HasPortrait {
		t.Error("character still reports a portrait")
	}
	// Clearing is a change like any other: a stale cache must not keep showing the old face.
	if loaded.PortraitVersion <= v {
		t.Errorf("version did not advance on clear: %d then %d", v, loaded.PortraitVersion)
	}
}

func TestPortraitOfUnknownCharacter(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	if _, _, err := s.Portrait(ctx, "chr_nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Portrait: %v, want ErrNotFound", err)
	}
	if _, err := s.SetPortrait(ctx, "chr_nobody", "image/jpeg", []byte("x")); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetPortrait: %v, want ErrNotFound", err)
	}
	if err := s.ClearPortrait(ctx, "chr_nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ClearPortrait: %v, want ErrNotFound", err)
	}
}

func TestNPCsCarryPortraitState(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	torvin, err := s.CreateNPC(ctx, c.ID, "Torvin", "A greying smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetPortrait(ctx, torvin.ID, "image/jpeg", []byte("smith")); err != nil {
		t.Fatal(err)
	}

	npcs, err := s.NPCs(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(npcs) != 1 {
		t.Fatalf("npcs %+v", npcs)
	}
	if !npcs[0].HasPortrait || npcs[0].PortraitVersion != 1 {
		t.Errorf("listed NPC lost its portrait state: %+v", npcs[0])
	}
}
