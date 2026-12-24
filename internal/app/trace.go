package app

import (
	"context"
	"fmt"
	"os"
	"reflect"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/apperr"
	"ipg/internal/trace"
)

// The trace log (internal/trace) is the app's flight recorder: what it did and how that
// ended, never the story. This file connects it to Wails: every error a bound method returns,
// Wails' own errors and panics.

// keyTraceDetailed turns on the trace's Debug events.
const keyTraceDetailed = "debug.trace"

// serviceNames are the bound services, as the trace names them.
var serviceNames = []string{
	"settings", "theme", "world", "character", "portrait", "image", "preset", "chat", "map",
	"memory", "lore", "arc", "mapimport", "backup",
}

// TracedService registers a service whose returned errors are traced (the service and the
// code, never the text) before Wails encodes them as usual.
func TracedService[T any](name string, svc *T) application.Service {
	return application.NewServiceWithOptions(svc, application.ServiceOptions{
		MarshalError: func(err error) []byte {
			lvl := trace.Warn
			if c := trace.CodeOf(err); c == apperr.CodeBusy || c == apperr.CodeLLMAborted ||
				c == apperr.CodeNothingToRetry || c == apperr.CodePendingRoll {
				lvl = trace.Event
			}
			lvl(trace.OpBinding, trace.OneOf("service", name, serviceNames...), trace.Code(err))
			return nil // Wails' own encoding
		},
	})
}

// TraceWailsError records an error Wails reports about itself. Only the error's Go type is
// traced (its text can carry a URL or a call's arguments); the text goes to stderr as Wails
// would have written it, which no file keeps.
func TraceWailsError(err error) {
	if err == nil {
		return
	}
	trace.Warn(trace.OpBinding, trace.OneOf("service", "wails", "wails"), trace.Env("type", reflect.TypeOf(err).String()))
	fmt.Fprintln(os.Stderr, "wails:", err)
}

// TracePanic records a panic Wails caught, then exits as Wails would have. The stack has
// function names and lines only; the panic's value can be formatted story, so only its type
// is written.
func TracePanic(d *application.PanicDetails) {
	Panicked(d.Error, []byte(d.FullStackTrace))
	fmt.Fprintf(os.Stderr, "panic: %v\n%s\n", d.Error, d.StackTrace)
	os.Exit(1)
}

// Panicked writes a panic to the trace and flushes it, so it reaches the disk before the
// process ends.
func Panicked(v any, stack []byte) {
	t := "nil"
	if v != nil {
		t = reflect.TypeOf(v).String()
	}
	trace.Warn(trace.OpPanic, trace.Env("type", t), trace.Stack(stack))
	trace.FlushGlobal()
}

// TraceStatus is the Logs row of the settings screen.
type TraceStatus struct {
	Dir      string `json:"dir"`
	Detailed bool   `json:"detailed"`
}

// GetTrace says where the trace log is and whether it is detailed.
func (s *SettingsService) GetTrace(ctx context.Context) (TraceStatus, error) {
	return TraceStatus{Dir: trace.LogDir(), Detailed: trace.Detailed()}, nil
}

// SetTraceDetailed turns the trace's detail (queue stages, every skipped background run) on
// or off. Still nothing of the story.
func (s *SettingsService) SetTraceDetailed(ctx context.Context, on bool) (TraceStatus, error) {
	v := "0"
	if on {
		v = "1"
	}
	if err := s.st.SetSetting(ctx, keyTraceDetailed, v); err != nil {
		return TraceStatus{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	trace.SetDetailed(on)
	return s.GetTrace(ctx)
}

// OpenLogFolder opens the trace log's folder in the system's file manager.
func (s *SettingsService) OpenLogFolder(ctx context.Context) error {
	dir := trace.LogDir()
	if dir == "" {
		return apperr.New(apperr.CodeInvalidInput, "no log folder")
	}
	app := application.Get()
	if app == nil {
		return apperr.New(apperr.CodeInvalidInput, "no window")
	}
	if err := app.Env.OpenFileManager(dir, false); err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	return nil
}

// clientWheres are the places the screen reports an error from.
var clientWheres = []string{"window", "promise"}

// TraceClientError records an error the screen hit that reached no handler: where, and the
// app's code if it carried one. Never the message or the stack, which can quote the page.
func (s *SettingsService) TraceClientError(ctx context.Context, where, code string) error {
	trace.Warn(trace.OpClient, trace.OneOf("where", where, clientWheres...), trace.ErrCode("code", code))
	return nil
}
