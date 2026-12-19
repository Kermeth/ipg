// Package store owns persistence. It is the only package that knows SQL exists.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"ipg/internal/trace"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver: keeps CGO_ENABLED=0, so build/ stays untouched
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Store wraps the app database.
type Store struct {
	db   database
	pool *sql.DB // nil in a transaction
}

// All ordinary store reads and writes go through the same handle. A transaction
// gets its own Store so concurrent callers cannot see or join its writes.
type database interface {
	execer
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

type transaction struct{ *sql.Tx }

func (transaction) BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error) {
	return nil, errors.New("nested store transaction")
}

// Atomic commits fn's writes together, joining an existing transaction if
// called inside one. Use only the supplied store inside fn:
// the transaction holds the database's single connection.
func (s *Store) Atomic(ctx context.Context, fn func(*Store) error) error {
	if s.pool == nil {
		return fn(s)
	}
	return s.transact(ctx, fn, true)
}

// Preview lets fn read the effects of temporary changes, then discards them.
func (s *Store) Preview(ctx context.Context, fn func(*Store) error) error {
	return s.transact(ctx, fn, false)
}

func (s *Store) transact(ctx context.Context, fn func(*Store) error, commit bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(&Store{db: transaction{tx}}); err != nil {
		return err
	}
	if commit {
		return tx.Commit()
	}
	return tx.Rollback()
}

// DefaultPath returns the per-user database location, creating its directory.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locating user config dir: %w", err)
	}
	dir = filepath.Join(dir, "ipg")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("creating %s: %w", dir, err)
	}
	// Not ipg.db: that file belongs to the TTRPG engine on main, whose schema_migrations already
	// records versions 1..31. Opening it here would skip this schema's 001 as "applied" and run
	// the app against tables it has never heard of.
	return filepath.Join(dir, "ipg-rp.db"), nil
}

// Open opens (creating if needed) the database at path and applies the schema.
// Pass ":memory:" for tests.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	// The driver serialises access anyway, and a single connection avoids
	// "database is locked" between a turn and background memory extraction.
	db.SetMaxOpenConns(1)

	// Connection settings, applied here rather than in a migration: PRAGMA journal_mode
	// cannot run inside the transaction each migration is wrapped in.
	for _, pragma := range []string{
		`PRAGMA journal_mode = WAL`,
		`PRAGMA foreign_keys = ON`,
		// The standard pairing for WAL: fsync at checkpoints rather than on every commit. It
		// risks the LAST transaction on a power loss, never a corrupt database.
		`PRAGMA synchronous = NORMAL`,
		// Deleted and overwritten content is zeroed where that costs no extra I/O, so a value
		// replaced in place (a key sealed over its plain text) does not linger in the page.
		`PRAGMA secure_delete = FAST`,
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}

	s := &Store{db: db, pool: db}
	if err := s.migrate(path); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// migrate applies any migration this database has not seen, in order.
//
// Numbered files rather than one re-applied schema, because CREATE TABLE IF NOT EXISTS
// cannot alter a table that already exists: without this, any change to an existing table
// would silently skip every database that already had it.
//
// Before applying any to a database that already has some (an update, not a first run), it
// copies the database to backups/ beside it (backupBefore): a migration that goes wrong, or a
// bug in the new version, must not cost anyone their stories.
func (s *Store) migrate(path string) error {
	if _, err := s.pool.Exec(
		`CREATE TABLE IF NOT EXISTS schema_migrations (
		     version    INTEGER PRIMARY KEY,
		     applied_at INTEGER NOT NULL
		 )`); err != nil {
		return fmt.Errorf("creating migration table: %w", err)
	}

	applied := map[int]bool{}
	rows, err := s.pool.Query(`SELECT version FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("reading applied migrations: %w", err)
	}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return fmt.Errorf("scanning migration version: %w", err)
		}
		applied[v] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	pending, err := loadMigrations()
	if err != nil {
		return err
	}
	if len(applied) > 0 {
		for _, m := range pending {
			if !applied[m.version] {
				if err := s.backupBefore(path, m.version); err != nil {
					return err
				}
				break
			}
		}
	}
	for _, m := range pending {
		if applied[m.version] {
			continue
		}
		end := trace.Span(trace.OpMigrate, trace.N("version", m.version))
		err := s.apply(m)
		end(err)
		if err != nil {
			return err
		}
	}
	return nil
}

// keepBackups is how many pre-migration copies are kept; older ones are deleted.
const keepBackups = 3

// BackupDir is where pre-migration copies of the database at path go.
func BackupDir(path string) string { return filepath.Join(filepath.Dir(path), "backups") }

// backupBefore copies the database to backups/<name>-before-<version>.db, a consistent
// snapshot (VACUUM INTO, which reads through the WAL) taken before migration version runs.
// A copy already there is kept: it is from an earlier attempt that failed, and the database
// has not changed since. An in-memory database has nothing to keep.
func (s *Store) backupBefore(path string, version int) error {
	if path == "" || path == ":memory:" || strings.HasPrefix(path, "file:") {
		return nil
	}
	dir := BackupDir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	dst := filepath.Join(dir, fmt.Sprintf("%s-before-%03d.db", stem, version))
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	end := trace.Span(trace.OpBackup, trace.N("version", version))
	_, err := s.pool.Exec(`VACUUM INTO ?`, dst)
	end(err)
	if err != nil {
		os.Remove(dst)
		return fmt.Errorf("backing up before migration %d: %w", version, err)
	}
	pruneBackups(dir, stem)
	return nil
}

// pruneBackups keeps the newest keepBackups copies of stem. Names sort by version, since the
// version is zero-padded.
func pruneBackups(dir, stem string) {
	matches, err := filepath.Glob(filepath.Join(dir, stem+"-before-*.db"))
	if err != nil || len(matches) <= keepBackups {
		return
	}
	sort.Strings(matches)
	for _, m := range matches[:len(matches)-keepBackups] {
		os.Remove(m)
	}
}

// Checkpoint moves the WAL into the database file and empties it, so nothing overwritten
// lingers in the log.
func (s *Store) Checkpoint(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// apply runs one migration in its own transaction and records it.
func (s *Store) apply(m migration) error {
	tx, err := s.pool.Begin()
	if err != nil {
		return fmt.Errorf("begin migration %d: %w", m.version, err)
	}
	if _, err := tx.Exec(m.sql); err != nil {
		tx.Rollback()
		return fmt.Errorf("applying migration %d (%s): %w", m.version, m.name, err)
	}
	if _, err := tx.Exec(
		`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`,
		m.version, time.Now().Unix()); err != nil {
		tx.Rollback()
		return fmt.Errorf("recording migration %d: %w", m.version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %d: %w", m.version, err)
	}
	return nil
}

type migration struct {
	version int
	name    string
	sql     string
}

// loadMigrations reads the embedded files, ordered by their numeric prefix.
func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("reading migrations: %w", err)
	}

	out := make([]migration, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		prefix, _, ok := strings.Cut(name, "_")
		if !ok {
			return nil, fmt.Errorf("migration %q has no version prefix", name)
		}
		version, err := strconv.Atoi(prefix)
		if err != nil {
			return nil, fmt.Errorf("migration %q has a non-numeric version: %w", name, err)
		}
		body, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", name, err)
		}
		out = append(out, migration{version: version, name: name, sql: string(body)})
	}

	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	for i := 1; i < len(out); i++ {
		if out[i].version == out[i-1].version {
			return nil, fmt.Errorf("duplicate migration version %d", out[i].version)
		}
	}
	return out, nil
}

// Close releases the database.
func (s *Store) Close() error {
	if s == nil || s.pool == nil {
		return nil
	}
	return s.pool.Close()
}

// DB exposes the handle for sibling packages in this module.
func (s *Store) DB() *sql.DB { return s.pool }

// isNoRows reports whether err is the empty-result sentinel.
func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// Setting reads a settings key, returning def when unset.
func (s *Store) Setting(ctx context.Context, key, def string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	switch {
	case err == sql.ErrNoRows:
		return def, nil
	case err != nil:
		return "", fmt.Errorf("reading setting %q: %w", key, err)
	}
	return v, nil
}

// SetSetting writes a settings key.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("writing setting %q: %w", key, err)
	}
	return nil
}
