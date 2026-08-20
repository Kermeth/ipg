package main

import (
	"context"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/canon"
	"ipg/internal/rules"
	"ipg/internal/session"
	"ipg/internal/store"
)

// HistoryTurns is how much verbatim transcript enters a prompt.
//
// Deliberately small: the window is 8–16k and canon plus tags already claim part of it.
// Anything older is the chronicler's job to summarise from M7, not the prompt's to carry.
const HistoryTurns = 12

// Events emitted to the frontend during a turn.
const (
	EventNarrationDelta = "narration.delta"
	EventTurnState      = "turn.state"
)

// PlayView is the play screen's state.
type PlayView struct {
	Campaign store.Campaign  `json:"campaign"`
	Turns    []store.Turn    `json:"turns"`
	State    string          `json:"state"`
	Scene    store.Scene     `json:"scene"`
	Status   ConnectionState `json:"status"`
}

// ConnectionState is a trimmed connection report for the play screen, so it can explain
// itself when no model is reachable instead of failing on submit.
type ConnectionState struct {
	Connected bool   `json:"connected"`
	Model     string `json:"model"`
	ErrorCode string `json:"errorCode"`
}

// SessionService runs play: it owns the single work queue every model call passes through.
type SessionService struct {
	st       *store.Store
	settings *SettingsService

	app *application.App

	mu     sync.Mutex
	queues map[string]*session.Queue // one per campaign
}

// NewSessionService builds the service.
func NewSessionService(st *store.Store, settings *SettingsService) *SessionService {
	return &SessionService{st: st, settings: settings, queues: map[string]*session.Queue{}}
}

// ServiceStartup captures the app handle used to emit streaming events.
func (s *SessionService) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	s.app = application.Get()
	return nil
}

// queueFor returns the campaign's queue, creating it on first use.
//
// Per campaign rather than global: two campaigns are independent games. They still contend
// for the one model, and KoboldCpp queues them, but neither should be told the other's turn
// is "already in progress".
func (s *SessionService) queueFor(campaignID string) *session.Queue {
	s.mu.Lock()
	defer s.mu.Unlock()
	if q, ok := s.queues[campaignID]; ok {
		return q
	}
	q := session.NewQueue(func(st session.State) {
		s.emit(EventTurnState, string(st))
	})
	s.queues[campaignID] = q
	return q
}

func (s *SessionService) emit(name, data string) {
	if s.app == nil {
		return
	}
	s.app.Event.Emit(name, data)
}

// View loads the play screen: the transcript, the current scene, and whether a model is
// reachable.
func (s *SessionService) View(ctx context.Context, campaignID string) (PlayView, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return PlayView{}, codedStorageErr(err)
	}
	turns, err := s.st.RecentTurns(ctx, campaignID, 200)
	if err != nil {
		return PlayView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return PlayView{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	status := ConnectionState{}
	if client := s.settings.koboldClient(); client == nil {
		status.ErrorCode = apperr.CodeInvalidEndpoint
	} else if info, err := client.Health(ctx); err != nil {
		status.ErrorCode = apperr.CodeOf(err)
	} else {
		status.Connected, status.Model = true, info.Model
	}

	return PlayView{
		Campaign: c, Turns: turns, Scene: scene,
		State: string(s.queueFor(campaignID).State()), Status: status,
	}, nil
}

// Submit runs one turn: record the player's input, stream the Narrator's reply, record it.
//
// Narration streams over EventNarrationDelta rather than being returned, so the first words
// reach the screen while the rest is still generating — on local hardware that is the
// difference between a responsive game and a progress bar.
func (s *SessionService) Submit(ctx context.Context, campaignID, input string) (store.Turn, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return store.Turn{}, apperr.New(apperr.CodeInvalidInput, "empty input")
	}
	client := s.settings.koboldClient()
	if client == nil {
		return store.Turn{}, apperr.New(apperr.CodeNoModel, "no KoboldCpp endpoint configured")
	}

	var narration store.Turn
	err := s.queueFor(campaignID).Run(ctx, func(runCtx context.Context) error {
		in, scene, err := s.buildInput(runCtx, campaignID, input)
		if err != nil {
			return err
		}

		// The player's turn is recorded before generation, so an aborted or failed
		// narration still leaves what they said in the transcript.
		if _, err := s.st.AppendTurn(runCtx, campaignID, scene.ID, store.RolePlayer, input, 0); err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}

		var sb strings.Builder
		q := s.queueFor(campaignID)
		err = agents.NewNarrator(client).Narrate(runCtx, in, func(chunk string) error {
			if sb.Len() == 0 {
				q.Streaming() // first fragment: the UI can drop its spinner
			}
			sb.WriteString(chunk)
			s.emit(EventNarrationDelta, chunk)
			return nil
		})

		text := strings.TrimSpace(sb.String())
		if err != nil {
			// Keep whatever streamed before an abort: half a paragraph the player already
			// read must not vanish from the transcript.
			if text != "" {
				narration, _ = s.st.AppendTurn(runCtx, campaignID, scene.ID, store.RoleNarrator, text, 0)
			}
			return err
		}
		if text == "" {
			return apperr.New(apperr.CodeKoboldBadResponse, "the model returned nothing")
		}

		narration, err = s.st.AppendTurn(runCtx, campaignID, scene.ID, store.RoleNarrator, text, 0)
		if err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}
		return nil
	})
	if err != nil {
		return narration, err
	}
	return narration, nil
}

// buildInput assembles everything the Narrator sees for one turn.
func (s *SessionService) buildInput(ctx context.Context, campaignID, input string) (agents.NarratorInput, store.Scene, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, codedStorageErr(err)
	}
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, codedStorageErr(err)
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	tags, err := s.st.ActiveTags(ctx, campaignID, pc.ID)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	history, err := s.st.RecentTurns(ctx, campaignID, HistoryTurns)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// Canon is rebuilt each turn so edits in the World tab take effect immediately.
	worldRules, err := s.st.WorldRules(ctx, campaignID)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	factions, err := s.st.Factions(ctx, campaignID)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	block, err := canon.Build(entriesFor(worldRules, factions), CanonBudget, canon.Estimate)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, apperr.Wrap(apperr.CodeInternal, err)
	}

	exchanges := make([]agents.Exchange, 0, len(history))
	for _, t := range history {
		exchanges = append(exchanges, agents.Exchange{Role: t.Role, Content: t.Content})
	}

	return agents.NarratorInput{
		NarrativeLang: c.NarrativeLang,
		Canon:         block.Text,
		Brief:         c.Brief,
		CharacterName: pc.Name,
		Persona:       pc.Persona,
		Tags:          tags,
		History:       exchanges,
		PlayerInput:   input,
	}, scene, nil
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

// EndScene closes the current scene and expires its scene-scoped tags.
func (s *SessionService) EndScene(ctx context.Context, campaignID string) (PlayView, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return PlayView{}, codedStorageErr(err)
	}
	if _, err := s.st.ExpireBoundary(ctx, campaignID, rules.BoundaryScene, c.TurnCounter); err != nil {
		return PlayView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	if err := s.st.EndScene(ctx, campaignID); err != nil {
		return PlayView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	return s.View(ctx, campaignID)
}
