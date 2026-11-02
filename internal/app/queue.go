package app

import (
	"context"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/apperr"
	"ipg/internal/session"
)

// Event names, registered in main.go so the frontend gets typed payloads.
const (
	EventChatState  = "chat.state"
	EventChatStream = "chat.stream"
	EventTrackers   = "trackers.updated"
)

// TrackersUpdated says a world's trackers changed in the background, so screens showing them
// (and the clock and presence, which trackers move) should reload.
type TrackersUpdated struct {
	WorldID string `json:"worldId"`
}

// ChatState is what the model is doing and for which world. Stage says which part of a turn
// is running ("picking", "writing"), so a pick call is not shown as a stalled reply.
type ChatState struct {
	WorldID string `json:"worldId"`
	State   string `json:"state"` // idle | thinking | narrating
	Stage   string `json:"stage"`
	// Background marks work the user did not wait for (the tracker pass). The UI must not
	// lock the composer for it: anything the user does pre-empts it.
	Background bool `json:"background"`
}

// ChatStream carries one chunk of a reply being written. Reset starts a new reply bubble.
// Reasoning marks a chunk of thinking rather than reply; Impersonate marks a turn written for
// the player, which goes to the composer rather than the transcript.
type ChatStream struct {
	WorldID     string `json:"worldId"`
	SpeakerID   string `json:"speakerId"`
	SpeakerName string `json:"speakerName"`
	Chunk       string `json:"chunk"`
	Reset       bool   `json:"reset"`
	Reasoning   bool   `json:"reasoning"`
	Impersonate bool   `json:"impersonate"`
}

// Stages.
const (
	StagePicking  = "picking"
	StageWriting  = "writing"
	StageTracking = "tracking"
)

// modelQueue is the one place model work is serialised. One queue for the whole app, not one
// per world: the server holds one model and generates sequentially, so a second world's job
// would only wait inside the server while its screen claimed to be working.
//
// Background jobs share the queue but give way: every foreground run and every transcript
// write aborts a background job and waits for it to stop, rather than being refused.
type modelQueue struct {
	q *session.Queue

	mu      sync.Mutex
	worldID string
	emit    func(name string, data any)
	// The background job in flight, if any: whether one is, how to stop it and when it has.
	background bool
	bgCancel   context.CancelFunc
	bgDone     chan struct{}
	// fgWaiting counts foreground runs on their way in; no background job starts meanwhile.
	fgWaiting int
	// bgStage is the stage the background job last reported.
	bgStage string
}

// yieldTimeout bounds how long a foreground run waits for a background job to stop. A job
// stops at its next context check, which for a model call is the HTTP request aborting.
const yieldTimeout = 10 * time.Second

// NewModelQueue builds the app's one model queue. Exported for main.go only.
func NewModelQueue() *modelQueue {
	m := &modelQueue{}
	m.q = session.NewQueue(func(st session.State) {
		m.mu.Lock()
		w, bg := m.worldID, m.background
		m.mu.Unlock()
		m.report(EventChatState, ChatState{WorldID: w, State: string(st), Background: bg})
	})
	return m
}

// setEmitter installs the event sink once the app handle exists.
func (m *modelQueue) setEmitter(emit func(name string, data any)) {
	m.mu.Lock()
	m.emit = emit
	m.mu.Unlock()
}

// report forwards an event, if there is anywhere to forward it to yet.
func (m *modelQueue) report(name string, data any) {
	m.mu.Lock()
	emit := m.emit
	m.mu.Unlock()
	if emit != nil {
		emit(name, data)
	}
}

// run executes fn as the single job, on behalf of a world. A background job is stopped first;
// another foreground job makes it refuse with ERR_BUSY.
func (m *modelQueue) run(ctx context.Context, worldID string, fn func(context.Context) error) error {
	m.mu.Lock()
	m.fgWaiting++
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.fgWaiting--
		m.mu.Unlock()
	}()
	m.yield()
	m.mu.Lock()
	if !m.q.Busy() {
		m.worldID = worldID
		m.background = false
	}
	m.mu.Unlock()
	return m.q.Run(ctx, fn)
}

// runBackground starts fn as a background job if the queue is free, and does nothing
// otherwise: background work is best-effort and never waits its turn.
func (m *modelQueue) runBackground(worldID string, timeout time.Duration, fn func(context.Context) error) {
	m.mu.Lock()
	if m.fgWaiting > 0 || m.q.Busy() || m.bgDone != nil {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	done := make(chan struct{})
	m.background, m.bgCancel, m.bgDone, m.worldID = true, cancel, done, worldID
	m.mu.Unlock()
	go func() {
		defer func() {
			m.mu.Lock()
			m.background, m.bgCancel, m.bgDone, m.bgStage = false, nil, nil, ""
			m.mu.Unlock()
			cancel()
			close(done)
		}()
		_ = m.q.Run(ctx, fn)
	}()
}

// yield stops the background job, if any, and waits for it to finish.
func (m *modelQueue) yield() {
	m.mu.Lock()
	cancel, done := m.bgCancel, m.bgDone
	m.mu.Unlock()
	if done == nil {
		return
	}
	cancel()
	select {
	case <-done:
	case <-time.After(yieldTimeout):
	}
}

// foregroundBusy reports whether the user is waiting on a job.
func (m *modelQueue) foregroundBusy() bool {
	m.mu.Lock()
	bg := m.background
	m.mu.Unlock()
	return m.q.Busy() && !bg
}

// clear guards a write that a running job would be reading: it refuses while the user waits
// on a generation, and stops background work.
func (m *modelQueue) clear() error {
	if m.foregroundBusy() {
		return apperr.New(apperr.CodeBusy, "a generation is running")
	}
	m.yield()
	if m.q.Busy() {
		return apperr.New(apperr.CodeBusy, "a generation is running")
	}
	return nil
}

// idle waits for any background job to finish. Tests use it; the app never needs to.
func (m *modelQueue) idle() {
	m.mu.Lock()
	done := m.bgDone
	m.mu.Unlock()
	if done != nil {
		<-done
	}
}

// stage reports which part of a turn is running.
func (m *modelQueue) stage(worldID, stage string) {
	m.mu.Lock()
	bg := m.background
	if bg {
		m.bgStage = stage
	}
	m.mu.Unlock()
	m.report(EventChatState, ChatState{WorldID: worldID, State: string(m.q.State()), Stage: stage, Background: bg})
}

// wailsEmitter returns an emitter bound to the running app, or nil outside one (tests).
func wailsEmitter() func(string, any) {
	app := application.Get()
	if app == nil {
		return nil
	}
	return func(name string, data any) { app.Event.Emit(name, data) }
}

// backgroundFor reports whether a background job is running for a world.
func (m *modelQueue) backgroundFor(worldID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.background && m.worldID == worldID
}

// backgroundStage reports whether a background job runs for a world, and its stage.
func (m *modelQueue) backgroundStage(worldID string) (bool, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.background && m.worldID == worldID {
		return true, m.bgStage
	}
	return false, ""
}
