package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCardRoundTrips(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	// A character with nothing written reads as an empty card, not as an error.
	got, err := s.Card(ctx, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Empty() {
		t.Errorf("a fresh character has a card already: %+v", got)
	}

	want := Card{
		Appearance:    "Thick through the shoulders, two fingers short on the left hand.",
		Manner:        "Keeps working while you talk.",
		Background:    "Third generation at the Hollow Forge.",
		Beliefs:       "A debt is a debt.",
		Fears:         "That his son takes the guild's coin.",
		Relationships: "Mira, estranged. Guildmaster Vale, owes him.",
		Secrets:       "He forged the blade that killed the old duke.",
		Speech:        `"Empty pockets don't pay for steel."`,
	}
	if err := s.SetCard(ctx, pc.ID, want); err != nil {
		t.Fatal(err)
	}
	got, err = s.Card(ctx, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("card did not round trip:\n got %+v\nwant %+v", got, want)
	}
	if got.Empty() {
		t.Error("a written card reports itself empty")
	}

	// Every field must land in its own column. Writing eight strings through one positional
	// argument list is exactly where a transposition hides, and a transposed card is not an
	// error anywhere — it just makes the character subtly wrong forever.
	if got.Secrets != want.Secrets || got.Fears != want.Fears {
		t.Errorf("fields are crossed: secrets=%q fears=%q", got.Secrets, got.Fears)
	}

	if _, err := s.Card(ctx, "chr_nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Card on a missing character = %v, want ErrNotFound", err)
	}
	if err := s.SetCard(ctx, "chr_nope", want); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetCard on a missing character = %v, want ErrNotFound", err)
	}
	_ = c
}

// Cutting UTF-8 by bytes puts a replacement character in the middle of a Spanish word, which
// then reaches a prompt and a screen.
func TestCardFieldsAreTrimmedAtARuneBoundary(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	_, pc := newCampaign(t, s)

	long := strings.Repeat("ñ", MaxCardField+50)
	if err := s.SetCard(ctx, pc.ID, Card{Background: long}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Card(ctx, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(got.Background)); n != MaxCardField {
		t.Errorf("stored %d runes, want %d", n, MaxCardField)
	}
	if strings.ContainsRune(got.Background, '�') {
		t.Error("a rune was cut in half")
	}

	// Trimming is applied to the value, not to the field it happens to be in.
	if got := TrimField("  spaced  "); got != "spaced" {
		t.Errorf("TrimField = %q", got)
	}
}

func TestCardDiesWithTheCharacter(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	npc, err := s.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetCard(ctx, npc.ID, Card{Beliefs: "A debt is a debt."}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCharacter(ctx, c.ID, npc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Card(ctx, npc.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the card outlived the character: %v", err)
	}
}

// ForgettableWalkOns used to select eight columns where every other character read selected
// nine, so it reported Ephemeral:false for rows that are ephemeral by definition. The shared
// column list makes that impossible; this pins it.
func TestWalkOnScanReportsEphemeral(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	if _, err := s.CreateWalkOn(ctx, c.ID, "Bandit"); err != nil {
		t.Fatal(err)
	}
	doomed, err := s.ForgettableWalkOns(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(doomed) != 1 {
		t.Fatalf("forgettable = %d, want 1", len(doomed))
	}
	if !doomed[0].Ephemeral {
		t.Error("a walk-on came back marked permanent")
	}
	if doomed[0].Kind != KindNPC || doomed[0].CampaignID != c.ID {
		t.Errorf("walk-on scanned wrong: %+v", doomed[0])
	}
}

// Notes are stored beside the card and are not part of it. The separation is load-bearing:
// Card.Empty() gates whether a reading is even attempted, and (*Card).Fields() is what the
// prompt renderer walks — notes inside either one would reach a prompt during play.
func TestNotesRoundTrip(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	npc, err := s.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}

	if got, err := s.Notes(ctx, npc.ID); err != nil || got != "" {
		t.Fatalf("fresh notes = %q, %v; want empty", got, err)
	}

	const written = "  Blacksmith. Lost the forge to a debt.  "
	if err := s.SetNotes(ctx, npc.ID, written); err != nil {
		t.Fatal(err)
	}
	got, err := s.Notes(ctx, npc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Blacksmith. Lost the forge to a debt."; got != want {
		t.Errorf("notes = %q, want %q", got, want)
	}

	// Writing notes must not disturb the card, and an empty card must still read as empty.
	card, err := s.Card(ctx, npc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !card.Empty() {
		t.Errorf("notes leaked into the card: %+v", card)
	}
}

// Cut to runes, not bytes: halving a UTF-8 sequence produces a replacement character in the
// middle of a Spanish word, which then reaches a prompt and a screen.
func TestNotesTrimmedAtARuneBoundary(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	npc, err := s.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("ñ", MaxNotes+50)
	if err := s.SetNotes(ctx, npc.ID, long); err != nil {
		t.Fatal(err)
	}
	got, err := s.Notes(ctx, npc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(got)); n != MaxNotes {
		t.Errorf("notes kept %d runes, want %d", n, MaxNotes)
	}
	if strings.ContainsRune(got, '�') {
		t.Error("notes were cut mid-rune")
	}
}

func TestNotesDieWithTheCharacter(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	npc, err := s.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetNotes(ctx, npc.ID, "A smith with a debt."); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCharacter(ctx, c.ID, npc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Notes(ctx, npc.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("notes outlived the character: %v", err)
	}
	if err := s.SetNotes(ctx, npc.ID, "still here?"); !errors.Is(err, ErrNotFound) {
		t.Errorf("writing notes for a deleted character = %v, want ErrNotFound", err)
	}
}
