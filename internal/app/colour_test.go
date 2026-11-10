package app

import "testing"

func TestCharacterColourIsHexOnly(t *testing.T) {
	f := newChatFixture(t)
	rin := f.npc(t, "Rin", "")
	if err := f.chars.SetColour(f.ctx, rin.ID, "#C33"); err != nil {
		t.Fatal(err)
	}
	if c, _ := f.chars.Get(f.ctx, rin.ID); c.Colour != "#cc3333" {
		t.Errorf("colour = %q", c.Colour)
	}
	for _, bad := range []string{"red", "rgb(1,2,3)", "#12345", "#123;}body{x:url(y)", "var(--x)"} {
		if err := f.chars.SetColour(f.ctx, rin.ID, bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	// Something that slipped into the column (an archive) never comes out.
	if _, err := f.st.DB().ExecContext(f.ctx, `UPDATE characters SET colour = 'red;x:y' WHERE id = ?`, rin.ID); err != nil {
		t.Fatal(err)
	}
	if c, _ := f.chars.Get(f.ctx, rin.ID); c.Colour != "" {
		t.Errorf("stored junk came out as %q", c.Colour)
	}
	if err := f.chars.SetColour(f.ctx, rin.ID, ""); err != nil {
		t.Errorf("clearing: %v", err)
	}
}
