// Package session runs the turn pipeline.
//
// It owns the single work queue every model call passes through. KoboldCpp serves one model
// and generates sequentially, so concurrency here would only queue inside the server while
// making the UI lie about what is happening.
package session

import (
	"context"
	"sync"

	"ipg/internal/apperr"
)

// State is what the single worker is doing, mirrored to the UI.
type State string

const (
	StateIdle      State = "idle"
	StateThinking  State = "thinking"  // request sent, nothing streamed back yet
	StateNarrating State = "narrating" // tokens arriving
)

// Queue serialises model work and exposes the current state.
//
// Only one job runs at a time. A second submission while one is in flight is refused rather
// than queued: the player pressing enter twice should not silently buy two narrations of the
// same moment, minutes apart.
type Queue struct {
	mu      sync.Mutex
	running bool
	state   State
	cancel  context.CancelFunc

	// OnState is called whenever the state changes, for the UI. Never nil after New.
	OnState func(State)
}

// NewQueue builds a queue. onState may be nil.
func NewQueue(onState func(State)) *Queue {
	if onState == nil {
		onState = func(State) {}
	}
	return &Queue{state: StateIdle, OnState: onState}
}

// State reports what the worker is doing.
func (q *Queue) State() State {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.state
}

// Busy reports whether a job is in flight.
func (q *Queue) Busy() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.running
}

// Run executes fn as the single active job.
//
// The context passed to fn is cancelled by Abort. Returns ERR_BUSY-shaped refusal if
// something is already running.
func (q *Queue) Run(ctx context.Context, fn func(context.Context) error) error {
	q.mu.Lock()
	if q.running {
		q.mu.Unlock()
		return apperr.New(apperr.CodeBusy, "a turn is already in progress")
	}
	runCtx, cancel := context.WithCancel(ctx)
	q.running = true
	q.cancel = cancel
	q.mu.Unlock()

	q.setState(StateThinking)
	defer func() {
		q.mu.Lock()
		q.running = false
		q.cancel = nil
		q.mu.Unlock()
		cancel()
		q.setState(StateIdle)
	}()

	return fn(runCtx)
}

// Abort cancels the running job, if any. Safe to call when idle.
func (q *Queue) Abort() {
	q.mu.Lock()
	cancel := q.cancel
	q.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// setState records the state and notifies. Called from the worker goroutine only.
func (q *Queue) setState(s State) {
	q.mu.Lock()
	changed := q.state != s
	q.state = s
	q.mu.Unlock()
	if changed {
		q.OnState(s)
	}
}

// Streaming marks the transition from waiting to receiving tokens, so the UI can stop
// showing a spinner the moment the first fragment lands.
func (q *Queue) Streaming() { q.setState(StateNarrating) }
