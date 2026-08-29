package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// Migration 027 has to actually arrive, and the planner has to actually use it. A migration
// that is embedded but never applied looks exactly like one that is working, and an index the
// planner declines looks exactly like no index at all — neither shows up anywhere except in a
// journal that is slow on a long campaign and fine on a short one.
func TestFactsSceneIndexExists(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()

	var name string
	if err := s.DB().QueryRowContext(ctx,
		`SELECT name FROM sqlite_master WHERE type='index' AND name='idx_facts_scene'`,
	).Scan(&name); err != nil {
		t.Fatalf("idx_facts_scene not found: %v", err)
	}

	// FactsInScene's own WHERE clause, asked of the planner rather than of the schema.
	var plan string
	if err := s.DB().QueryRowContext(ctx,
		`EXPLAIN QUERY PLAN SELECT id FROM facts WHERE campaign_id = ? AND scene_id = ?`,
		"c", "s",
	).Scan(new(int), new(int), new(int), &plan); err != nil {
		t.Fatalf("explain: %v", err)
	}
	if !strings.Contains(plan, "idx_facts_scene") {
		t.Errorf("FactsInScene still scans: %s", plan)
	}
}
