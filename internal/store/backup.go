package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"modernc.org/sqlite"

	"ipg/internal/trace"
)

// Copies of the whole database, all in BackupDir: before an update's migrations
// (backupBefore), one for each day the app is used, on request, and the database a restore
// replaced. A restore is only noted while the app runs; ApplyRestore does it at the next
// start, before anything opens the database.

// Backup kinds.
const (
	BackupBefore   = "before"
	BackupDaily    = "daily"
	BackupManual   = "manual"
	BackupReplaced = "replaced"
)

// keepOf is how many copies of each kind are kept; older ones are deleted.
var keepOf = map[string]int{BackupBefore: keepBackups, BackupDaily: 7, BackupManual: 3, BackupReplaced: 3}

// ErrBackupDamaged means a backup is not a whole database, so it was not restored.
var ErrBackupDamaged = errors.New("backup is damaged")

// Backup is one copy of the database.
type Backup struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	At   int64  `json:"at"`
	Size int64  `json:"size"`
}

func backupStem(path string) string {
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

var backupName = regexp.MustCompile(`^(.+)-(before|daily|manual|replaced)-[0-9-]+\.db$`)

// Backups lists the copies of the database at path, newest first.
func Backups(path string) []Backup {
	entries, err := os.ReadDir(BackupDir(path))
	if err != nil {
		return nil
	}
	var out []Backup
	for _, e := range entries {
		m := backupName.FindStringSubmatch(e.Name())
		if m == nil || m[1] != backupStem(path) {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			out = append(out, Backup{Name: e.Name(), Kind: m[2], At: info.ModTime().Unix(), Size: info.Size()})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out
}

// DailyBackup copies the database at path once per calendar day. With no worlds there is
// nothing to protect, and a copy would push out one that has some.
func DailyBackup(path string, now time.Time) error {
	name := fmt.Sprintf("%s-%s-%s.db", backupStem(path), BackupDaily, now.Format("20060102"))
	if _, err := os.Stat(filepath.Join(BackupDir(path), name)); err == nil {
		return nil
	}
	return copyDatabase(path, name, BackupDaily, true)
}

// BackupNow copies the database at path on request.
func BackupNow(path string, now time.Time) error {
	return copyDatabase(path, fmt.Sprintf("%s-%s-%s.db", backupStem(path), BackupManual, now.Format("20060102-150405")), BackupManual, false)
}

// copyDatabase writes a consistent copy through a connection of its own, so the app's single
// one is not held meanwhile. A half-written copy never gets the final name.
func copyDatabase(path, name, kind string, needWorlds bool) (err error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		return err
	}
	if needWorlds {
		var any bool
		if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM worlds)`).Scan(&any); err != nil || !any {
			return err
		}
	}
	dir := BackupDir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, name+".part")
	os.Remove(tmp)
	end := trace.Span(trace.OpBackup)
	defer func() { end(err) }()
	if _, err = db.Exec(`VACUUM INTO ?`, tmp); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("backing up: %w", err)
	}
	if err = os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		os.Remove(tmp)
		return err
	}
	pruneKind(dir, backupStem(path), kind)
	return nil
}

// pruneKind keeps the newest copies of one kind. Names sort by version or time.
func pruneKind(dir, stem, kind string) {
	matches, err := filepath.Glob(filepath.Join(dir, stem+"-"+kind+"-*.db"))
	if err != nil || len(matches) <= keepOf[kind] {
		return
	}
	sort.Strings(matches)
	for _, m := range matches[:len(matches)-keepOf[kind]] {
		for _, f := range []string{m, m + "-wal", m + "-shm"} {
			os.Remove(f)
		}
	}
}

// IsDamaged reports whether err says the database file itself is broken.
func IsDamaged(err error) bool {
	var e *sqlite.Error
	if !errors.As(err, &e) {
		return false
	}
	code := e.Code() & 0xff
	return code == 11 || code == 26 // SQLITE_CORRUPT, SQLITE_NOTADB
}

// restoreNote is what a restore leaves for the next start.
type restoreNote struct {
	// Backup is the copy to put in place; "" starts with an empty database.
	Backup string `json:"backup"`
}

func restoreNotePath(path string) string { return path + ".restore" }

// PlanRestore checks a backup and notes that the next start puts it in place. An empty name
// asks for an empty database instead.
func PlanRestore(path, name string) error {
	if name != "" {
		if !isBackup(path, name) {
			return ErrNotFound
		}
		if err := checkDatabase(filepath.Join(BackupDir(path), name)); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(restoreNote{Backup: name})
	if err != nil {
		return err
	}
	return os.WriteFile(restoreNotePath(path), raw, 0o600)
}

func isBackup(path, name string) bool {
	for _, b := range Backups(path) {
		if b.Name == name {
			return true
		}
	}
	return false
}

func checkDatabase(file string) error {
	db, err := sql.Open("sqlite", file)
	if err != nil {
		return err
	}
	defer db.Close()
	var res string
	if err := db.QueryRow(`PRAGMA quick_check(1)`).Scan(&res); err != nil {
		if IsDamaged(err) {
			return ErrBackupDamaged
		}
		return err
	}
	if res != "ok" {
		return ErrBackupDamaged
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil || n == 0 {
		return ErrBackupDamaged
	}
	return nil
}

// ApplyRestore does what PlanRestore noted, if anything. It must run before Open. The
// database it replaces is kept among the backups. A failure leaves the database as it was and
// drops the note; a crash halfway is finished by the next start.
func ApplyRestore(path string, now time.Time) error {
	note := restoreNotePath(path)
	raw, err := os.ReadFile(note)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var r restoreNote
	if err := json.Unmarshal(raw, &r); err != nil {
		os.Remove(note)
		return err
	}
	next := path + ".restoring"
	if r.Backup != "" {
		if !isBackup(path, r.Backup) {
			os.Remove(note)
			return ErrNotFound
		}
		if err := copyFile(filepath.Join(BackupDir(path), r.Backup), next); err != nil {
			os.Remove(next)
			os.Remove(note)
			return err
		}
	}
	dir := BackupDir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	old := filepath.Join(dir, fmt.Sprintf("%s-%s-%s.db", backupStem(path), BackupReplaced, now.Format("20060102-150405")))
	// The log goes with its database: left behind, it could be read into the restored one.
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Rename(path+suffix, old+suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			for _, s := range []string{"", "-wal", "-shm"} {
				_ = os.Rename(old+s, path+s)
			}
			os.Remove(next)
			os.Remove(note)
			return err
		}
	}
	if r.Backup != "" {
		if err := os.Rename(next, path); err != nil {
			return err
		}
	}
	os.Remove(note)
	pruneKind(dir, backupStem(path), BackupReplaced)
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
