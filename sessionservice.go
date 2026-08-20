package main

import (
	"context"
	"sort"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/canon"
	"ipg/internal/memory"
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
	EventRoll           = "turn.roll"
	EventSpeaker        = "turn.speaker"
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
		in, scene, c, pc, err := s.buildInput(runCtx, campaignID, input)
		if err != nil {
			return err
		}

		// The player's turn is recorded before generation, so an aborted or failed
		// narration still leaves what they said in the transcript.
		if _, err := s.st.AppendTurn(runCtx, campaignID, scene.ID, store.RolePlayer, input, 0); err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}

		// Route first so only the agents that are needed run. A sequential server makes
		// every avoidable call seconds of dead time.
		npcs, _ := s.st.NPCs(runCtx, campaignID)
		names := make([]string, 0, len(npcs))
		for _, n := range npcs {
			names = append(names, n.Name)
		}
		decision, _ := agents.NewRouter(client).Route(runCtx, input, names)

		if decision.Kind == agents.KindSkillCheck {
			readout, err := s.resolveCheck(runCtx, campaignID, c, pc, input)
			if err != nil {
				// A failed check must not sink the turn: fall through and narrate, so the
				// player gets prose rather than an error for an ordinary action.
				s.emit(EventRoll, "")
			} else {
				in.Outcome = readout
				s.emit(EventRoll, readout)
			}
		}

		var sb strings.Builder
		q := s.queueFor(campaignID)
		onChunk := func(chunk string) error {
			if sb.Len() == 0 {
				q.Streaming() // first fragment: the UI can drop its spinner
			}
			sb.WriteString(chunk)
			s.emit(EventNarrationDelta, chunk)
			return nil
		}

		// Decide who answers. If the router named an NPC we can actually load, they speak;
		// otherwise the Narrator does, rather than inventing a character to reply.
		speakerRole := store.RoleNarrator
		var npcIn *agents.NPCInput
		if decision.Kind == agents.KindNPCTalk {
			if npc, ok := findByName(npcs, decision.Target); ok {
				if built, buildErr := s.npcInput(runCtx, campaignID, c, pc, npc, in, input); buildErr == nil {
					npcIn = &built
					speakerRole = store.RoleNPC
					s.emit(EventSpeaker, npc.Name)
				}
			}
		}

		if npcIn != nil {
			err = agents.NewNPC(client).Speak(runCtx, *npcIn, onChunk)
		} else {
			err = agents.NewNarrator(client).Narrate(runCtx, in, onChunk)
		}

		text := strings.TrimSpace(sb.String())
		if err != nil {
			// Keep whatever streamed before an abort: half a paragraph the player already
			// read must not vanish from the transcript.
			if text != "" {
				narration, _ = s.st.AppendTurn(runCtx, campaignID, scene.ID, speakerRole, text, 0)
			}
			return err
		}
		if text == "" {
			return apperr.New(apperr.CodeKoboldBadResponse, "the model returned nothing")
		}

		narration, err = s.st.AppendTurn(runCtx, campaignID, scene.ID, speakerRole, text, 0)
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
func (s *SessionService) buildInput(ctx context.Context, campaignID, input string) (agents.NarratorInput, store.Scene, store.Campaign, store.Character, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, store.Campaign{}, store.Character{}, codedStorageErr(err)
	}
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, store.Campaign{}, store.Character{}, codedStorageErr(err)
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, store.Campaign{}, store.Character{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	tags, err := s.st.ActiveTags(ctx, campaignID, pc.ID)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, store.Campaign{}, store.Character{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	history, err := s.st.RecentTurns(ctx, campaignID, HistoryTurns)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, store.Campaign{}, store.Character{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// Canon is rebuilt each turn so edits in the World tab take effect immediately.
	worldRules, err := s.st.WorldRules(ctx, campaignID)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, store.Campaign{}, store.Character{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	factions, err := s.st.Factions(ctx, campaignID)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, store.Campaign{}, store.Character{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	block, err := canon.Build(entriesFor(worldRules, factions), CanonBudget, canon.Estimate)
	if err != nil {
		return agents.NarratorInput{}, store.Scene{}, store.Campaign{}, store.Character{}, apperr.Wrap(apperr.CodeInternal, err)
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
	}, scene, c, pc, nil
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

// resolveCheck runs a skill check: ask the agent which tags apply and what each band costs,
// roll, apply the winning branch, and return the readout for the Narrator.
//
// The agent commits to consequences for all three bands before the dice are rolled, so it
// states the stakes without knowing the result. Go owns the arithmetic and the state change.
func (s *SessionService) resolveCheck(
	ctx context.Context, campaignID string, c store.Campaign, pc store.Character, input string,
) (string, error) {
	client := s.settings.koboldClient()
	if client == nil {
		return "", apperr.New(apperr.CodeNoModel, "no model")
	}

	actorTags, err := s.st.ActiveTags(ctx, campaignID, pc.ID)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeStorage, err)
	}
	all, err := s.st.AllActiveTags(ctx, campaignID)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeStorage, err)
	}

	// Everything in the campaign that is not the player character is a potential target.
	byOwner := map[string][]rules.Tag{}
	for _, t := range all {
		if t.OwnerID == pc.ID {
			continue
		}
		byOwner[t.OwnerID] = append(byOwner[t.OwnerID], t)
	}
	scene := make([]agents.SceneEntity, 0, len(byOwner))
	for id, tags := range byOwner {
		scene = append(scene, agents.SceneEntity{ID: id, Tags: tags})
	}
	sort.Slice(scene, func(i, j int) bool { return scene[i].ID < scene[j].ID })

	plan, err := agents.NewSkillCheck(client).Plan(ctx, agents.SkillCheckInput{
		NarrativeLang: c.NarrativeLang,
		ActorName:     pc.Name,
		ActorTags:     actorTags,
		Scene:         scene,
		Vocabulary:    s.vocabulary(ctx, campaignID),
		PlayerInput:   input,
	})
	if err != nil {
		return "", err
	}

	target := &rules.Participant{ID: plan.Target, Tags: byOwner[plan.Target]}
	if plan.Target == "" {
		target = nil // an action on nobody in particular, like forcing a door
	}

	riders, err := s.st.ActiveRiders(ctx, campaignID)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeStorage, err)
	}

	res := rules.Resolve(rules.Request{
		Kind: "check", Seed: c.Seed, Turn: c.TurnCounter,
		Actor:        rules.Participant{ID: pc.ID, Tags: actorTags},
		Target:       target,
		ActorSlugs:   plan.ActorTags,
		TargetSlugs:  plan.TargetTags,
		Rules:        riders,
		Consequences: plan.Consequences(),
	})

	if err := s.st.ApplyEffects(ctx, campaignID, res.Effects); err != nil {
		return "", apperr.Wrap(apperr.CodeStorage, err)
	}
	return rules.Readout(res), nil
}

// vocabulary is the campaign's slugs plus the built-in catalog, deduplicated.
// Passed to the agent so it reuses an existing slug rather than coining a synonym.
func (s *SessionService) vocabulary(ctx context.Context, campaignID string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, slug := range rules.CatalogSlugs() {
		if !seen[slug] {
			seen[slug] = true
			out = append(out, slug)
		}
	}
	used, err := s.st.TagVocabulary(ctx, campaignID)
	if err != nil {
		return out // the catalog alone is still useful
	}
	for _, slug := range used {
		if !seen[slug] {
			seen[slug] = true
			out = append(out, slug)
		}
	}
	sort.Strings(out)
	return out
}

// findByName resolves the router's target to a character, matching case-insensitively
// because the model echoes the name as it appeared in the player's sentence.
func findByName(npcs []store.Character, name string) (store.Character, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return store.Character{}, false
	}
	for _, n := range npcs {
		if strings.EqualFold(strings.TrimSpace(n.Name), name) {
			return n, true
		}
	}
	return store.Character{}, false
}

// npcInput assembles what one NPC needs to speak: their digest, the world, and the exchange
// so far.
//
// The digest is built fresh each time rather than cached, so an NPC reflects everything that
// has happened up to this instant — including a tag applied earlier in the same scene.
func (s *SessionService) npcInput(
	ctx context.Context, campaignID string, c store.Campaign, pc, npc store.Character,
	narratorIn agents.NarratorInput, input string,
) (agents.NPCInput, error) {
	state, err := s.st.NPCState(ctx, npc.ID)
	if err != nil {
		return agents.NPCInput{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	tags, err := s.st.ActiveTags(ctx, campaignID, npc.ID)
	if err != nil {
		return agents.NPCInput{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	factions, err := s.st.FactionsOf(ctx, campaignID, npc.ID)
	if err != nil {
		return agents.NPCInput{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// Membership is the leverage: a faction's code and the player's standing with it reach
	// the member here, so authoring the faction once shapes everyone in it.
	mf := make([]memory.Faction, 0, len(factions))
	for _, f := range factions {
		tenets := make([]string, 0, len(f.Tenets))
		for _, t := range f.Tenets {
			tenets = append(tenets, t.Text)
		}
		mf = append(mf, memory.Faction{
			Name: f.Name, Tenets: tenets,
			Standing: f.Standing, StandingReason: f.StandingReason,
		})
	}

	digest, err := memory.Build(memory.DigestInput{
		Name:              npc.Name,
		PlayerName:        pc.Name,
		Persona:           npc.Persona,
		Voice:             npc.Voice,
		LongTermGoal:      state.LongTermGoal,
		ShortTermGoal:     state.ShortTermGoal,
		GoalStatus:        state.GoalStatus,
		NextStep:          state.NextStep,
		Disposition:       state.Disposition,
		DispositionReason: state.DispositionReason,
		Tags:              tags,
		Factions:          mf,
		CurrentTurn:       c.TurnCounter,
	}, memory.DefaultBudget, nil)
	if err != nil {
		return agents.NPCInput{}, apperr.Wrap(apperr.CodeInternal, err)
	}

	return agents.NPCInput{
		NarrativeLang: c.NarrativeLang,
		Canon:         narratorIn.Canon,
		Digest:        digest.Text,
		PlayerName:    pc.Name,
		History:       narratorIn.History,
		PlayerInput:   input,
	}, nil
}
