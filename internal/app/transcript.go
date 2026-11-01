package app

import (
	"context"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

// editing the record after the fact, and stopping a turn in flight.
//
// Split out of sessionservice.go, which had grown to 3547 lines. Nothing moved but the
// declarations themselves; SessionService is one type across these files and worldtick.go
// and rollup.go, exactly as CanonService and PlaceService are each spread over two.

// EditTurn rewrites the prose of one turn, leaving everything the engine decided alone.
//
// A director's tool: a model that mangled a name, a line the player wants tightened, a reply
// that contradicts what was on the page two beats ago. It changes the transcript, which is
// what the Narrator's history is read from, so the next turn is answered against the corrected
// text — which is the whole point.
//
// What it does NOT do is unwind anything. A check that wounded a bandit wounded them; deleting
// the sentence describing it does not heal them, and the turn counter does not move. The UI
// says so in as many words, because a control that looks like an undo and is not is worse than
// no control at all.
func (s *SessionService) EditTurn(ctx context.Context, campaignID, turnID, content string) (store.Turn, error) {
	if strings.TrimSpace(content) == "" {
		return store.Turn{}, apperr.New(apperr.CodeInvalidInput, "empty content")
	}
	// Refused rather than queued. A turn in flight is reading the transcript to build its
	// prompt and will append to it when it lands, and editing underneath that is a race with
	// nothing useful on the other side of it — the player can wait the few seconds.
	if err := refuseWhilePending(ctx, s.st, campaignID); err != nil {
		return store.Turn{}, err
	}
	if s.queueFor(campaignID).Busy() {
		return store.Turn{}, apperr.New(apperr.CodeBusy, "a turn is in progress")
	}
	if err := s.st.UpdateTurn(ctx, campaignID, turnID, content); err != nil {
		return store.Turn{}, codedStorageErr(err)
	}
	return s.turnByID(ctx, campaignID, turnID)
}

// RemoveTurn deletes one turn from the transcript.
//
// Same caveat as EditTurn and a larger one: the turn counter is NOT rewound. Reusing a turn
// number would put two different generations at the same (seed, turn) point, and tag lifetimes
// are measured against the same counter. The gap in idx costs nothing — every read orders by
// it — but it does mean deleting a turn is not the same as it never having happened.
func (s *SessionService) RemoveTurn(ctx context.Context, campaignID, turnID string) error {
	// The same guard as the edit above, and for the sharper version of its reason: the row a
	// pending check is about to attach its roll to is in this transcript.
	if err := refuseWhilePending(ctx, s.st, campaignID); err != nil {
		return err
	}
	if s.queueFor(campaignID).Busy() {
		return apperr.New(apperr.CodeBusy, "a turn is in progress")
	}
	if err := s.st.DeleteTurn(ctx, campaignID, turnID); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// turnByID reads one turn back out of the current scene.
//
// Scene-scoped like everything else the player reads: an id that is not in the scene on screen
// is not a turn this screen can be showing.
func (s *SessionService) turnByID(ctx context.Context, campaignID, turnID string) (store.Turn, error) {
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return store.Turn{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	turns, err := s.st.SceneTurns(ctx, campaignID, scene.ID, 200)
	if err != nil {
		return store.Turn{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	for _, t := range turns {
		if t.ID == turnID {
			return t, nil
		}
	}
	return store.Turn{}, apperr.New(apperr.CodeNotFound, "no such turn in this scene")
}

// Abort cancels the in-flight turn, both locally and at the server.
func (s *SessionService) Abort(ctx context.Context, campaignID string) error {
	s.queueFor(campaignID).Abort()
	// Cancelling the HTTP request stops us reading, but the server keeps generating and
	// would block the next turn; this frees it.
	if client := s.settings.koboldClient(); client != nil {
		_ = client.Abort(ctx, "")
	}
	return nil
}
