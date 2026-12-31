// Package capture keeps the model's answers to structured calls as files, so the Go code that
// reads them (the parsers and their guards) can be replayed against real answers offline.
//
// Captures hold the story, so they stay on this machine: files under the app's data directory,
// never in the database or a world archive. Capturing is off unless the user turns it on.
package capture

import (
	"encoding/json"
	"errors"
	"fmt"
	"ipg/internal/buildinfo"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ipg/internal/llm"
)

// Purposes: which call a record is, and so which parser replays it.
const (
	Tracker   = "tracker"
	Extract   = "extract"
	Meanwhile = "meanwhile"
	Places    = "places"
	People    = "people"
	Setup     = "setup"
	Scenes    = "scenes"
	// SceneWish reads the player's own wish for the next scene into place and company.
	SceneWish  = "scenewish"
	Split      = "split"
	Tidy       = "tidy"
	Draft      = "draft"
	Pick       = "pick"
	Next       = "next"
	Reply      = "reply"
	Summary    = "summary"
	Appearance = "appearance"
	// Outfit is the image prompts' detailed outfit.
	Outfit = "outfit"
	// Conceive invents a character from an idea.
	Conceive = "conceive"
	// Sparks proposes three people who could join the world.
	Sparks = "sparks"
	// Rework rewrites one field of a card.
	Rework = "rework"
	// Arc reads an ended scene for how its characters grew.
	Arc = "arc"
	// PortraitLook reads a character's look from their portrait (vision models only). Its
	// records keep the messages without the picture.
	PortraitLook = "portraitlook"
	// MapRead reads the place names off one section of a map picture (vision models only).
	MapRead = "mapread"
	// LoreMatch matches places on a map with the lore entries that describe them.
	LoreMatch = "lorematch"
	// MapSea asks which ways drawn on a map section cross water (vision models only).
	MapSea = "mapsea"
	// Expression suggests which expression a face image shows (vision models only).
	Expression = "expression"
	// Backdrop reads a place's description, indoors and spots from its backdrop.
	Backdrop = "backdrop"
	// PortraitOutfit reads what a character wears from their portrait.
	PortraitOutfit = "portraitoutfit"
	// ImageCheck checks a generated picture against the look and expression it should show.
	ImageCheck = "imagecheck"
	// MakePlaces is places made from the user's idea.
	MakePlaces = "makeplaces"
	// DescribePlace writes or reworks a place's description.
	DescribePlace = "describeplace"
)

// Purposes lists every purpose, for validating a flag request.
var Purposes = []string{Tracker, Extract, Meanwhile, Places, People, Setup, Scenes, SceneWish, Split, Tidy, Draft, Pick, Next, Reply, Summary, Appearance, Outfit, Conceive, Sparks, Rework, Arc, PortraitLook, MapRead, LoreMatch, MapSea, Expression, Backdrop, PortraitOutfit, ImageCheck, MakePlaces, DescribePlace}

// Version is the record format.
const Version = 1

// FlaggedDir is the folder flagged records are copied to, under the capture directory.
const FlaggedDir = "flagged"

// Record is one call: what the parser was given, what the model answered and what the parser
// made of it then. Input and Parsed are the Go values as JSON.
type Record struct {
	V        int             `json:"v"`
	Purpose  string          `json:"purpose"`
	At       int64           `json:"at"` // unix milliseconds
	App      string          `json:"app"`
	Model    string          `json:"model,omitempty"`
	WorldID  string          `json:"worldId"`
	MsgIdx   int             `json:"msgIdx"` // the message the call is about, or -1
	Input    json.RawMessage `json:"input"`
	Grammar  string          `json:"grammar,omitempty"`
	Messages []llm.Message   `json:"messages,omitempty"`
	Raw      string          `json:"raw"`
	Parsed   json.RawMessage `json:"parsed,omitempty"`
	Error    string          `json:"error,omitempty"`
	Flag     *Flag           `json:"flag,omitempty"`
	// Want and Absent are written by hand in a curated case (see the replay test): a subset
	// the parsed output must contain, and paths that must be empty or missing.
	Want   json.RawMessage `json:"want,omitempty"`
	Absent []string        `json:"absent,omitempty"`
}

// Flag says the user marked a record as wrong.
type Flag struct {
	Note string `json:"note"`
	At   int64  `json:"at"`
}

// DefaultKeep is how many records a world keeps per purpose.
const DefaultKeep = 500

// Recorder writes records in the background. A nil or directory-less Recorder does nothing.
type Recorder struct {
	dir  string
	keep int
	on   atomic.Bool

	mu      sync.Mutex
	pending sync.WaitGroup
	ch      chan Record
}

// New makes a recorder writing under dir (off until SetOn), or a disabled one for "".
func New(dir string, keep int) *Recorder {
	r := &Recorder{dir: dir, keep: keep}
	if dir == "" {
		return r
	}
	r.ch = make(chan Record, 64)
	go r.loop()
	return r
}

// Dir is where records go ("" when disabled).
func (r *Recorder) Dir() string {
	if r == nil {
		return ""
	}
	return r.dir
}

// SetOn turns capturing on or off.
func (r *Recorder) SetOn(on bool) {
	if r != nil {
		r.on.Store(on)
	}
}

// On reports whether records are being written.
func (r *Recorder) On() bool { return r != nil && r.dir != "" && r.on.Load() }

// Save queues a record. It never blocks a model call: a full queue drops the record.
func (r *Recorder) Save(rec Record) {
	if !r.On() {
		return
	}
	rec.V = Version
	if rec.At == 0 {
		rec.At = time.Now().UnixMilli()
	}
	if rec.App == "" {
		rec.App = AppVersion()
	}
	r.pending.Add(1)
	select {
	case r.ch <- rec:
	default:
		r.pending.Done()
	}
}

// Wait blocks until every queued record is written (for tests and shutdown).
func (r *Recorder) Wait() {
	if r != nil {
		r.pending.Wait()
	}
}

func (r *Recorder) loop() {
	for rec := range r.ch {
		r.mu.Lock()
		_ = r.write(rec)
		r.mu.Unlock()
		r.pending.Done()
	}
}

func (r *Recorder) folder(worldID, purpose string) string {
	return filepath.Join(r.dir, safe(worldID), safe(purpose))
}

// FileName is a record's file name: its time (fixed width, so names sort by time) and message.
func FileName(at int64, msgIdx int) string {
	return fmt.Sprintf("%013d_%d.json", at, msgIdx)
}

func (r *Recorder) write(rec Record) error {
	dir := r.folder(rec.WorldID, rec.Purpose)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, FileName(rec.At, rec.MsgIdx)), b, 0o644); err != nil {
		return err
	}
	return r.prune(dir)
}

// prune deletes the oldest records past keep. Flagged ones have a copy in FlaggedDir.
func (r *Recorder) prune(dir string) error {
	if r.keep <= 0 {
		return nil
	}
	names, err := recordNames(dir)
	if err != nil || len(names) <= r.keep {
		return err
	}
	for _, n := range names[:len(names)-r.keep] {
		_ = os.Remove(filepath.Join(dir, n))
	}
	return nil
}

// recordNames lists a folder's record files, oldest first.
func recordNames(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out, nil
}

// ErrNotFound is a flag request that names no record.
var ErrNotFound = errors.New("no such capture")

// Flag marks the latest record of a purpose about msgIdx (any message for -1) as wrong, with
// the user's note, and copies it to FlaggedDir. It returns the copy's path.
func (r *Recorder) Flag(worldID, purpose string, msgIdx int, note string) (string, error) {
	return r.FlagMatch(worldID, purpose, func(rec Record) bool { return msgIdx < 0 || rec.MsgIdx == msgIdx }, note)
}

// FlagMatch flags the latest record of a purpose that match accepts, as Flag does.
func (r *Recorder) FlagMatch(worldID, purpose string, match func(Record) bool, note string) (string, error) {
	if r == nil || r.dir == "" {
		return "", ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	dir := r.folder(worldID, purpose)
	names, err := recordNames(dir)
	if err != nil {
		return "", err
	}
	for _, name := range slices.Backward(names) {
		path := filepath.Join(dir, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		var rec Record
		if err := json.Unmarshal(raw, &rec); err != nil || !match(rec) {
			continue
		}
		rec.Flag = &Flag{Note: strings.TrimSpace(note), At: time.Now().UnixMilli()}
		b, err := json.MarshalIndent(rec, "", "  ")
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			return "", err
		}
		flagged := filepath.Join(r.dir, FlaggedDir)
		if err := os.MkdirAll(flagged, 0o755); err != nil {
			return "", err
		}
		out := filepath.Join(flagged, safe(purpose)+"_"+safe(worldID)+"_"+name)
		return out, os.WriteFile(out, b, 0o644)
	}
	return "", ErrNotFound
}

// Count is how many records and flagged copies there are.
func (r *Recorder) Count() (records, flagged int) {
	if r == nil || r.dir == "" {
		return 0, 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_ = filepath.WalkDir(r.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".json") {
			return nil
		}
		if filepath.Base(filepath.Dir(path)) == FlaggedDir {
			flagged++
		} else {
			records++
		}
		return nil
	})
	return records, flagged
}

// Clear deletes every record except the flagged copies.
func (r *Recorder) Clear() error {
	if r == nil || r.dir == "" {
		return nil
	}
	r.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	ents, err := os.ReadDir(r.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, e := range ents {
		if e.IsDir() && e.Name() != FlaggedDir {
			if err := os.RemoveAll(filepath.Join(r.dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// safe keeps a path element to letters, digits, '-' and '_'.
func safe(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' {
			b.WriteRune(c)
		}
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}

// AppVersion is the commit the app was built from ("-dirty"/"+dirty" when it had local
// changes), or "dev" when the build carries none.
func AppVersion() string {
	if buildinfo.Commit != "" {
		return buildinfo.Commit
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	rev, dirty := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return "dev"
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if dirty {
		rev += "+dirty"
	}
	return rev
}

// Load reads every record under dir (recursively), with the path each came from.
func Load(dir string) (map[string]Record, error) {
	out := map[string]Record{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".json") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var rec Record
		if err := json.Unmarshal(raw, &rec); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		out[path] = rec
		return nil
	})
	return out, err
}
