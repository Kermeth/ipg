package app

import (
	"context"
	"encoding/json"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/rules"
	"ipg/internal/session"
	"ipg/internal/store"
)

// the service itself: what it holds, how it talks to the queue, and the
// events it emits.
//
// Split out of sessionservice.go, which had grown to 3547 lines. Nothing moved but the
// declarations themselves; SessionService is one type across these files and worldtick.go
// and rollup.go, exactly as CanonService and PlaceService are each spread over two.

// Events emitted to the frontend during a turn.
const (
	EventNarrationDelta = "narration.delta"
	EventTurnState      = "turn.state"
	EventTurnStage      = "turn.stage"
	EventRoll           = "turn.roll"
	EventSpeaker        = "turn.speaker"
	EventChronicle      = "scene.chronicled"
	// EventPending says a campaign has started, or finished, waiting on a roll.
	EventPending = "turn.pending"
)

// TurnPending is whether a campaign is waiting on a roll, addressed to one campaign.
//
// A struct for TurnState's and TurnStage's reason: one queue set serves every campaign, so an
// event with no campaign id on it broadcasts — and a roll prompt appearing on a play screen
// that was not waiting for anything is that defect wearing a different hat.
type TurnPending struct {
	CampaignID string `json:"campaignId"`
	Pending    bool   `json:"pending"`
}

// TurnState is the queue's state, addressed to one campaign.
//
// The queue's own State enum is unchanged and stays shared with the authoring services: what
// was missing was never a finer state, it was whose state it is.
type TurnState struct {
	CampaignID string `json:"campaignId"`
	State      string `json:"state"`
}

// TurnStage is which part of a turn is running, addressed to one campaign.
//
// Separate from TurnState because they answer different questions. The queue knows whether a
// job is in flight and whether tokens are arriving, and reported both as one grey "Rolling…"
// — for routing, for a check, for narration, and for the fifteen seconds of a scene end,
// which is the wait that most needed explaining. Any long backend step needs its own visible
// state or it reads as a hang.
type TurnStage struct {
	CampaignID string `json:"campaignId"`
	// Stage is one of the Stage* constants, or empty when nothing is running.
	Stage string `json:"stage"`
}

// The stages of a turn, in the order they can occur. Rendered by the frontend, which owns
// the words: Go returns codes, never prose.
const (
	StageRouting   = "routing"
	StageChecking  = "checking"
	StageDirecting = "directing"
	StageNarrating = "narrating"
	// StageSpeaking is the second generation on a narrated turn: the world has answered, and
	// now one of the people standing in it does. Its own stage rather than a second
	// "narrating", because it is a second five-second wait and a spinner that does not change
	// looks like a spinner that is stuck — the same argument that produced turn.stage at all.
	StageSpeaking    = "speaking"
	StageChronicling = "chronicling"
	// StageSummarising is the rollup, which runs on one scene close in five. Its own stage
	// rather than sharing the chronicler's: it is a second generation the player is waiting
	// through, and a close that takes twice as long for no visible reason reads as a hang.
	StageSummarising = "summarising"
	// StageMoving is the wayfinder reading the beat that was just written to see whether it
	// left the player somewhere else. It runs only on the beats that name another place, so
	// unlike the stages above it is absent from most turns entirely.
	StageMoving = "moving"
	// StageAdvancing is the world moving on its own, on one scene close in TickEvery.
	// StageSummarising's reason: another generation the player is waiting through on a
	// close that is already long, and an unexplained few seconds reads as a hang.
	StageAdvancing = "advancing"
	// StageEmbodying is a threat that just filled its clock being given a body: a description,
	// what makes it formidable, and the way in. StageSummarising's and StageAdvancing's reason
	// once more — another generation on a close that is already long — and it is the rarest of
	// the three, since it fires only on the closes where something actually landed AND that
	// something was not already somebody in the cast.
	StageEmbodying = "embodying"
	StageOpening   = "opening"
	// StagePlanning is the planner deciding what the next scene is for. StageSummarising's and
	// StageAdvancing's reason once more: another generation on a close that is already long,
	// and a few unexplained seconds read as a hang. It also appears mid-turn on the rare beat
	// that re-plans.
	StagePlanning = "planning"
)

// SessionService runs play. Model calls go through the shared queue in queues.go, which the
// authoring services use too: KoboldCpp generates sequentially, so nothing may overlap a turn.
type SessionService struct {
	st       *store.Store
	settings *SettingsService
	queues   *modelQueues

	app *application.App
}

// NewSessionService builds the service.
func NewSessionService(st *store.Store, settings *SettingsService, queues *modelQueues) *SessionService {
	return &SessionService{st: st, settings: settings, queues: queues}
}

// ServiceStartup captures the app handle used to emit streaming events.
//
// The queues are shared with services constructed before this runs, so the emitter is
// installed here rather than passed in: this is the first moment an app handle exists.
func (s *SessionService) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	s.app = application.Get()
	s.queues.setEmitter(s.emit)
	return nil
}

// queueFor returns the campaign's queue.
func (s *SessionService) queueFor(campaignID string) *session.Queue {
	return s.queues.For(campaignID)
}

func (s *SessionService) emit(name string, data any) {
	if s.app == nil {
		return
	}
	s.app.Event.Emit(name, data)
}

// stage announces which part of a turn is running. An empty stage clears it.
func (s *SessionService) stage(campaignID, stage string) {
	s.emit(EventTurnStage, TurnStage{CampaignID: campaignID, Stage: stage})
}

// emitRoll sends the roll to the screen, ahead of the prose that will describe it.
//
// The whole structure rather than the readout line: the screen shows which side each modifier
// came from and whether it inverted, and a display that has to parse the readout back out
// again is a display that pins that string as a format. nil clears the box — a check that
// could not be resolved has no arithmetic to show, and leaving the previous one up would
// attach it to the wrong beat.
func (s *SessionService) emitRoll(d *rules.Detail) {
	if d == nil {
		s.emit(EventRoll, "")
		return
	}
	encoded, err := json.Marshal(d)
	if err != nil {
		s.emit(EventRoll, "")
		return
	}
	s.emit(EventRoll, string(encoded))
}
