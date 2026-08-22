package main

import (
	"sync"

	"ipg/internal/session"
)

// modelQueues is the single place every model call in the app is serialised.
//
// It used to live inside SessionService, which was fine while play was the only thing that
// talked to the model. Reading a character's description is a model call made from an
// authoring screen, and KoboldCpp generates sequentially — so without a shared queue an
// inference started mid-turn would make that turn visibly slower with no visible cause, and
// CLAUDE.md's "background work never runs during a turn" would stop being true.
//
// One queue per campaign, not one globally: two campaigns are independent games. They still
// contend for the one model, and KoboldCpp queues them, but neither should be told the
// other's turn is already in progress.
type modelQueues struct {
	mu   sync.Mutex
	m    map[string]*session.Queue
	emit func(name string, data any)
}

func newModelQueues() *modelQueues {
	return &modelQueues{m: map[string]*session.Queue{}}
}

// setEmitter installs the event sink once the app handle exists.
//
// Separate from construction because the handle is only available in ServiceStartup, and the
// queues have to be shared with services built before that. Queues read the emitter at the
// moment they report, not when they are created, so a queue made before startup still emits.
func (q *modelQueues) setEmitter(emit func(name string, data any)) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.emit = emit
}

// For returns the campaign's queue, creating it on first use.
func (q *modelQueues) For(campaignID string) *session.Queue {
	q.mu.Lock()
	defer q.mu.Unlock()
	if existing, ok := q.m[campaignID]; ok {
		return existing
	}
	// The campaign travels with the state. Without it the event broadcast, so reading a
	// character's card in one campaign put "Thinking…" on the play screen of another — an
	// honest report of a busy model, and indistinguishable from a bug.
	queue := session.NewQueue(func(st session.State) {
		q.report(EventTurnState, TurnState{CampaignID: campaignID, State: string(st)})
	})
	q.m[campaignID] = queue
	return queue
}

// report forwards an event, if there is anywhere to forward it to yet.
func (q *modelQueues) report(name string, data any) {
	q.mu.Lock()
	emit := q.emit
	q.mu.Unlock()
	if emit != nil {
		emit(name, data)
	}
}
