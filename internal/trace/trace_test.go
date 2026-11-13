package trace

import (
	"bufio"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ipg/internal/apperr"
)

func attr(f Field) string { return f.attr.Value.String() }

func TestFieldsRefuseStory(t *testing.T) {
	cases := []struct {
		f    Field
		want string
	}{
		{ID("w", "wld_9f2c1a7b40de"), "wld_9f2c1a7b40de"},
		{ID("w", "42"), "42"},
		{ID("w", ""), ""},
		{ID("w", "Aria"), "?"},
		{ID("w", "chr_9f2c1a7b40de and Aria"), "?"},
		{OneOf("k", "tracker", "tracker", "extract"), "tracker"},
		{OneOf("k", "Aria", "tracker"), "other"},
		{Word("k", "placesRead"), "placesRead"},
		{Word("k", "Aria walks in"), "other"},
		{Finish("length"), "length"},
		{Finish("the tavern"), "other"},
		{Host("h", "http://localhost:5001/v1"), "localhost:5001"},
		{Host("h", "https://api.example.com/v1/sk-secret?key=abc"), "api.example.com"},
		{Host("h", "not a url"), "?"},
		{Code(apperr.New(apperr.CodeLLMBadStatus, "500: the prompt says Aria walks in")), apperr.CodeLLMBadStatus},
		{Code(errors.New("Aria walks in")), apperr.CodeInternal},
		{Code(&apperr.Error{Code: "Aria"}), "other"},
		{Code(nil), ""},
		{ErrCode("e", "Aria"), "other"},
		{Env("m", "model\x00\nname"), "modelname"},
		{Env("m", strings.Repeat("x", 100)), strings.Repeat("x", 80)},
	}
	for i, c := range cases {
		if got := attr(c.f); got != c.want {
			t.Errorf("%d: got %q, want %q", i, got, c.want)
		}
	}
	var typedNil *apperr.Error
	if got := CodeOf(typedNil); got != "" {
		t.Errorf("typed nil: %q", got)
	}
}

func readLines(t *testing.T, dir string) []map[string]any {
	t.Helper()
	paths, _ := filepath.Glob(filepath.Join(dir, "ipg-*.log"))
	var out []map[string]any
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			var m map[string]any
			if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
				t.Fatalf("not JSON: %q", sc.Text())
			}
			out = append(out, m)
		}
		f.Close()
	}
	return out
}

func TestOpenWritesEventsAndSpans(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	SetDetailed(false)
	Event(OpStart, N("n", 3), B("b", true))
	Debug(OpStage, N("hidden", 1))
	end := Span(OpTurn, ID("world", "wld_000000000001"))
	end(apperr.New(apperr.CodeLLMUnreachable, "x"))
	Span(OpTurn)(apperr.New(apperr.CodeLLMAborted, "x"))
	s.Close()
	Event(OpStart) // after close: nowhere

	lines := readLines(t, dir)
	if len(lines) != 3 {
		t.Fatalf("lines: %v", lines)
	}
	if lines[0]["msg"] != string(OpStart) || lines[0]["n"] != float64(3) {
		t.Errorf("event: %v", lines[0])
	}
	if lines[1]["level"] != "WARN" || lines[1]["code"] != apperr.CodeLLMUnreachable || lines[1]["world"] != "wld_000000000001" {
		t.Errorf("failed span: %v", lines[1])
	}
	if _, ok := lines[1]["ms"]; !ok {
		t.Errorf("span has no ms: %v", lines[1])
	}
	if lines[2]["level"] != "INFO" {
		t.Errorf("a stop is not a warning: %v", lines[2])
	}
}

func TestDetailedWritesDebug(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	SetDetailed(true)
	defer SetDetailed(false)
	Debug(OpStage, N("shown", 1))
	s.Close()
	if lines := readLines(t, dir); len(lines) != 1 {
		t.Fatalf("lines: %v", lines)
	}
}

func TestRotatesByDayAndSize(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	s, err := newSink(dir, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	big := []byte(strings.Repeat("x", MaxFileBytes/2) + "\n")
	for range 3 {
		s.Write(big)
		s.Flush()
	}
	now = now.Add(24 * time.Hour)
	s.Write([]byte("next day\n"))
	s.Close()
	for _, name := range []string{"ipg-2026-11-13.log", "ipg-2026-11-13-2.log", "ipg-2026-11-14.log"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("missing %s", name)
		}
	}
}

func TestPrunesOldAndOversized(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	write := func(name string, size int, age time.Duration) {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		mod := now.Add(-age)
		os.Chtimes(p, mod, mod)
	}
	write("ipg-old.log", 10, (KeepDays+1)*24*time.Hour)
	write("ipg-a.log", 30<<20, 3*time.Hour)
	write("ipg-b.log", 30<<20, 2*time.Hour)
	write("other.txt", 10, (KeepDays+1)*24*time.Hour)
	prune(dir, now)
	for name, want := range map[string]bool{"ipg-old.log": false, "ipg-a.log": false, "ipg-b.log": true, "other.txt": true} {
		_, err := os.Stat(filepath.Join(dir, name))
		if (err == nil) != want {
			t.Errorf("%s kept=%v, want %v", name, err == nil, want)
		}
	}
}

func TestFullQueueDropsAndReports(t *testing.T) {
	dir := t.TempDir()
	s := &Sink{dir: dir, now: time.Now, lines: make(chan []byte, 1), flushes: make(chan chan struct{}), done: make(chan struct{})}
	s.Write([]byte(`{"msg":"a"}` + "\n"))
	s.Write([]byte(`{"msg":"b"}` + "\n")) // queue full, nobody reading yet
	if s.dropped.Load() != 1 {
		t.Fatalf("dropped: %d", s.dropped.Load())
	}
	go s.loop()
	s.Close()
	lines := readLines(t, dir)
	if len(lines) != 2 || lines[0]["msg"] != string(OpDropped) || lines[0]["n"] != float64(1) {
		t.Fatalf("lines: %v", lines)
	}
}

func TestBeforeOpenGoesNowhere(t *testing.T) {
	logger.Store(nil)
	if current().Enabled(t.Context(), slog.LevelError) {
		t.Fatal("the default logger writes")
	}
	Event(OpStart, N("n", 1))
}
