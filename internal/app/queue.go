package app

import (
	"context"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/session"
)

// Event names, registered in main.go so the frontend gets typed payloads.
const (
	EventChatState  = "chat.state"
	EventChatStream = "chat.stream"
)

// ChatState is what the model is doing and for which world. Stage says which part of a turn
// is running ("picking", "writing"), so a pick call is not shown as a stalled reply.
type ChatState struct {
	WorldID string `json:"worldId"`
	State   string `json:"state"` // idle | thinking | narrating
	Stage   string `json:"stage"`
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
	StagePicking = "picking"
	StageWriting = "writing"
)

// modelQueue is the one place model work is serialised. One queue for the whole app, not one
// per world: the server holds one model and generates sequentially, so a second world's job
// would only wait inside the server while its screen claimed to be working.
type modelQueue struct {
	q *session.Queue

	mu      sync.Mutex
	worldID string
	emit    func(name string, data any)
}

// NewModelQueue builds the app's one model queue. Exported for main.go only.
func NewModelQueue() *modelQueue {
	m := &modelQueue{}
	m.q = session.NewQueue(func(st session.State) {
		m.mu.Lock()
		w := m.worldID
		m.mu.Unlock()
		m.report(EventChatState, ChatState{WorldID: w, State: string(st)})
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

// run executes fn as the single job, on behalf of a world. It refuses with ERR_BUSY when
// anything is already running.
func (m *modelQueue) run(ctx context.Context, worldID string, fn func(context.Context) error) error {
	m.mu.Lock()
	if !m.q.Busy() {
		m.worldID = worldID
	}
	m.mu.Unlock()
	return m.q.Run(ctx, fn)
}

// stage reports which part of a turn is running.
func (m *modelQueue) stage(worldID, stage string) {
	m.report(EventChatState, ChatState{WorldID: worldID, State: string(m.q.State()), Stage: stage})
}

// wailsEmitter returns an emitter bound to the running app, or nil outside one (tests).
func wailsEmitter() func(string, any) {
	app := application.Get()
	if app == nil {
		return nil
	}
	return func(name string, data any) { app.Event.Emit(name, data) }
}
