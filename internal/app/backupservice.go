package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

// keepDeleted is how many deleted worlds are kept to bring back.
const keepDeleted = 20

// BackupService lists, makes and restores copies of the database, and brings deleted worlds
// back. It is also the only service there when the database cannot be opened (st is nil and
// startError says why): the recovery screen runs on it.
type BackupService struct {
	st         *store.Store
	path       string
	startError string
	restart    func()

	mu       sync.Mutex
	lastCode string
	stop     context.CancelFunc
}

// NewBackupService builds the service. openErr is why the database did not open, or nil;
// restart closes the app and starts it again.
func NewBackupService(st *store.Store, path string, openErr error, restart func()) *BackupService {
	s := &BackupService{st: st, path: path, restart: restart}
	if openErr != nil {
		s.startError = apperr.CodeStorage
		if store.IsDamaged(openErr) {
			s.startError = apperr.CodeDatabaseDamaged
		}
	}
	return s
}

// NoteRestoreFailure shows in Settings that a restore asked for last time was not done.
func NoteRestoreFailure(s *BackupService) { s.note(apperr.CodeRestoreFailed) }

// ServiceStartup makes the day's copy in the background, then looks again every hour, for an
// app left open over midnight.
func (s *BackupService) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if s.st == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.stop = cancel
	go func() {
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for {
			if err := store.DailyBackup(s.path, time.Now()); err != nil {
				s.note(backupCode(err))
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return nil
}

// ServiceShutdown stops the hourly look.
func (s *BackupService) ServiceShutdown() error {
	if s.stop != nil {
		s.stop()
	}
	return nil
}

func (s *BackupService) note(code string) {
	s.mu.Lock()
	s.lastCode = code
	s.mu.Unlock()
}

func backupCode(err error) string {
	if store.IsDamaged(err) {
		return apperr.CodeDatabaseDamaged
	}
	return apperr.CodeBackupFailed
}

// DeletedWorld is a world kept after its deletion.
type DeletedWorld struct {
	File string `json:"file"`
	Name string `json:"name"`
	At   int64  `json:"at"`
}

// BackupStatus is what the backup screens show.
type BackupStatus struct {
	Dir     string         `json:"dir"`
	Backups []store.Backup `json:"backups"`
	Deleted []DeletedWorld `json:"deleted"`
	// ErrorCode is the last backup or restore that failed, "" when none did.
	ErrorCode string `json:"errorCode"`
	// StartError is why the database could not be opened, "" when it was.
	StartError string `json:"startError"`
}

// Status returns the copies there are.
func (s *BackupService) Status(ctx context.Context) BackupStatus {
	s.mu.Lock()
	code := s.lastCode
	s.mu.Unlock()
	return BackupStatus{
		Dir: store.BackupDir(s.path), Backups: store.Backups(s.path),
		Deleted: deletedWorlds(DeletedDir(s.path)), ErrorCode: code, StartError: s.startError,
	}
}

// BackUpNow makes a copy.
func (s *BackupService) BackUpNow(ctx context.Context) (BackupStatus, error) {
	if err := store.BackupNow(s.path, time.Now()); err != nil {
		return BackupStatus{}, apperr.Wrap(backupCode(err), err)
	}
	s.note("")
	return s.Status(ctx), nil
}

// Restore puts a copy in place of the database and restarts the app. An empty name starts
// with no worlds, which only the recovery screen offers. What it replaces stays a backup.
func (s *BackupService) Restore(ctx context.Context, name string) error {
	if name == "" && s.startError != apperr.CodeDatabaseDamaged {
		return apperr.New(apperr.CodeInvalidInput, "the database opens")
	}
	if err := store.PlanRestore(s.path, name); err != nil {
		if errors.Is(err, store.ErrBackupDamaged) {
			return apperr.Wrap(apperr.CodeBackupDamaged, err)
		}
		return codedStorageErr(err)
	}
	s.restart()
	return nil
}

// BringBack restores a deleted world, under its own name and with fresh ids.
func (s *BackupService) BringBack(ctx context.Context, file string) (store.World, error) {
	dir := DeletedDir(s.path)
	if s.st == nil || !slices.ContainsFunc(deletedWorlds(dir), func(d DeletedWorld) bool { return d.File == file }) {
		return store.World{}, apperr.New(apperr.CodeNotFound, "no such deleted world")
	}
	raw, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return store.World{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	a, err := store.ParseArchive(raw)
	if err != nil {
		return store.World{}, apperr.New(apperr.CodeNotAWorld, "%v", err)
	}
	id, err := s.st.ImportWorld(ctx, a)
	if err != nil {
		return store.World{}, codedStorageErr(err)
	}
	w, err := s.st.World(ctx, id)
	if err != nil {
		return store.World{}, codedStorageErr(err)
	}
	if rows := a.Tables["worlds"]; len(rows) == 1 {
		if name, ok := rows[0]["name"].(string); ok && !blank(name) {
			if err := s.st.UpdateWorld(ctx, id, name, w.Description, w.Rules); err != nil {
				return store.World{}, codedStorageErr(err)
			}
			w.Name = name
		}
	}
	// It is a world again, so the kept copy has done its work.
	_ = os.Remove(filepath.Join(dir, file))
	return w, nil
}

// OpenFolder shows the folder the copies are in.
func (s *BackupService) OpenFolder(ctx context.Context) error {
	dir := store.BackupDir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	app := application.Get()
	if app == nil {
		return apperr.New(apperr.CodeInvalidInput, "no window")
	}
	return apperr.Wrap(apperr.CodeStorage, app.Env.OpenFileManager(dir, false))
}

// DeletedDir is where deleted worlds are kept, for the database at path.
func DeletedDir(path string) string { return filepath.Join(store.BackupDir(path), "deleted") }

const deletedStamp = "20060102-150405.000"

var deletedFile = regexp.MustCompile(`^(\d{8}-\d{6}\.\d{3})-(.*)$`)

// deletedWorlds lists the kept worlds, newest first.
func deletedWorlds(dir string) []DeletedWorld {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []DeletedWorld
	for _, e := range entries {
		name, isWorld := strings.CutSuffix(e.Name(), ArchiveExtension)
		m := deletedFile.FindStringSubmatch(name)
		if !isWorld || m == nil || !e.Type().IsRegular() {
			continue
		}
		at, err := time.ParseInLocation(deletedStamp, m[1], time.Local)
		if err != nil {
			continue
		}
		out = append(out, DeletedWorld{File: e.Name(), Name: m[2], At: at.Unix()})
	}
	slices.SortFunc(out, func(a, b DeletedWorld) int { return strings.Compare(b.File, a.File) })
	return out
}

// keepDeletedWorld writes a world about to be deleted and returns its file name.
func keepDeletedWorld(dir, name string, data []byte, now time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if r := []rune(fileSafe(name)); len(r) > 60 {
		name = string(r[:60])
	}
	file := now.Format(deletedStamp) + "-" + fileSafe(name) + ArchiveExtension
	tmp := filepath.Join(dir, file+".part")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, filepath.Join(dir, file)); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if kept := deletedWorlds(dir); len(kept) > keepDeleted {
		for _, d := range kept[keepDeleted:] {
			os.Remove(filepath.Join(dir, d.File))
		}
	}
	return file, nil
}
