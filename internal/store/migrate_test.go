package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestMigrationsAreOrderedAndUnique(t *testing.T) {
	got, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	if len(got) < 2 {
		t.Fatalf("expected at least two migrations, got %d", len(got))
	}
	for i, m := range got {
		if m.sql == "" {
			t.Errorf("migration %d (%s) is empty", m.version, m.name)
		}
		if i > 0 && m.version <= got[i-1].version {
			t.Fatalf("migrations out of order at %d: %d after %d", i, m.version, got[i-1].version)
		}
	}
	if got[0].version != 1 {
		t.Errorf("first migration is %d, expected 1", got[0].version)
	}
}

func TestMigrationsAreRecordedAndNotReapplied(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ipg.db")

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	all, _ := loadMigrations()
	if count != len(all) {
		t.Fatalf("recorded %d migrations, expected %d", count, len(all))
	}
	s.Close()

	// Reopening must be a no-op. A migration re-applied would fail on the ALTER.
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen re-applied a migration: %v", err)
	}
	defer s2.Close()
	if err := s2.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != len(all) {
		t.Fatalf("reopen changed the record count to %d", count)
	}
}

// The case that forced the migration runner: a database created before versioning existed
// must upgrade in place rather than break. Simulated by applying only migration 001 by hand,
// exactly as the old code did, then opening it with the current code.
func TestPreVersioningDatabaseUpgradesInPlace(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")

	all, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(all[0].sql); err != nil {
		t.Fatalf("seeding legacy schema: %v", err)
	}
	// Seed a campaign and a turn using the OLD column set, with no speaker.
	if _, err := raw.Exec(
		`INSERT INTO campaigns (id, name, seed, created_at) VALUES ('c1','Legacy',1,0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(
		`INSERT INTO turns (id, campaign_id, idx, role, content, tokens)
		 VALUES ('t1','c1',0,'npc','Shut the door.',0)`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	// Opening with the current code must add the column and keep the data.
	s, err := Open(path)
	if err != nil {
		t.Fatalf("upgrading a pre-versioning database: %v", err)
	}
	defer s.Close()

	turns, err := s.RecentTurns(ctx, "c1", 10)
	if err != nil {
		t.Fatalf("reading turns after upgrade: %v", err)
	}
	if len(turns) != 1 || turns[0].Content != "Shut the door." {
		t.Fatalf("data lost in the upgrade: %+v", turns)
	}
	// The old row has no speaker, which the UI renders with its neutral fallback.
	if turns[0].Speaker != "" {
		t.Errorf("legacy turn invented a speaker: %q", turns[0].Speaker)
	}

	// And a new turn records one properly.
	if _, err := s.AppendTurn(ctx, TurnDraft{CampaignID: "c1", Role: RoleNPC, Speaker: "Torvin", Content: "Mind the cold."}); err != nil {
		t.Fatal(err)
	}
	turns, _ = s.RecentTurns(ctx, "c1", 10)
	if len(turns) != 2 || turns[1].Speaker != "Torvin" {
		t.Fatalf("speaker not stored after upgrade: %+v", turns)
	}
}

// The bug itself: who spoke must survive the session that recorded it.
func TestSpeakerSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ipg.db")

	var campaignID string
	func() {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		c, _, err := s.CreateCampaign(ctx, NewCampaign{Name: "Speakers", CharacterName: "Aria"})
		if err != nil {
			t.Fatal(err)
		}
		campaignID = c.ID
		for _, spec := range []struct{ role, speaker, content string }{
			{RolePlayer, "", "I ask Torvin about the mine."},
			{RoleNPC, "Torvin", "Nothing good comes out of that hole."},
			{RoleNarrator, "", "The fire pops."},
			{RoleNPC, "Barkeep", "Another round?"},
		} {
			if _, err := s.AppendTurn(ctx, TurnDraft{CampaignID: campaignID, Role: spec.role, Speaker: spec.speaker, Content: spec.content}); err != nil {
				t.Fatal(err)
			}
		}
	}()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	turns, err := s.RecentTurns(ctx, campaignID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 4 {
		t.Fatalf("got %d turns", len(turns))
	}
	// Both NPC lines keep their own name — the whole point.
	if turns[1].Speaker != "Torvin" {
		t.Errorf("turn 1 speaker %q", turns[1].Speaker)
	}
	if turns[3].Speaker != "Barkeep" {
		t.Errorf("turn 3 speaker %q", turns[3].Speaker)
	}
	// Player and narrator turns carry no speaker.
	if turns[0].Speaker != "" || turns[2].Speaker != "" {
		t.Errorf("non-npc turns gained a speaker: %q %q", turns[0].Speaker, turns[2].Speaker)
	}
}
