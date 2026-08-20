package store

import (
	"context"
	"os"
	"testing"
)

// Opens an actual on-disk database to confirm it upgrades rather than breaks. Skipped unless
// IPG_TEST_DB points at a COPY — never run this against a database in use.
func TestRealDatabaseUpgrades(t *testing.T) {
	path := os.Getenv("IPG_TEST_DB")
	if path == "" {
		t.Skip("IPG_TEST_DB not set")
	}

	s, err := Open(path)
	if err != nil {
		t.Fatalf("opening a real database: %v", err)
	}
	defer s.Close()

	ctx := context.Background()
	var version int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	t.Logf("migrated to version %d", version)

	campaigns, err := s.Campaigns(ctx)
	if err != nil {
		t.Fatalf("campaigns unreadable after upgrade: %v", err)
	}
	t.Logf("%d campaigns survived", len(campaigns))

	for _, c := range campaigns {
		turns, err := s.RecentTurns(ctx, c.ID, 5)
		if err != nil {
			t.Fatalf("turns unreadable for %s: %v", c.Name, err)
		}
		t.Logf("  %q: %d turns readable, %d turn counter", c.Name, len(turns), c.TurnCounter)
	}
}
