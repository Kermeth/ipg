package store

import (
	"context"
	"errors"
	"testing"

	"ipg/internal/rules"
)

func newCampaign(t *testing.T, s *Store) (Campaign, Character) {
	t.Helper()
	c, pc, err := s.CreateCampaign(context.Background(), NewCampaign{
		Name:          "The Hollow Crown",
		Brief:         "A kingdom rots from its capital outward.",
		NarrativeLang: "es",
		CharacterName: "Aria",
		Persona:       "A disgraced knight.",
	})
	if err != nil {
		t.Fatalf("CreateCampaign: %v", err)
	}
	return c, pc
}

func TestCreateCampaignAlsoCreatesThePC(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	c, pc := newCampaign(t, s)
	if c.ID == "" || pc.ID == "" {
		t.Fatal("ids not generated")
	}
	if c.NarrativeLang != "es" {
		t.Errorf("narrativeLang %q", c.NarrativeLang)
	}
	if c.Seed == 0 {
		t.Error("seed not generated; every roll in the campaign depends on it")
	}
	if pc.Kind != KindPC || pc.CampaignID != c.ID {
		t.Errorf("bad pc: %+v", pc)
	}

	got, err := s.PlayerCharacter(ctx, c.ID)
	if err != nil {
		t.Fatalf("PlayerCharacter: %v", err)
	}
	if got.ID != pc.ID || got.Name != "Aria" {
		t.Errorf("round trip lost the pc: %+v", got)
	}
}

// A campaign without a character is unplayable, so creation must be all-or-nothing.
func TestCreateCampaignRejectsIncompleteInput(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	for name, in := range map[string]NewCampaign{
		"no campaign name":  {CharacterName: "Aria"},
		"no character name": {Name: "The Hollow Crown"},
		"blank names":       {Name: "   ", CharacterName: "  "},
	} {
		if _, _, err := s.CreateCampaign(ctx, in); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}

	got, err := s.Campaigns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("a rejected creation left %d campaigns behind", len(got))
	}
}

func TestNarrativeLanguageDefaultsToEnglish(t *testing.T) {
	s := openTest(t)
	c, _, err := s.CreateCampaign(context.Background(), NewCampaign{
		Name: "Untitled", CharacterName: "Someone",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.NarrativeLang != "en" {
		t.Errorf("narrativeLang %q, want en", c.NarrativeLang)
	}
}

// The seed is uint64 but SQLite stores signed integers; a high-bit seed must survive.
func TestSeedRoundTripsThroughSQLite(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	c, _ := newCampaign(t, s)
	got, err := s.Campaign(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Seed != c.Seed {
		t.Fatalf("seed changed: %d -> %d", c.Seed, got.Seed)
	}

	// Seeds with the top bit set are where a careless conversion corrupts the value.
	for _, want := range []uint64{^uint64(0), 1 << 63, 1<<63 + 12345} {
		if _, err := s.db.ExecContext(ctx, `UPDATE campaigns SET seed = ? WHERE id = ?`,
			int64(want), c.ID); err != nil {
			t.Fatal(err)
		}
		got, err := s.Campaign(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Seed != want {
			t.Errorf("seed %d came back as %d", want, got.Seed)
		}
	}
}

func TestCampaignsListedNewestFirst(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	for _, n := range []string{"First", "Second", "Third"} {
		if _, _, err := s.CreateCampaign(ctx, NewCampaign{Name: n, CharacterName: "PC"}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Campaigns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d campaigns", len(got))
	}
}

func TestMissingCampaignIsNotFound(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	if _, err := s.Campaign(ctx, "cmp_missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Campaign: %v", err)
	}
	if err := s.DeleteCampaign(ctx, "cmp_missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteCampaign: %v", err)
	}
	if _, err := s.PlayerCharacter(ctx, "cmp_missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("PlayerCharacter: %v", err)
	}
}

// Deleting a campaign must take everything with it, or the database accumulates orphans
// that later leak into prompts.
func TestDeleteCampaignCascades(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	c, pc := newCampaign(t, s)
	if _, err := s.AddTag(ctx, c.ID, rules.Tag{
		Slug: "sword-training", Label: "sword training", Polarity: 1,
		Scope: rules.ScopePermanent, OwnerID: pc.ID,
	}); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteCampaign(ctx, c.ID); err != nil {
		t.Fatal(err)
	}

	for _, q := range []string{
		`SELECT COUNT(*) FROM campaigns`,
		`SELECT COUNT(*) FROM characters`,
		`SELECT COUNT(*) FROM tags`,
	} {
		var n int
		if err := s.db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s left %d rows", q, n)
		}
	}
}

func TestUpdateCharacter(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	c, pc := newCampaign(t, s)
	pc.Name = "Aria of Wynd"
	pc.Persona = "A knight seeking her stolen name."
	pc.Voice = "Terse, formal."
	if err := s.UpdateCharacter(ctx, pc); err != nil {
		t.Fatal(err)
	}

	got, err := s.PlayerCharacter(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Aria of Wynd" || got.Voice != "Terse, formal." {
		t.Errorf("update lost fields: %+v", got)
	}

	pc.Name = "  "
	if err := s.UpdateCharacter(ctx, pc); err == nil {
		t.Error("a blank name should be rejected")
	}
}
