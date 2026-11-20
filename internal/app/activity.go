package app

import (
	"context"
	"sync"
	"time"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/trace"
)

// The activity log says what background work did for a world: each step (trackers, memory,
// meanwhile, places, map, embeddings) that did something, or failed, or was stopped. Steps
// that had nothing to do leave no entry. It lives in memory for the session; nothing about it
// is stored.

// EventActivity says a world's activity log changed.
const EventActivity = "activity.updated"

// ActivityUpdated is the payload of EventActivity.
type ActivityUpdated struct {
	WorldID string `json:"worldId"`
}

// Activity kinds.
const (
	KindTrackers  = "trackers"
	KindMemory    = "memory"
	KindMeanwhile = "meanwhile"
	KindPlaces    = "places"
	KindMap       = "map"
	KindEmbed     = "embed"
	KindSummary   = "summary"
	KindArc       = "arc"
)

// ActivityEntry is one background step. Code says what happened (the frontend words it as
// activity.<code>, with N, M, From, To and Names); ErrorCode says why it failed.
type ActivityEntry struct {
	At        int64    `json:"at"` // unix milliseconds
	Kind      string   `json:"kind"`
	Status    string   `json:"status"` // done | failed | stopped
	Code      string   `json:"code"`
	N         int      `json:"n"`
	M         int      `json:"m"`
	From      int      `json:"from"`
	To        int      `json:"to"`
	Names     []string `json:"names"`
	ErrorCode string   `json:"errorCode"`
	// ErrorDetail is the failure's developer text (a provider's status and message, say),
	// shown on request. It may quote the server's answer, so it lives here in memory only and
	// is never traced or stored.
	ErrorDetail string `json:"errorDetail"`
	Ms          int64  `json:"ms"`
	// Capture and MsgIdx name the model call of the step (its purpose and the message it was
	// about, -1 for none), so the user can flag its kept answer (FlagCapture). Capture is ""
	// when the step made no call.
	Capture string `json:"capture"`
	MsgIdx  int    `json:"msgIdx"`
}

// activityCap is how many entries a world keeps.
const activityCap = 40

type activityLog struct {
	mu      sync.Mutex
	byWorld map[string][]ActivityEntry
}

func newActivityLog() *activityLog { return &activityLog{byWorld: map[string][]ActivityEntry{}} }

func (l *activityLog) add(worldID string, e ActivityEntry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	list := append(l.byWorld[worldID], e)
	if len(list) > activityCap {
		list = list[len(list)-activityCap:]
	}
	l.byWorld[worldID] = list
}

// newestFirst returns a copy of a world's entries, newest first.
func (l *activityLog) newestFirst(worldID string) []ActivityEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	list := l.byWorld[worldID]
	out := make([]ActivityEntry, len(list))
	for i, e := range list {
		out[len(list)-1-i] = e
	}
	return out
}

type noteKey struct{}

// noteFrom is the entry the running step fills in, or nil outside a step.
func noteFrom(ctx context.Context) *ActivityEntry {
	n, _ := ctx.Value(noteKey{}).(*ActivityEntry)
	return n
}

// noted fills in the running step's entry, if there is one.
func noted(ctx context.Context, fill func(*ActivityEntry)) {
	if n := noteFrom(ctx); n != nil {
		fill(n)
	}
}

// step runs one piece of background work and logs it if it did anything, failed, or was
// stopped part-way. It reports whether the run should go on (the user has not taken over).
func (s *ChatService) step(ctx context.Context, worldID, kind string, fn func(context.Context) error) bool {
	if ctx.Err() != nil {
		return false
	}
	note := &ActivityEntry{}
	start := time.Now()
	err := fn(context.WithValue(ctx, noteKey{}, note))
	note.Kind, note.At, note.Ms = kind, time.Now().UnixMilli(), time.Since(start).Milliseconds()
	traceStep(worldID, kind, note, err)
	switch {
	case ctx.Err() != nil || apperr.CodeOf(err) == apperr.CodeLLMAborted:
		if note.Code == "" && err == nil {
			return false
		}
		note.Status = "stopped"
	case err != nil:
		note.Status, note.ErrorCode, note.ErrorDetail = "failed", apperr.CodeOf(err), apperr.DetailOf(err)
	case note.Code == "":
		return true
	default:
		note.Status = "done"
	}
	s.activity.add(worldID, *note)
	s.queue.report(EventActivity, ActivityUpdated{WorldID: worldID})
	return ctx.Err() == nil
}

// stepKinds are the background steps, as the trace names them.
var stepKinds = []string{KindTrackers, KindMemory, KindMeanwhile, KindPlaces, KindMap, KindEmbed, KindSummary, KindArc, KindPeople}

// traceStep writes a background step to the trace: its kind, its note's code and numbers, the
// call it made, how long it took and how it ended. Never the note's names. A step that did
// nothing is detail.
func traceStep(worldID, kind string, note *ActivityEntry, err error) {
	ev := trace.Event
	switch {
	case trace.CodeOf(err) != "" && trace.CodeOf(err) != apperr.CodeLLMAborted:
		ev = trace.Warn
	case note.Code == "" && err == nil:
		ev = trace.Debug
	}
	ev(trace.OpStep, trace.ID("world", worldID), trace.OneOf("kind", kind, stepKinds...),
		trace.Word("note", note.Code), trace.N("n", note.N), trace.N("m", note.M),
		trace.N("from", note.From), trace.N("to", note.To), trace.N("names", len(note.Names)),
		trace.OneOf("purpose", note.Capture, capture.Purposes...), trace.N("msgIdx", note.MsgIdx),
		trace.N64("ms", note.Ms), trace.Code(err))
}

// ActivityView is the activity drawer's state.
type ActivityView struct {
	// Running is true while background work runs for this world; Stage says which.
	Running bool            `json:"running"`
	Stage   string          `json:"stage"`
	Entries []ActivityEntry `json:"entries"`
}

// Activity returns what background work has done for a world this session, newest first.
func (s *ChatService) Activity(_ context.Context, worldID string) (ActivityView, error) {
	running, stage := s.queue.backgroundStage(worldID)
	return ActivityView{Running: running, Stage: stage, Entries: s.activity.newestFirst(worldID)}, nil
}
