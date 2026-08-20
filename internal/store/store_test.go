package store

import (
	"context"
	"testing"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestMigrateIsIdempotent(t *testing.T) {
	s := openTest(t)
	if err := s.migrate(); err != nil {
		t.Fatalf("re-applying schema: %v", err)
	}
}

// FTS5 must be compiled into the pure-Go driver: the whole retrieval design assumes it,
// and unlike mattn/go-sqlite3 there is no build tag to turn it on.
func TestFTS5IsAvailableAndFoldsDiacritics(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	db := s.DB()

	if _, err := db.ExecContext(ctx,
		`INSERT INTO campaigns (id, name, seed, created_at) VALUES ('c1','Test',1,0)`); err != nil {
		t.Fatalf("seed campaign: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO facts (id, campaign_id, text, created_turn) VALUES
		 ('f1','c1','El PJ mató al molinero',1)`); err != nil {
		t.Fatalf("seed fact: %v", err)
	}
	// content= tables are external-content: the index is populated explicitly.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO facts_fts (rowid, text) SELECT rowid, text FROM facts`); err != nil {
		t.Fatalf("populate fts: %v", err)
	}

	// "mato" must match "mató" — remove_diacritics 2 is what makes Spanish recall work.
	var got string
	err := db.QueryRowContext(ctx,
		`SELECT f.text FROM facts_fts JOIN facts f ON f.rowid = facts_fts.rowid
		 WHERE facts_fts MATCH 'mato'`).Scan(&got)
	if err != nil {
		t.Fatalf("FTS5 match (is FTS5 compiled in?): %v", err)
	}
	if got != "El PJ mató al molinero" {
		t.Fatalf("got %q", got)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	if got, err := s.Setting(ctx, "missing", "fallback"); err != nil || got != "fallback" {
		t.Fatalf("default: got %q, %v", got, err)
	}
	if err := s.SetSetting(ctx, "kobold.endpoint", "http://localhost:5001"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if got, _ := s.Setting(ctx, "kobold.endpoint", ""); got != "http://localhost:5001" {
		t.Fatalf("got %q", got)
	}
	// Upsert, not duplicate-key failure.
	if err := s.SetSetting(ctx, "kobold.endpoint", "http://localhost:5002"); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	if got, _ := s.Setting(ctx, "kobold.endpoint", ""); got != "http://localhost:5002" {
		t.Fatalf("after overwrite got %q", got)
	}
}

// A tag may exist only once per owner while active, which is what stops the agent
// from stacking a second wounded(-1) instead of reusing the existing one.
func TestActiveTagIsUniquePerOwner(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	db := s.DB()

	if _, err := db.ExecContext(ctx,
		`INSERT INTO campaigns (id, name, seed, created_at) VALUES ('c1','Test',1,0)`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	ins := `INSERT INTO tags (id, campaign_id, owner_id, slug, label, polarity, scope, created_turn)
	        VALUES (?,'c1','bandit-1','wounded','herido',-1,'until-healed',1)`
	if _, err := db.ExecContext(ctx, ins, "t1"); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	if _, err := db.ExecContext(ctx, ins, "t2"); err == nil {
		t.Fatal("expected duplicate active tag to be rejected")
	}

	// Once retired it no longer collides, so the same slug can recur later.
	if _, err := db.ExecContext(ctx, `UPDATE tags SET removed_turn = 5 WHERE id = 't1'`); err != nil {
		t.Fatalf("retire: %v", err)
	}
	if _, err := db.ExecContext(ctx, ins, "t3"); err != nil {
		t.Fatalf("re-add after retirement: %v", err)
	}
}
