// Package trace is the app's flight recorder: a log file of what the app did, in what order,
// how long it took and how it ended, with nothing of the story in it.
//
// It is story-free by construction. A field is made only by the constructors below, and none
// of them takes free text: numbers, booleans, error codes (never an error's text, which can
// carry a server's echo of the prompt), ids checked for the store's id shape, and words
// checked against a closed set. Env is the one exception, for the environment (the model's
// name, the server's version) at startup and probe, and the guard test keeps it there.
//
// Until Open is called, and in tests, every event goes nowhere.
package trace

import (
	"context"
	"log/slog"
	"net/url"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"ipg/internal/apperr"
)

// Op names what an event is about. Only the constants below exist: the guard test refuses an
// Op made anywhere else.
type Op string

const (
	OpStart       Op = "app.start"
	OpStop        Op = "app.stop"
	OpOpen        Op = "trace.open"
	OpDropped     Op = "trace.dropped"
	OpProbe       Op = "llm.probe"
	OpChat        Op = "llm.chat"
	OpStream      Op = "llm.stream"
	OpEmbed       Op = "llm.embed"
	OpQueue       Op = "queue.run"
	OpQueueBg     Op = "queue.background"
	OpQueueBgSkip Op = "queue.background.skipped"
	OpYield       Op = "queue.yield"
	OpBusy        Op = "queue.busy"
	OpStage       Op = "queue.stage"
	OpStep        Op = "step"
	OpTurn        Op = "turn"
	OpPlan        Op = "turn.plan"
	OpBinding     Op = "binding.error"
	OpClient      Op = "client.error"
	OpPanic       Op = "panic"
	OpFatal       Op = "fatal"
	OpMigrate     Op = "store.migrate"
	OpBackup      Op = "store.backup"
	OpKeys        Op = "secret.keys"
)

// Field is one key and value of an event, made only by this package's constructors.
type Field struct {
	attr slog.Attr
}

// N is a number.
func N(k string, v int) Field { return Field{slog.Int(k, v)} }

// N64 is a large number.
func N64(k string, v int64) Field { return Field{slog.Int64(k, v)} }

// B is a yes or no.
func B(k string, v bool) Field { return Field{slog.Bool(k, v)} }

// Ms is a duration in milliseconds.
func Ms(k string, d time.Duration) Field { return Field{slog.Int64(k, d.Milliseconds())} }

// Code is an error's apperr code, never its text: "" for nil, "other" for a code this app
// does not define.
func Code(err error) Field { return Field{slog.String("code", CodeOf(err))} }

// CodeOf is the code Code writes. A typed nil *apperr.Error is no error (see apperr.Wrap).
func CodeOf(err error) string {
	if err == nil {
		return ""
	}
	if e, ok := err.(*apperr.Error); ok && e == nil {
		return ""
	}
	c := apperr.CodeOf(err)
	if knownCodes[c] {
		return c
	}
	return "other"
}

// ErrCode is a code already taken from an error (apperr.CodeOf, or a status's ErrorCode).
func ErrCode(k, code string) Field {
	if code != "" && !knownCodes[code] {
		code = "other"
	}
	return Field{slog.String(k, code)}
}

var knownCodes = func() map[string]bool {
	m := map[string]bool{}
	for _, c := range apperr.AllCodes() {
		m[c] = true
	}
	return m
}()

// idShape is the store's ids ("wld_9f2c1a7b40de") and plain numbers.
var idShape = regexp.MustCompile(`^(?:[a-z]{2,4}_[0-9a-f]{8,32}|[0-9]{1,19})$`)

// ID is an opaque id. Anything not shaped like one (a name passed by mistake) is written as "?".
func ID(k, id string) Field {
	if id != "" && !idShape.MatchString(id) {
		id = "?"
	}
	return Field{slog.String(k, id)}
}

// OneOf is a word from a closed set the caller names (its constants); anything else is
// "other".
func OneOf(k, v string, allowed ...string) Field {
	if v == "" || slices.Contains(allowed, v) {
		return Field{slog.String(k, v)}
	}
	return Field{slog.String(k, "other")}
}

// Sizes is a group of numbers keyed by words from a closed set; any other key's number is
// added to "other".
func Sizes(k string, sizes map[string]int, allowed ...string) Field {
	keys := make([]string, 0, len(sizes))
	for key := range sizes {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	other := 0
	var attrs []any
	for _, key := range keys {
		if slices.Contains(allowed, key) {
			attrs = append(attrs, slog.Int(key, sizes[key]))
		} else {
			other += sizes[key]
		}
	}
	if other > 0 {
		attrs = append(attrs, slog.Int("other", other))
	}
	return Field{slog.Group(k, attrs...)}
}

// Caller is the bound method that started this work, read from the call stack: the first
// frame that is an exported method of a service in pkg ("ipg/internal/app"), written as
// "ChatService.Send". Function names are code, never story.
func Caller(k, pkg string) Field {
	pcs := make([]uintptr, 32)
	n := runtime.Callers(2, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	prefix := pkg + ".(*"
	for {
		f, more := frames.Next()
		if rest, ok := strings.CutPrefix(f.Function, prefix); ok {
			// "ChatService).Send", or "ChatService).Send.func1" for a closure.
			typ, method, ok := strings.Cut(rest, ").")
			method, _, _ = strings.Cut(method, ".")
			if ok && strings.HasSuffix(typ, "Service") && method != "" && unicode.IsUpper(rune(method[0])) {
				return Field{slog.String(k, typ+"."+method)}
			}
		}
		if !more {
			return Field{slog.String(k, "")}
		}
	}
}

// codeWord is an app-made code such as an activity note's ("remembered", "placesRead").
var codeWord = regexp.MustCompile(`^[a-z][a-zA-Z0-9]{0,39}$`)

// Word is a code the app itself made (an activity note's code), checked for shape. Only codes
// written as literals in the app reach it.
func Word(k, v string) Field {
	if v != "" && !codeWord.MatchString(v) {
		v = "other"
	}
	return Field{slog.String(k, v)}
}

// finishes is every finish reason worth telling apart.
var finishes = []string{"stop", "length", "content_filter", "tool_calls", "eos", "abort"}

// Finish is a server's finish reason, mapped onto a closed set.
func Finish(v string) Field { return OneOf("finish", strings.ToLower(v), finishes...) }

// Host is a base URL's host and port only: a hosted URL can carry a key in its path or query.
func Host(k, base string) Field {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Host == "" {
		return Field{slog.String(k, "?")}
	}
	return Field{slog.String(k, u.Host)}
}

// Env is a fact about the environment that is not story: the model's name, the server's
// version, the OS. Only startup and the probe may use it (the guard test checks). It is kept
// to printable characters and 80 runes.
func Env(k, v string) Field {
	var b strings.Builder
	n := 0
	for _, r := range v {
		if n == 80 {
			break
		}
		if unicode.IsPrint(r) {
			b.WriteRune(r)
			n++
		}
	}
	return Field{slog.String(k, b.String())}
}

// Stack is a panic's stack trace. Function names and lines, never values.
func Stack(stack []byte) Field { return Field{slog.String("stack", string(stack))} }

// --- events ---

var (
	logger  atomic.Pointer[slog.Logger]
	level   = new(slog.LevelVar)
	discard = slog.New(slog.DiscardHandler)
)

func current() *slog.Logger {
	if l := logger.Load(); l != nil {
		return l
	}
	return discard
}

// SetDetailed turns Debug events on or off.
func SetDetailed(on bool) {
	if on {
		level.Set(slog.LevelDebug)
	} else {
		level.Set(slog.LevelInfo)
	}
}

// Detailed reports whether Debug events are written.
func Detailed() bool { return level.Level() <= slog.LevelDebug }

func emit(lvl slog.Level, op Op, fields []Field) {
	l := current()
	if !l.Enabled(context.Background(), lvl) {
		return
	}
	attrs := make([]slog.Attr, len(fields))
	for i, f := range fields {
		attrs[i] = f.attr
	}
	l.LogAttrs(context.Background(), lvl, string(op), attrs...)
}

// Event records something that happened.
func Event(op Op, fields ...Field) { emit(slog.LevelInfo, op, fields) }

// Warn records something that went wrong.
func Warn(op Op, fields ...Field) { emit(slog.LevelWarn, op, fields) }

// Debug records detail written only while the detailed trace is on.
func Debug(op Op, fields ...Field) { emit(slog.LevelDebug, op, fields) }

// Span starts an operation and returns the function that ends it: the end is one event with
// the start's fields, the given ones, the time taken and the error's code. A failure is a
// warning, except a stop the user asked for and a busy refusal, which are part of normal use.
func Span(op Op, fields ...Field) func(err error, more ...Field) {
	start := time.Now()
	return func(err error, more ...Field) {
		all := make([]Field, 0, len(fields)+len(more)+2)
		all = append(all, fields...)
		all = append(all, more...)
		all = append(all, Ms("ms", time.Since(start)), Code(err))
		lvl := slog.LevelInfo
		if c := CodeOf(err); c != "" && c != apperr.CodeLLMAborted && c != apperr.CodeBusy {
			lvl = slog.LevelWarn
		}
		emit(lvl, op, all)
	}
}
