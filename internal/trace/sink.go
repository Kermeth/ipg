package trace

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Retention: a file per day (and another when one grows past MaxFileBytes), files older than
// KeepDays deleted, and the folder kept under MaxTotalBytes, oldest first.
const (
	MaxFileBytes  = 5 << 20
	MaxTotalBytes = 50 << 20
	KeepDays      = 7
	// queueLen bounds the lines waiting for the disk; past it lines are dropped and counted.
	queueLen = 2048
)

// Sink writes lines to the day's file from one goroutine, so logging never waits on the
// disk and never fails a caller.
type Sink struct {
	dir string
	now func() time.Time

	lines   chan []byte
	flushes chan chan struct{}
	done    chan struct{}
	closed  atomic.Bool
	dropped atomic.Int64

	// The writer goroutine's own state.
	day  string
	part int
	f    *os.File
	size int64

	closeOnce sync.Once
}

// Open starts the sink in dir and makes it the destination of every event. It prunes old
// files first.
func Open(dir string) (*Sink, error) {
	s, err := newSink(dir, time.Now)
	if err != nil {
		return nil, err
	}
	h := slog.NewJSONHandler(s, &slog.HandlerOptions{Level: level})
	logger.Store(slog.New(h))
	return s, nil
}

func newSink(dir string, now func() time.Time) (*Sink, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Sink{
		dir: dir, now: now,
		lines:   make(chan []byte, queueLen),
		flushes: make(chan chan struct{}),
		done:    make(chan struct{}),
	}
	prune(dir, now())
	go s.loop()
	return s, nil
}

// Dir is the folder the files are in.
func (s *Sink) Dir() string { return s.dir }

// Write queues one line (slog writes each record in one call). It never blocks: a full queue
// drops the line and counts it.
func (s *Sink) Write(p []byte) (int, error) {
	if s.closed.Load() {
		return len(p), nil
	}
	line := append([]byte(nil), p...)
	select {
	case s.lines <- line:
	default:
		s.dropped.Add(1)
	}
	return len(p), nil
}

// Flush waits, up to a second, for every queued line to reach the file.
func (s *Sink) Flush() {
	if s.closed.Load() {
		return
	}
	ack := make(chan struct{})
	select {
	case s.flushes <- ack:
	case <-time.After(time.Second):
		return
	}
	select {
	case <-ack:
	case <-time.After(time.Second):
	}
}

// Close flushes and stops the sink; events go nowhere afterwards.
func (s *Sink) Close() {
	s.closeOnce.Do(func() {
		s.Flush()
		logger.Store(nil)
		s.closed.Store(true)
		close(s.done)
	})
}

func (s *Sink) loop() {
	defer func() {
		if s.f != nil {
			_ = s.f.Close()
		}
	}()
	for {
		select {
		case line := <-s.lines:
			s.write(line)
		case ack := <-s.flushes:
			s.drain()
			if s.f != nil {
				_ = s.f.Sync()
			}
			close(ack)
		case <-s.done:
			s.drain()
			return
		}
	}
}

func (s *Sink) drain() {
	for {
		select {
		case line := <-s.lines:
			s.write(line)
		default:
			return
		}
	}
}

func (s *Sink) write(line []byte) {
	if n := s.dropped.Swap(0); n > 0 {
		s.writeRaw(fmt.Appendf(nil, `{"time":%q,"level":"WARN","msg":%q,"n":%d}`+"\n",
			s.now().Format(time.RFC3339Nano), OpDropped, n))
	}
	s.writeRaw(line)
}

func (s *Sink) writeRaw(line []byte) {
	if err := s.rotate(int64(len(line))); err != nil {
		return
	}
	n, _ := s.f.Write(line)
	s.size += int64(n)
}

// rotate opens the right file for a line of n bytes: a new day, or the current part full.
func (s *Sink) rotate(n int64) error {
	day := s.now().Format("2006-01-02")
	switch {
	case s.f == nil || day != s.day:
		if s.f != nil {
			_ = s.f.Close()
			s.f = nil
			prune(s.dir, s.now())
		}
		s.day, s.part = day, 1
		// Carry on from the last part of the day written before (an app restart).
		for s.part < 1000 {
			if _, err := os.Stat(filepath.Join(s.dir, fileName(day, s.part+1))); err != nil {
				break
			}
			s.part++
		}
		return s.open()
	case s.size > 0 && s.size+n > MaxFileBytes:
		_ = s.f.Close()
		s.f = nil
		s.part++
		prune(s.dir, s.now())
		return s.open()
	}
	return nil
}

func (s *Sink) open() error {
	f, err := os.OpenFile(filepath.Join(s.dir, fileName(s.day, s.part)), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	s.f, s.size = f, fi.Size()
	if s.size >= MaxFileBytes {
		_ = f.Close()
		s.f = nil
		s.part++
		if s.part > 1000 {
			return errors.New("too many parts")
		}
		return s.open()
	}
	return nil
}

// fileName is ipg-2026-11-13.log, then ipg-2026-11-13-2.log and on.
func fileName(day string, part int) string {
	if part <= 1 {
		return "ipg-" + day + ".log"
	}
	return fmt.Sprintf("ipg-%s-%d.log", day, part)
}

// prune deletes log files older than KeepDays, then the oldest until the folder is under
// MaxTotalBytes. Only files named like the sink's own are touched.
func prune(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type file struct {
		path string
		mod  time.Time
		size int64
	}
	var files []file
	cutoff := now.AddDate(0, 0, -KeepDays)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "ipg-") || !strings.HasSuffix(name, ".log") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		p := filepath.Join(dir, name)
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(p)
			continue
		}
		files = append(files, file{p, info.ModTime(), info.Size()})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	var total int64
	for _, f := range files {
		total += f.size
	}
	for i := 0; total > MaxTotalBytes && i < len(files); i++ {
		if os.Remove(files[i].path) == nil {
			total -= files[i].size
		}
	}
}

// Global holds the app's sink so a panic anywhere can flush it.
var global atomic.Pointer[Sink]

// SetGlobal records the app's sink.
func SetGlobal(s *Sink) { global.Store(s) }

// FlushGlobal flushes the app's sink, if any: before exiting on a panic or a fatal error.
func FlushGlobal() {
	if s := global.Load(); s != nil {
		s.Flush()
	}
}

// LogDir is where the app's sink writes, "" before Open.
func LogDir() string {
	if s := global.Load(); s != nil {
		return s.Dir()
	}
	return ""
}
