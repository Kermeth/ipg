package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/canon"
	"ipg/internal/kobold"
	"ipg/internal/memory"
	"ipg/internal/rules"
	"ipg/internal/session"
	"ipg/internal/store"
)

// HistoryTurns is how much verbatim transcript enters a prompt, counted in ROWS.
//
// It was 12 for thirteen milestones on the reasoning that the window is 8–16k and canon plus
// tags already claim part of it. True, and never checked against anything: nothing in this app
// measures a prompt, so the number was a guess that then had to stand in for a measurement.
//
// MEASURED against a real campaign's turns and the loaded model's own tokeniser. A turn is
// **58 tokens** on average — p50 62, p90 93, longest 112 — so the whole 12-row window was
// spending about 700 of them. Everything ELSE in the Narrator's prompt, with canon at its full
// CanonBudget, the story pyramid full, four pressures, a card, a place, gear and objectives,
// measures **2722**; the NPC's, with a 700-token digest, **2190**. Against the 12288 the
// reference server reports, and after the 320-token reply cap, that leaves roughly **9200
// tokens of headroom** the transcript was not using. A row count of 12 is not a small window,
// it is a rounding error — and one row is not one beat, so a narrated turn somebody answered
// costs three of them and the player saw four or five exchanges' worth reach the model.
//
// **40 is chosen against the SCENE, which is the unit this window is scoped to.** A scene in
// that campaign ran to 25 turns and one in three was already longer than the old window, so
// the thing the player is looking at was being clipped in the middle rather than at some far
// horizon — and a scene is not summarised until it ENDS, so what fell off the end was not
// summarised, it was gone. 40 rows covers a whole scene of that length with room over.
//
// The cost is bounded by the worst case rather than the mean: 40 p90 turns is ~3700 tokens, so
// a fat Narrator prompt lands near 6800 all in. That fits **8192** with room to spare, which is
// the real safety argument — this is a compile-time constant and the server it meets may not
// be the one it was measured against. See the note in CLAUDE.md's Known and unfixed: nothing
// here reads Info.MaxContext, and until something does, this number has to be safe on the
// smallest context anyone plausibly runs rather than merely on the measured one.
//
// A second effect, deliberate: presentAmong scans this same slice, so "who is in the room" now
// means whoever this SCENE has been about rather than whoever the last 12 rows held — which is
// what its doc always claimed. It walks newest-first and stops at its limit, so the extra reach
// fills the remaining slots with people the scene really did involve rather than displacing
// anyone recent.
//
// Anything older than the scene is still the chronicler's job to summarise, not the prompt's
// to carry.
const HistoryTurns = 40

// Events emitted to the frontend during a turn.
const (
	EventNarrationDelta = "narration.delta"
	EventTurnState      = "turn.state"
	EventTurnStage      = "turn.stage"
	EventRoll           = "turn.roll"
	EventSpeaker        = "turn.speaker"
	EventChronicle      = "scene.chronicled"
)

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
	StageOpening   = "opening"
)

// PlayView is the play screen's state.
type PlayView struct {
	Campaign store.Campaign  `json:"campaign"`
	Turns    []store.Turn    `json:"turns"`
	State    string          `json:"state"`
	Scene    store.Scene     `json:"scene"`
	Status   ConnectionState `json:"status"`
	// Cast is the player character and every NPC, names and ids only.
	//
	// A turn records its speaker as a NAME (see store.Turn.Speaker), because the transcript
	// outlives the session. To draw that speaker's face the screen needs a name-to-id map,
	// and this is it. It is also what the player picks from when aiming a line at someone.
	Cast []CastEntry `json:"cast"`
	// Place is where this scene is, the zero value when it is nowhere named — which is every
	// campaign before migration 012 and any that never uses places.
	//
	// The assembled entry rather than the bare row, and the same one the places screen renders:
	// a place's conditions are a rider on every roll made here (rules.PlaceRiders, id
	// place:<slug>), so a rail that named the room and not what is true of it was hiding the
	// one half of it the dice actually read.
	Place PlaceEntry `json:"place"`
	// KnownPlaces is everywhere the campaign has, for the "go to" control.
	//
	// Everywhere, not just what links out from here: a missing link means "reachable, tell me
	// how", so filtering by link would turn a note about the journey into a wall.
	KnownPlaces []store.Place `json:"knownPlaces"`
	// Review is what agents have left for the player to rule on.
	Review ReviewCounts `json:"review"`
	// Coming is what is on its way, nearest first — the play screen's read-only view of the
	// clocks the World tab authors.
	//
	// Situation rather than authoring, so it belongs beside where the player is and what is
	// true of the room. There is no control on the rail: winding is authoring, and a button
	// here would be the player turning their own screw next to prose that has not earned it.
	Coming []ThreatBadge `json:"coming"`
	// Paces is the pace vocabulary, in the order a picker should offer it.
	//
	// From Go so the screen keeps no copy of it — ObjectiveView.Statuses' reason. A second
	// list in a Svelte file is a list that disagrees with agents.ValidPaces the first time
	// either of them moves, and the one that would be wrong is the one the player clicks.
	Paces []string `json:"paces"`
}

// ThreatBadge is one clock as the rail draws it.
//
// A trimmed struct rather than the store row, CastEntry's rule: this travels on every turn, and
// a rail carrying a threat's detail and its audit trail would be shipping an authoring panel
// down a wire that only needs a name and a distance.
//
// It carries both the WORD and the count, which is deliberate and is the one place they appear
// together. Every prompt gets the word alone, for the reason dispositions are words — "almost
// here" drives prose and "4 of 6" invites arithmetic on a story. A player reading their own
// engine is a different audience, and is what Roll.svelte exists for.
type ThreatBadge struct {
	Name         string `json:"name"`
	NearnessWord string `json:"nearnessWord"`
	Filled       int    `json:"filled"`
	Segments     int    `json:"segments"`
	// Arrived marks the one that has landed and is waiting on an opening to say so.
	Arrived bool `json:"arrived"`
}

// ReviewCounts is what the scene-end passes left behind, waiting on the player.
//
// Everything the chronicler and the plot checker propose has always landed in a tab the player
// was not looking at — the review lives in the journal, the continuity notes in the world — so
// a scene could suggest three places and a finished quest and look, from the play screen,
// exactly like a scene that suggested nothing.
//
// Counts rather than payloads, and carried on PlayView rather than fetched: this screen already
// refreshes on precisely the schedule the numbers change on — after every turn, and at scene
// end, where EndScene returns a PlayView of its own — so a badge that rides along costs no round
// trip and cannot go stale against the transcript beside it. The detail is fetched only when the
// player opens the panel, which is the one time it is wanted.
type ReviewCounts struct {
	// Proposals are the places, items and quest closes the chronicler suggested. Rulable in
	// one click, which is why the play screen offers the whole panel rather than a pointer.
	Proposals int `json:"proposals"`
	// Contradictions are what the plot checker flagged against authored canon.
	//
	// Counted here and reviewed in the World tab, deliberately: a contradiction cites a rule
	// id and is meaningless without the rule, so a dismiss button with that rule off screen
	// would be a control whose only use is clearing a warning unread. Nothing is rewritten or
	// blocked on their say-so either way.
	Contradictions int `json:"contradictions"`
}

// CastEntry identifies one character to the play screen. Never their portrait: that is
// fetched once per character and cached, whereas this travels on every turn.
//
// It also carries the mechanical state the rail shows, which is small enough to travel: a
// disposition is an int and a tag is three short strings. The alternative was a second call
// from the play screen for state it needs on exactly the same schedule as this one.
type CastEntry struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Kind            string `json:"kind"`
	HasPortrait     bool   `json:"hasPortrait"`
	PortraitVersion int    `json:"portraitVersion"`

	// Present marks someone this scene has been about: they spoke in it, or it named them.
	//
	// An approximation, and the same one the Narrator's pressures use — there is no presence
	// model in the schema, store.NPCs is the entire cast, and inventing a second rule here
	// would mean the rail and the prompt disagreeing about who is in the room.
	Present bool `json:"present"`
	// SentOut marks somebody the PLAYER has taken out of this scene, which is a different
	// statement from `Present` being false and the rail needs both.
	//
	// Not present is the ordinary state of most of the cast: they are elsewhere, this scene
	// has not been about them, and there is nothing to undo. Sent out is a correction
	// somebody made on purpose, so it is the one case that has to offer a way back — and
	// without a flag saying which is which, the only way to draw that button would be to draw
	// it against everyone the campaign has ever held.
	SentOut bool `json:"sentOut"`
	// Disposition is how they feel about the player, -3..3, rendered as words by the UI.
	// Always zero for the player character, who has no opinion of themselves to track.
	Disposition int `json:"disposition"`
	// Tags are everything currently on them, traits and conditions together. The screen
	// splits them by Scope exactly as the character sheet does; the split is a presentation
	// decision and belongs where the labels are.
	Tags []rules.Tag `json:"tags"`

	// ShortTermGoal, NextStep and DispositionReason are what this character is pressing with.
	//
	// Deliberately the same three fields memory.Pressures hands the Narrator, for the reason
	// Present is the same approximation the pressures use: the rail exists to show the
	// mechanical half of the game in the place it is happening, and a rail that disagreed with
	// the prompt about what the world wants from the player would be worse than no rail. They
	// cost nothing to carry — castOf already reads store.NPCState for the disposition and threw
	// the rest of the row away.
	ShortTermGoal     string `json:"shortTermGoal"`
	NextStep          string `json:"nextStep"`
	DispositionReason string `json:"dispositionReason"`
}

// SceneReport is what ending a scene actually did.
//
// Recorded and ErrorCode both exist because the chronicle pass is best-effort: the scene
// closes either way, and the player is entitled to know which happened. Reporting nothing at
// all is what made this look broken — a 12-second silence followed by an unchanged screen.
type SceneReport struct {
	View PlayView `json:"view"`
	// Recorded lists what the chronicler wrote, in the order it landed.
	Recorded []string `json:"recorded"`
	// ErrorCode is set when the pass failed or was skipped; the scene still closed.
	ErrorCode string `json:"errorCode"`
	// Forgotten names the walk-ons the story did not keep.
	//
	// Reported rather than done quietly: characters vanishing from the cast without a word
	// is precisely the kind of unexplained change that makes a game feel broken, even when
	// it is the correct thing to have happened.
	Forgotten []string `json:"forgotten"`
	// OpenErrorCode is set when the next scene could not be opened with a beat of narration.
	//
	// Separate from ErrorCode because they are separate failures with separate consequences:
	// the first means the scene that ended was not remembered, this one means the scene that
	// began has no opening and the player is looking at an empty transcript.
	OpenErrorCode string `json:"openErrorCode"`
}

// SceneRecord is one entry in the campaign's journal: a scene, what it was called, and what
// was written down about it.
type SceneRecord struct {
	Scene store.Scene `json:"scene"`
	// Facts are what the scene made permanently true, most salient first.
	Facts []string `json:"facts"`
	// Turns is how long the scene ran, so a two-line scene reads differently from an hour.
	Turns int `json:"turns"`
	// Current marks the scene still being played.
	Current bool `json:"current"`
}

// ConnectionState is a trimmed connection report for the play screen, so it can explain
// itself when no model is reachable instead of failing on submit.
type ConnectionState struct {
	Connected bool   `json:"connected"`
	Model     string `json:"model"`
	ErrorCode string `json:"errorCode"`
}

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

// View loads the play screen: the transcript, the current scene, and whether a model is
// reachable.
func (s *SessionService) View(ctx context.Context, campaignID string) (PlayView, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return PlayView{}, codedStorageErr(err)
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return PlayView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	// This scene only. The transcript is what the player is playing in, and a scene that has
	// ended should visibly end; everything before it is in the journal and, for the model, in
	// the scene summaries.
	turns, err := s.st.SceneTurns(ctx, campaignID, scene.ID, 200)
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

	// Best-effort, like the cast: a campaign with no places, or a storage hiccup reading
	// them, costs the travel control and must never cost the transcript.
	place, _, _ := s.st.ScenePlace(ctx, campaignID, scene.ID)
	known, err := s.st.Places(ctx, campaignID)
	if err != nil {
		known = []store.Place{}
	}
	// The names map is built from the campaign's places, which are already loaded for the
	// travel control, so resolving the parent and every way out costs no further query.
	names := make(map[string]string, len(known))
	for _, pl := range known {
		names[pl.ID] = pl.Name
	}
	return PlayView{
		Campaign: c, Turns: turns, Scene: scene,
		State: string(s.queueFor(campaignID).State()), Status: status,
		Cast:  s.castOf(ctx, campaignID, scene.ID, turns),
		Place: placeEntry(ctx, s.st, campaignID, place, names), KnownPlaces: known,
		Review: s.reviewCounts(ctx, campaignID), Paces: agents.ValidPaces(),
		Coming: s.comingThreats(ctx, campaignID),
	}, nil
}

// comingThreats is what the rail shows about what is on its way.
//
// Best-effort like the cast and the place: a read that fails costs a block on the rail and must
// never cost the transcript. Capped at RailLimit for the cast list's reason — the rail is a
// column, and a campaign with a dozen slow-burning threats would push everything else off it.
//
// Settled threats are left out. A threat that was averted or abandoned is not coming, and one
// that ARRIVED and has been announced is now simply what happened — it belongs in the transcript
// the player just read, not in a list of things approaching. The one exception is an arrival
// waiting on an opening, which is why Arrived is on the badge at all.
func (s *SessionService) comingThreats(ctx context.Context, campaignID string) []ThreatBadge {
	all, err := s.st.Threats(ctx, campaignID)
	if err != nil {
		return nil
	}
	out := make([]ThreatBadge, 0, len(all))
	for _, t := range all {
		if len(out) >= RailLimit {
			break
		}
		waiting := t.Arrived() && t.AnnouncedTurn == nil
		if !t.Looming() && !waiting {
			continue
		}
		out = append(out, ThreatBadge{
			Name: t.Name, NearnessWord: agents.NearnessWord(t.Filled, t.Segments),
			Filled: t.Filled, Segments: t.Segments, Arrived: t.Arrived(),
		})
	}
	return out
}

// reviewCounts says how much is waiting on the player.
//
// Best-effort, like the cast and the place: a count that fails to load costs a badge, and a
// badge is never worth the transcript. Both reads are over a handful of rows — a campaign's
// pending set is small by construction, since ruling on one is a click.
func (s *SessionService) reviewCounts(ctx context.Context, campaignID string) ReviewCounts {
	var out ReviewCounts
	if pending, err := s.st.PendingProposals(ctx, campaignID); err == nil {
		out.Proposals = len(pending)
	}
	if open, err := s.st.OpenContradictions(ctx, campaignID); err == nil {
		out.Contradictions = len(open)
	}
	return out
}

// RailLimit is how many present characters the state rail will name.
//
// Larger than MaxPressures, which is a prompt budget: four is what fits before the format
// directives at the end of the Narrator's prompt stop being weighted, and a screen has no
// such constraint. The two answers to "who is here" come from the same scan for the same
// reason, but a rail that hid the fifth person in the room would be lying about the cast
// rather than economising on tokens.
const RailLimit = 8

// castOf lists the player character and the NPCs for the play screen.
//
// Best-effort: a cast that fails to load costs faces and the ability to address someone by
// clicking them, which must never be enough to stop the transcript rendering.
func (s *SessionService) castOf(
	ctx context.Context, campaignID, sceneID string, turns []store.Turn,
) []CastEntry {
	// Two queries for the whole campaign rather than two per character: the rail wants
	// everyone, and the cast is small enough that the grouping costs less than the round
	// trips would. Effective, not just written — a sword on the sheet and no `armed` beside
	// it would be a rail that disagrees with the dice.
	byOwner, err := s.st.AllEffectiveTags(ctx, campaignID)
	if err != nil {
		byOwner = map[string][]rules.Tag{}
	}
	here := map[string]bool{}
	for _, npc := range s.presentIn(ctx, campaignID, sceneID, turns, RailLimit) {
		here[npc.ID] = true
	}
	// Who the player has sent out, so the rail can offer them a way back. Kept separate from
	// `here`: they are not present, and the two must not be one tri-state that a caller can
	// read the wrong way round.
	sentOut, _ := s.st.AbsentIn(ctx, sceneID)

	out := []CastEntry{}
	if pc, err := s.st.PlayerCharacter(ctx, campaignID); err == nil {
		entry := entryFor(pc)
		entry.Tags = byOwner[pc.ID]
		// The player is in every scene they are playing, by definition, and no scan of the
		// transcript is going to establish that: they are named in the prose as "you".
		entry.Present = true
		out = append(out, entry)
	}
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return out
	}
	for _, npc := range npcs {
		entry := entryFor(npc)
		entry.Tags = byOwner[npc.ID]
		entry.Present = here[npc.ID]
		entry.SentOut = sentOut[npc.ID]
		if state, err := s.st.NPCState(ctx, npc.ID); err == nil {
			entry.Disposition = state.Disposition
			entry.DispositionReason = state.DispositionReason
			entry.ShortTermGoal = state.ShortTermGoal
			entry.NextStep = state.NextStep
		}
		out = append(out, entry)
	}
	return out
}

func entryFor(ch store.Character) CastEntry {
	return CastEntry{
		ID: ch.ID, Name: ch.Name, Kind: ch.Kind,
		HasPortrait: ch.HasPortrait, PortraitVersion: ch.PortraitVersion,
	}
}

// Submit runs one turn: record the player's input, stream the Narrator's reply, record it.
//
// Narration streams over EventNarrationDelta rather than being returned, so the first words
// reach the screen while the rest is still generating — on local hardware that is the
// difference between a responsive game and a progress bar.
//
// addressee names a character the player is deliberately speaking to, and is empty when they
// are not. It overrides routing entirely rather than nudging it: the player pointing at
// someone is a fact, not a hint, and a classifier is not entitled to overrule it.
func (s *SessionService) Submit(ctx context.Context, campaignID, input, addressee string) (store.Turn, error) {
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
		tc, err := s.buildInput(runCtx, campaignID, input)
		if err != nil {
			return err
		}
		in, scene, c, pc := tc.In, tc.Scene, tc.Campaign, tc.PC

		// The player's turn is recorded before generation, so an aborted or failed
		// narration still leaves what they said in the transcript.
		if _, err := s.st.AppendTurn(runCtx, store.TurnDraft{
			CampaignID: campaignID, SceneID: scene.ID,
			Role: store.RolePlayer, Content: input,
		}); err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}

		// Route first so only the agents that are needed run. A sequential server makes
		// every avoidable call seconds of dead time.
		s.stage(campaignID, StageRouting)
		npcs, _ := s.st.NPCs(runCtx, campaignID)
		// The router is told who is in the room, not who the campaign has ever held. Its
		// prompt calls this list "Characters present" and answers npc_talk against it, so the
		// whole cast in there means every name the player has ever met is somebody they can
		// be routed into talking to — including the one they just mentioned in the past tense.
		present := presentAmong(npcs, tc.Turns, tc.Absent, RailLimit)
		names := make([]string, 0, len(present))
		for _, n := range present {
			names = append(names, n.Name)
		}

		var decision agents.Decision
		switch named, known := findByName(npcs, addressee); {
		case known:
			// Skipping the router is not only about honouring the choice: it also removes
			// the routing call from the turn, which is about a second on local hardware.
			decision = agents.Decision{Kind: agents.KindNPCTalk, Target: named.Name}
		case agents.ProposedName(addressee) != "":
			// The player addressed someone the cast has never held — the innkeeper the
			// Narrator mentioned two lines ago. Pointing at a person is the most deliberate
			// signal there is, so they are brought into being rather than second-guessed.
			decision = agents.Decision{Kind: agents.KindNPCTalk, NewTarget: agents.ProposedName(addressee)}
		default:
			decision, _ = agents.NewRouter(client).Route(runCtx, input, names)
			// The router answers from the list it was given, but the player's line is in
			// front of it too, and a small model reaches for a name it can see there. A
			// character the cast holds who is not in this scene cannot answer and cannot be
			// swung at, so the reported case — mentioning the guard a map was stolen from,
			// and being handed dice against him — comes back here as ordinary narration.
			//
			// Narrate rather than "the same decision minus its target": that is the router's
			// own documented fallback, and it is safe in the direction that matters, since a
			// spurious check rolls dice the player never asked for. It also spends nothing —
			// the referee call this skips is about six seconds.
			//
			// The addressee path above is deliberately NOT filtered. The player clicking a
			// face is a fact, not a guess, and the rail shows them who is present; choosing
			// somebody who is not is their call to make.
			if offstage(npcs, present, decision.Target) {
				decision = agents.Decision{Kind: agents.KindNarrate}
			}
		}

		band, rolled := rules.Miss, false
		var roll *rules.Detail
		if decision.Kind == agents.KindSkillCheck {
			s.stage(campaignID, StageChecking)
			res, err := s.resolveCheck(runCtx, campaignID, c, pc, tc.Place, tc.Turns, tc.Absent, input)
			if err != nil {
				// A failed check must not sink the turn: fall through and narrate, so the
				// player gets prose rather than an error for an ordinary action.
				s.emitRoll(nil)
			} else {
				in.Outcome, in.Aftermath = res.Readout, res.Aftermath
				// The band travels beside the readout rather than inside it. As one token at
				// the end of the arithmetic it was measurably not read: a MISS came back as a
				// landed hit four times in five.
				in.Band = res.Band.String()
				if res.Detail != nil {
					in.Actor, in.Target = res.Detail.Actor, res.Detail.Target
				}
				band, rolled, roll = res.Band, true, res.Detail
				s.emitRoll(roll)
			}
		}

		// Decide who answers. If the router named an NPC we can actually load, they speak;
		// otherwise the Narrator does, rather than inventing a character to reply.
		speakerRole := store.RoleNarrator
		speakerName := ""
		var npcIn *agents.NPCInput
		if decision.Kind == agents.KindNPCTalk {
			// Someone the story introduced and the player then spoke to. They have to exist
			// before they can answer, and answering is what makes them worth existing.
			//
			// Someone the cast holds who is not in this scene is neither: they are elsewhere,
			// and walkOn would hand their row straight back. See offstage.
			if _, known := findByName(npcs, decision.Target); !known && decision.NewTarget != "" &&
				!offstage(npcs, present, decision.NewTarget) {
				if created, err := s.walkOn(runCtx, campaignID, decision.NewTarget); err == nil {
					npcs = append(npcs, created)
					decision.Target = created.Name
				}
			}
			if npc, ok := findByName(npcs, decision.Target); ok {
				if built, buildErr := s.npcInput(runCtx, campaignID, c, pc, npc, in, input); buildErr == nil {
					npcIn = &built
					speakerRole = store.RoleNPC
					speakerName = npc.Name
					s.emit(EventSpeaker, npc.Name)
				}
			}
		}

		// The Director runs only when the NARRATOR answers. An NPC already knows what they
		// want from their own digest, and handing them a move would push them into narrating
		// the world, which their prompt forbids — it also keeps the extra second off dialogue
		// turns, which are the most frequent kind.
		var plan beatPlan
		if npcIn == nil {
			s.stage(campaignID, StageDirecting)
			plan = s.direct(runCtx, client, &in, tc, band, rolled, voiceSlots(tc.Turns) > 0)
		}
		// The move is stored on the turn that ENACTS it. A voiced move is made by the
		// character, so putting its slug on the narration would tell the pacing rule the world
		// pressed in a paragraph where nothing pressed at all.
		move := plan.Move
		if plan.NPCBeat != "" {
			move = ""
		}

		s.stage(campaignID, StageNarrating)
		text, err := s.generate(runCtx, campaignID, in, npcIn)
		if err != nil {
			// Keep whatever streamed before an abort: half a paragraph the player already
			// read must not vanish from the transcript.
			if text != "" {
				narration, _ = s.st.AppendTurn(runCtx, store.TurnDraft{
					CampaignID: campaignID, SceneID: scene.ID,
					Role: speakerRole, Speaker: speakerName,
					Content: text, Outcome: in.Outcome, Effects: in.Aftermath,
					Move: move, Roll: roll,
				})
			}
			return err
		}

		narration, err = s.st.AppendTurn(runCtx, store.TurnDraft{
			CampaignID: campaignID, SceneID: scene.ID,
			Role: speakerRole, Speaker: speakerName,
			Content: text, Outcome: in.Outcome, Effects: in.Aftermath,
			Move: move, Roll: roll,
		})
		if err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}

		// A hard move on a beat with no dice in it is allowed to cost something.
		//
		// Guarded on `!rolled`, and that guard is the whole design: on a check the referee has
		// already pre-committed a consequence for every band and resolveCheck has already
		// applied it, so charging again here would make one missed roll cost twice for a
		// reason nothing on screen explains. What it fixes is the other case — a scene where
		// nobody rolls, where the world presses in prose and the sheet never moves. The move
		// was chosen from a set Go computed, and PatienceLimit is what let a hard one be
		// chosen at all after three soft beats.
		//
		// After the narration rather than before it: the move's gloss is what drove the prose,
		// so the beat already describes this, and putting the tag on first would only mean the
		// aftermath block claiming the dice decided something they had no part in.
		if !rolled {
			if slug := agents.MoveCondition(move); slug != "" {
				s.applyMoveCost(runCtx, campaignID, c, pc, slug)
			}
		}

		// A beat that showed the edge of something coming turns the screw on it.
		//
		// NOT inside the `!rolled` guard above, and the difference matters. That guard exists
		// because on a check the referee has already pre-committed a cost against the player
		// and charging again would make one missed roll cost twice for a reason nothing on
		// screen explains. A clock is not a charge on the player: a partial success that
		// still let the thing outside get closer is a perfectly honest beat, and refusing it
		// would mean a scene full of dice was a scene in which nothing approached.
		if agents.MoveWinds(move) {
			s.windThreat(runCtx, campaignID, c.TurnCounter, 1, store.WoundByMove)
		}

		// The world has answered; now one of the people standing in it does, in their own
		// turn, with their own name on it and their own digest behind it.
		//
		// This is the whole point of the split. The Narrator is denied every NPC's card,
		// secrets, voice and memory on purpose, so a line it wrote for somebody was a line
		// from the one agent that could not know what they know. That line now comes from the
		// agent that does — and it costs a second generation, which is why voiceSlots budgets
		// it and why nothing here may sink the turn.
		if plan.Speaker != "" && npcIn == nil {
			// Keyed on the row landing rather than on the error: an aborted answer still
			// persists what streamed before the player stopped it, exactly as the narration
			// does, and that row is the last thing that happened.
			first := spokenLine{Name: plan.Speaker, Beat: plan.NPCBeat, Move: moveOf(plan), Happening: text}
			if spoke, _ := s.voice(runCtx, campaignID, c, pc, first, tc); spoke.ID != "" {
				narration = spoke
			}
		}

		// And whoever that character named by name answers them back, while the budget lasts.
		// This is the half that makes a room with three people in it sound like one — see
		// SessionService.answerBack, and note that it costs no model call to decide.
		if narration.Role == store.RoleNPC {
			used := 0
			if npcIn == nil {
				used = 1 // the Director's speaker was itself unprompted
			}
			narration = s.answerBack(runCtx, campaignID, c, pc, tc, narration, text, used)
		}
		// Where the beat leaves them. Last, because it is a reading of prose that is already
		// written and shown: nothing else in the turn waits on it, and the extra second lands
		// after the player has everything to read.
		//
		// Only when the NARRATOR answered. An NPC's turn is a line they say, not an account
		// of the world, and their prompt forbids narrating it — so a place name in their
		// dialogue is somewhere they mentioned by definition.
		if npcIn == nil {
			s.followPlace(runCtx, client, campaignID, pc, scene, tc.Place, input, text)
		}
		return nil
	})
	if err != nil {
		return narration, err
	}
	return narration, nil
}

// applyMoveCost puts a hard move's condition on the player.
//
// The catalog is the authority on what the slug means, exactly as it is for a referee's op:
// rules.Normalize supplies the polarity, the scope and the localized label, so the move file
// names a condition and never defines one. An unknown slug cannot reach here — loadMoves
// panics on one at startup — but it is normalized anyway, because the alternative is a tag
// with no polarity silently skewing nothing.
//
// Best-effort and deliberately silent. The beat has already been written and shown; failing
// the turn now, over a condition the player has just read about in prose, would be the worst
// possible moment to raise an error.
// windThreat turns the screw on the nearest thing coming, and reports whether it arrived.
//
// Best-effort and silent: every caller is bookkeeping on a path whose prose the player has
// already read, and a threat that failed to advance is one segment behind rather than a broken
// turn. The audit trail is threat_log, written inside store.WindThreat, which is where a wind
// that went wrong is diagnosed from — not from an error the player could do nothing with.
//
// The NEAREST one, chosen in the store. Nothing in a beat says which threat it was about, and
// asking a model would be a second call on the commonest turn in the game; winding all of them
// would leave four things three-quarters ready forever and none of them landing, which is the
// reported complaint with more bookkeeping behind it. See store.NearestThreat.
func (s *SessionService) windThreat(
	ctx context.Context, campaignID string, at, by int, source string,
) (store.Threat, bool) {
	t, ok, err := s.st.NearestThreat(ctx, campaignID)
	if err != nil || !ok {
		return store.Threat{}, false
	}
	wound, err := s.st.WindThreat(ctx, campaignID, t.ID, by, at, source)
	if err != nil {
		return store.Threat{}, false
	}
	return wound, wound.Arrived()
}

func (s *SessionService) applyMoveCost(
	ctx context.Context, campaignID string, c store.Campaign, pc store.Character, slug string,
) {
	tag := rules.Normalize(rules.Tag{Slug: slug, OwnerID: pc.ID}, c.NarrativeLang)
	tag.CreatedTurn = c.TurnCounter
	if !tag.Valid() {
		return
	}
	// Adding one already active is a no-op in the store, so a run of hard beats cannot stack
	// the same condition — the same rule ApplyEffects relies on.
	_, _ = s.st.AddTag(ctx, campaignID, tag)
}

// MaxDestinations is how many places one beat may be asked about.
//
// A prompt budget, like MaxPressures: four names and the paragraph itself is a short question,
// and a beat that names five places is one where the wrong answer is likeliest anyway. The
// scan takes them in the campaign's own order rather than ranking them, because there is no
// honest ranking — a place mentioned once at the end is exactly as likely to be where they
// ended up as one mentioned three times in the middle.
const MaxDestinations = 4

// followPlace moves the scene when the beat that was just written moved the player.
//
// Two gates, and the first is free. placesNamedIn is a Go scan of the finished prose, so the
// model is asked nothing at all on the great majority of beats — the ones that name nowhere
// but where the player already is. Only when another place is named does the wayfinder run,
// and only to answer the question the scan cannot: whether it was gone to or merely mentioned.
//
// Best-effort and deliberately silent, like applyMoveCost above it. The beat has been written,
// streamed and stored; failing the turn now, over the question of which room it happened in,
// would be the worst possible moment to raise an error.
//
// No system turn is written, unlike PlaceService.Travel. Travel writes one because a click
// leaves no trace in the transcript and the Narrator would otherwise never learn of it; here
// the paragraph the player just read IS the record, and a bare "The Cellar." underneath it
// says the same thing again in a worse voice.
//
// A place the story has invented but the map has never held is not reachable from here, on
// purpose: the chronicler already proposes places at scene end, and they land in the review as
// ephemeral rows a player accepts. Creating one mid-turn would put a room nobody has agreed to
// under every roll made in it.
func (s *SessionService) followPlace(
	ctx context.Context, client *kobold.Client, campaignID string,
	pc store.Character, scene store.Scene, here store.Place, said, beat string,
) {
	places, err := s.st.Places(ctx, campaignID)
	if err != nil || len(places) == 0 {
		return
	}
	// Both texts, because either one naming a place is reason enough to ask. The player's line
	// is the half that survives a Narrator writing "the basement" for the Salt Cellar, and it
	// is free: it is already in hand, and it does not decide anything by itself.
	named := placesNamedIn(said+"\n"+beat, places, here.ID, MaxDestinations)
	if len(named) == 0 {
		return
	}

	candidates := make([]agents.Destination, 0, len(named))
	for i := range named {
		candidates = append(candidates, agents.Destination{
			Handle: fmt.Sprintf("p%d", i+1), Name: named[i].Name,
			Description: firstWords(named[i].Description, MaxPlaceWords),
		})
	}

	s.stage(campaignID, StageMoving)
	handle, err := agents.NewWayfinder(client).Where(ctx, agents.WayfinderInput{
		CharacterName: pc.Name, Here: here.Name, Candidates: candidates,
		Said: said, Beat: beat,
	})
	if err != nil || handle == "" {
		return
	}
	for i, c := range candidates {
		if c.Handle != handle {
			continue
		}
		// The scene is repointed and nothing else. A scene is not ended by walking out of a
		// room: EndScene chronicles, expires, prunes and opens the next one, which is a
		// transition the player asks for.
		_ = s.st.SetScenePlace(ctx, campaignID, scene.ID, named[i].ID)
		return
	}
}

// MinPlaceWord is how long a single word of a place's name must be to stand in for the whole
// of it.
//
// Five, and the number is doing real work at both ends. Prose does not repeat proper nouns:
// asked to go down into the Salt Cellar, a real Narrator wrote a beat about "the weeping stone
// walls of the cellar" and never used the name again, so a scan matching only whole names
// found nothing and the scene stayed in the taproom — the exact defect this whole path exists
// to fix, reintroduced by the gate in front of it. Four would admit `keep`, `gate`, `road`,
// `hall` and `well`, which are ordinary English words before they are places, and a campaign
// with a keep in it would pay a call on every beat that told somebody to keep quiet.
const MinPlaceWord = 5

// MaxPlaceWords is how much of a place's description the wayfinder is shown.
//
// A place's description is authored prose with no limit on it, and this prompt is otherwise a
// paragraph and a short list. The first line of a description is what says what the room IS,
// which is the whole of what this agent needs it for.
const MaxPlaceWords = 25

// firstWords trims to at most n words, without cutting a word in half.
func firstWords(text string, n int) string {
	words := strings.Fields(text)
	if len(words) <= n {
		return strings.Join(words, " ")
	}
	return strings.Join(words[:n], " ") + "…"
}

// placesNamedIn returns the places the beat names, minus the one it is already set in.
//
// agents.Mentions is what decides, which is the same function and the same boundary rule that
// decides who is in the room: a match has to be a whole word, so "the Deep Cellar" does not
// match "Cellar Nook", and articles and case are ignored, so prose that says "the drowned
// crow" finds a place recorded as "The Drowned Crow".
//
// Two passes, whole names before single words, because the cap is a prompt budget and a place
// the beat actually named is better evidence than one it half named.
//
// The gate is deliberately loose. A false positive costs one ~0.84s call whose answer is
// "still here" — measured 0 wrong in 20 on beats that only mention a place — while a false
// negative costs the entire feature on that beat, silently. This scan decides whether asking
// is worth a second; it decides nothing about the world.
func placesNamedIn(beat string, places []store.Place, hereID string, limit int) []store.Place {
	out := make([]store.Place, 0, limit)
	seen := map[string]bool{}
	add := func(pl store.Place) {
		if len(out) >= limit || seen[pl.ID] {
			return
		}
		seen[pl.ID] = true
		out = append(out, pl)
	}

	eligible := make([]store.Place, 0, len(places))
	for _, pl := range places {
		if pl.ID != hereID && pl.Name != "" {
			eligible = append(eligible, pl)
		}
	}
	for _, pl := range eligible {
		if agents.Mentions(beat, pl.Name) {
			add(pl)
		}
	}
	for _, pl := range eligible {
		for _, word := range strings.Fields(pl.Name) {
			if len([]rune(word)) >= MinPlaceWord && agents.Mentions(beat, word) {
				add(pl)
				break
			}
		}
	}
	return out
}

// generate streams one reply and returns it, without persisting anything.
//
// Kept separate from storing the turn because the two callers want different things on
// failure: a submitted turn keeps a partial reply, while a retry must leave the reply it was
// going to replace exactly where it is. Deleting first and generating afterwards would mean
// an unreachable model destroyed the text the player asked to improve.
//
// Returns whatever streamed before an error alongside that error, so the caller can decide.
func (s *SessionService) generate(
	ctx context.Context, campaignID string, in agents.NarratorInput, npcIn *agents.NPCInput,
) (string, error) {
	client := s.settings.koboldClient()
	if client == nil {
		return "", apperr.New(apperr.CodeNoModel, "no KoboldCpp endpoint configured")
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

	var err error
	if npcIn != nil {
		err = agents.NewNPC(client).Speak(ctx, *npcIn, onChunk)
	} else {
		err = agents.NewNarrator(client).Narrate(ctx, in, onChunk)
	}

	text := strings.TrimSpace(sb.String())
	if err != nil {
		return text, err
	}
	if text == "" {
		return "", apperr.New(apperr.CodeKoboldBadResponse, "the model returned nothing")
	}
	return text, nil
}

// Retry writes the last reply again, with the same dice.
//
// The outcome is reused verbatim from the stored turn rather than resolved afresh. That is
// not only so the numbers match: resolveCheck APPLIES its consequences as it runs, so a
// second pass would wound the same target twice. Nothing here rolls, and nothing here
// re-runs a check.
func (s *SessionService) Retry(ctx context.Context, campaignID string) (store.Turn, error) {
	if client := s.settings.koboldClient(); client == nil {
		return store.Turn{}, apperr.New(apperr.CodeNoModel, "no KoboldCpp endpoint configured")
	}

	var reply store.Turn
	err := s.queueFor(campaignID).Run(ctx, func(runCtx context.Context) error {
		// Scene-scoped, like everything else the player reads. Campaign-wide, a retry taken
		// as the first thing in a new scene reached back across the boundary and offered to
		// rewrite the last scene's closing line — a turn the transcript on screen does not
		// even show.
		scene, err := s.st.CurrentScene(runCtx, campaignID)
		if err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}
		// Four rather than two. One player input is no longer one reply: a narrated beat that
		// somebody answered is a narration turn and a character's turn, and reading back
		// exactly two rows would find the answer sitting behind the narration rather than
		// behind the player, and refuse to retry anything at all.
		recent, err := s.st.SceneTurns(runCtx, campaignID, scene.ID, 4)
		if err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}
		beat, ok := lastBeat(recent)
		if !ok {
			return apperr.New(apperr.CodeNothingToRetry, "the last turn is not a reply")
		}
		prev, last, happening := recent[beat.PlayerAt], beat.Reply, beat.Happening

		tc, err := s.buildInput(runCtx, campaignID, prev.Content)
		if err != nil {
			return err
		}
		in, c, pc := tc.In, tc.Campaign, tc.PC
		// The transcript still holds the whole beat, and buildInput read it into the history.
		// Everything from the player's line onward is either being replaced or is passed
		// separately, so none of it belongs in the history the model sees — the narration a
		// retried answer is answering into reaches it as Happening instead, where it is
		// something to react to rather than another turn to continue.
		if n, rows := len(in.History), len(recent)-beat.PlayerAt; n >= rows {
			in.History = in.History[:n-rows]
		}
		in.Outcome = last.Outcome
		// And the band with it, out of the stored Detail rather than parsed back out of the
		// readout — Detail.Band is already the name, stored for exactly this kind of reader.
		// A turn recorded before migration 010 has no Detail, and degrades to what every beat
		// got before OutcomeBlock existed: the arithmetic on its own.
		if last.Roll != nil {
			in.Band, in.Actor, in.Target = last.Roll.Band, last.Roll.Actor, last.Roll.Target
		}
		// Reused verbatim beside the readout, and for the same reason the readout is: nothing
		// is re-resolved, so the consequences are not re-derived either. Without this a retried
		// beat would be handed the arithmetic and not the wound, and would omit it exactly as
		// the beat it is replacing did — which is the bug, surviving the fix.
		in.Aftermath = last.Effects
		s.emitRoll(last.Roll)
		// The beat is reused verbatim for the same reason the dice are: re-picking the move
		// would make this a different beat rather than a better telling of the same one. The
		// move's target is not stored and is not recovered — it is already in the prose being
		// rewritten, and the Narrator is reading that prose as history.
		//
		// It goes to whoever it went to the first time. A move stored on a character's row was
		// a move only a character could make (see agents.Move.Voiced), and handing it to the
		// Narrator on the way past would ask it for the one thing it is forbidden to write.
		if last.Role != store.RoleNPC {
			in.Move = agents.MoveGloss(last.Move, c.NarrativeLang)
		}

		speakerRole, speakerName := last.Role, last.Speaker
		var npcIn *agents.NPCInput
		if last.Role == store.RoleNPC {
			npcs, _ := s.st.NPCs(runCtx, campaignID)
			if npc, ok := findByName(npcs, last.Speaker); ok {
				if built, buildErr := s.npcInput(runCtx, campaignID, c, pc, npc, in, prev.Content); buildErr == nil {
					built.Happening = happening
					built.Beat = agents.MoveGloss(last.Move, c.NarrativeLang)
					npcIn = &built
					s.emit(EventSpeaker, npc.Name)
				}
			}
			// The NPC has been deleted since they spoke. The Narrator answers rather than
			// the line being reattributed to someone who no longer exists.
			if npcIn == nil {
				speakerRole, speakerName = store.RoleNarrator, ""
			}
		}

		s.stage(campaignID, StageNarrating)
		text, err := s.generate(runCtx, campaignID, in, npcIn)
		if err != nil {
			// The original reply is untouched, so an aborted or failed retry costs nothing.
			return err
		}

		if err := s.st.DeleteTurn(runCtx, campaignID, last.ID); err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}
		reply, err = s.st.AppendTurn(runCtx, store.TurnDraft{
			CampaignID: campaignID, SceneID: scene.ID,
			Role: speakerRole, Speaker: speakerName,
			Content: text, Outcome: last.Outcome, Effects: last.Effects,
			Move: last.Move, Roll: last.Roll,
		})
		if err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}
		return nil
	})
	return reply, err
}

// retryBeat is what a retry needs out of the transcript: the row to rewrite, the player's line
// behind it, and — for a character's line — the narration they were answering into.
type retryBeat struct {
	// Reply is the last row in the scene, and the only one a retry ever replaces.
	Reply store.Turn
	// PlayerAt indexes the line that prompted the beat, which is not always the row before.
	PlayerAt int
	// Happening is the narration standing between the two, empty when there is none.
	Happening string
}

// lastBeat finds the reply to rewrite and the player line that prompted it.
//
// One player input is no longer one reply. A narrated beat that somebody answered is a
// narration row and a character's row, so the old rule — the last two turns must be a player
// line and then a reply — found the answer sitting behind the narration rather than behind the
// player, and refused to retry anything at all.
//
// Only the LAST row is ever rewritten. Retry has always meant "say that again, better", and
// re-running the whole beat would throw away a narration the player was happy with in order to
// get a different reply out of it — a control that destroys something the player did not point
// at is worse than no control, which is the same argument the edit and delete catalogs make.
//
// The narration is recovered from the transcript rather than stored anywhere, because it IS
// the transcript: the row is right there, and a copy of it could only disagree with it.
func lastBeat(recent []store.Turn) (retryBeat, bool) {
	if len(recent) < 2 {
		return retryBeat{}, false
	}
	beat := retryBeat{Reply: recent[len(recent)-1], PlayerAt: len(recent) - 1}
	if beat.Reply.Role == store.RolePlayer {
		return retryBeat{}, false
	}
	for beat.PlayerAt >= 0 && recent[beat.PlayerAt].Role != store.RolePlayer {
		beat.PlayerAt--
	}
	// The scene begins mid-beat: an opening the chronicler wrote, or a window that starts
	// after the line being answered. There is nothing to pass as the input.
	if beat.PlayerAt < 0 {
		return retryBeat{}, false
	}
	// Everything between the player's line and the reply, in order — which since a beat may
	// hold two voices is no longer only the narration. Retrying the SECOND answer used to
	// hand it the paragraph and drop the line it was answering, so the rewrite argued with
	// something nobody had said: answeredInto's defect on the way back out.
	if beat.Reply.Role == store.RoleNPC {
		for j := beat.PlayerAt + 1; j < len(recent)-1; j++ {
			beat.Happening = answeredInto(beat.Happening, recent[j])
		}
	}
	return beat, true
}

// turnContext is everything one turn needs, assembled once.
//
// A struct because the list had grown to four values plus an error, and the Director needs a
// fifth — who is actually in the scene. Five positional returns of which three are structs is
// a call nobody can read at the call site.
type turnContext struct {
	In       agents.NarratorInput
	Scene    store.Scene
	Campaign store.Campaign
	PC       store.Character
	// Present is the approximation of who is in the scene: whoever spoke in it or was named
	// by it. Carried rather than recomputed because both the pressure block and the Director
	// need the same list, and disagreeing about who is in the room would be worse than either
	// answer alone.
	Present []store.Character
	// Place is where the scene is, or the zero value when it is nowhere named. Carried
	// because resolveCheck needs its riders and the prompt needs its description, and reading
	// it twice would let a place changed mid-turn reach one and not the other.
	Place store.Place
	// Absent is who the player has taken out of this scene (store.SetAbsent), read once and
	// carried for the same reason Present and Place are: the router, the referee and the
	// pressure block must not be able to disagree about who is in the room, and re-reading
	// mid-turn is how they would.
	Absent map[string]bool
	// Turns is this scene's recent transcript as rows, the same read the history and the
	// present list are built from.
	//
	// Carried rather than re-read because voiceSlots asks a question about ROLES — who answered
	// last — and agents.Exchange has flattened them into narrator-or-player by then. Reading
	// the scene a second time inside the turn would also let the player's own line, appended
	// moments earlier, change the answer.
	Turns []store.Turn
}

// buildInput assembles everything the Narrator sees for one turn.
func (s *SessionService) buildInput(ctx context.Context, campaignID, input string) (turnContext, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return turnContext{}, codedStorageErr(err)
	}
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return turnContext{}, codedStorageErr(err)
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return turnContext{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	// Effective: what is written on them plus what their gear grants. An item's mechanical
	// arm is derived at read time and never stored, so this is the only place it exists.
	tags, err := s.st.EffectiveTags(ctx, campaignID, pc.ID)
	if err != nil {
		return turnContext{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	card, goal := s.playerCard(ctx, pc)
	// Scoped to the scene for the same reason the transcript is: a closed scene has been
	// replaced by its summary, and feeding its turns back verbatim would have the Narrator
	// answering a situation the player has already left.
	history, err := s.st.SceneTurns(ctx, campaignID, scene.ID, HistoryTurns)
	if err != nil {
		return turnContext{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// Canon is rebuilt each turn so edits in the World tab take effect immediately.
	worldRules, err := s.st.WorldRules(ctx, campaignID)
	if err != nil {
		return turnContext{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	factions, err := s.st.Factions(ctx, campaignID)
	if err != nil {
		return turnContext{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	block, err := canon.Build(entriesFor(worldRules, factions), CanonBudget, canon.Estimate)
	if err != nil {
		return turnContext{}, apperr.Wrap(apperr.CodeInternal, err)
	}

	// What happened before the verbatim window, layered arcs → chapters → scenes so nothing is
	// told twice. Without it a long campaign forgets everything older than HistoryTurns; with
	// only the scene level, which is all there was before the pyramid, it forgot everything
	// older than six scenes however long it ran.
	var story []string
	for _, sum := range s.storySoFar(ctx, campaignID) {
		story = append(story, "- "+sum.Text)
	}

	exchanges := make([]agents.Exchange, 0, len(history))
	for _, t := range history {
		exchanges = append(exchanges, agents.Exchange{Role: t.Role, Speaker: t.Speaker, Content: t.Content})
	}

	// One read of the player's corrections for the whole turn. presentIn would read them
	// again on its own; passing the set it already has keeps the router, the referee and the
	// pressure block looking at the same room.
	absent, _ := s.st.AbsentIn(ctx, scene.ID)
	present := presentAmong(npcsOf(ctx, s.st, campaignID), history, absent, MaxPressures)

	// Where this is happening. Best-effort, like every other enrichment on this path: a
	// storage hiccup costs the Narrator its sense of place for one turn and must not cost the
	// turn. A scene set nowhere renders as nothing at all, which is how every campaign before
	// migration 012 reads and how one that never names a place goes on reading.
	place, _, _ := s.st.ScenePlace(ctx, campaignID, scene.ID)
	placeBlock := ""
	if place.ID != "" {
		conditions, _ := s.st.ActiveTags(ctx, campaignID, place.ID)
		placeBlock = agents.PlaceBlock(place.Name, place.Description, conditions)
	}

	return turnContext{
		In: agents.NarratorInput{
			NarrativeLang: c.NarrativeLang,
			Canon:         block.Text,
			Brief:         c.Brief,
			StorySoFar:    strings.Join(story, "\n"),
			CharacterName: pc.Name,
			Persona:       pc.Persona,
			CardBlock:     card,
			LongTermGoal:  goal,
			Tags:          tags,
			Pressures:     s.pressures(ctx, pc.Name, present),
			Place:         placeBlock,
			Gear:          s.gearBlock(ctx, campaignID, pc),
			Objectives:    s.objectives(ctx, campaignID, pc),
			History:       exchanges,
			PlayerInput:   input,
		},
		Scene: scene, Campaign: c, PC: pc, Present: present, Absent: absent,
		Place: place, Turns: history,
	}, nil
}

// How many summaries make one of the next size up.
//
// The pyramid exists because a campaign had no memory of its own shape: the Narrator got the
// last six SCENE summaries and nothing else, so scene thirty could not know what scene three
// was about. store.LevelSession and store.LevelArc were declared in M0, accepted by the
// store's validator, and written by nothing.
//
// Five and four, which is one fold per five scene closes and one per twenty. The numbers are a
// budget as much as a shape: a fold is a generation on a close that already costs ~18s, so the
// cost is one extra call on one close in five rather than on all of them. Small enough that a
// campaign reaches its first fold in an evening; large enough that folding is never most of
// what the pass is doing.
const (
	SessionEvery = 5
	ArcEvery     = 4
)

// How much of each level reaches a prompt. Together these bound the story block: at most three
// arcs, three chapters and six scenes, whatever the campaign's length.
const (
	ArcsShown    = 3
	SessionShown = 3
	ScenesShown  = 6
)

// RecentBeats is how far back the pacing rule looks, counted in BEATS.
//
// It used to be counted in turns, on the reasoning that six turns is three or four beats once
// the player's own lines are counted. Both halves of that were wrong. RecentMoves returned
// those lines rather than skipping them, so the rule read blanks (see the comment there); and
// six TURNS is not three or four beats in a scene carried by dialogue — measured on a real
// campaign, the last six turns held exactly one, which is not enough to see a run of anything
// even once the blanks are gone.
//
// Six beats is the smallest window that comfortably clears every rule reading it —
// PatienceLimit wants three in a row, the two relief rules want two — with enough left over
// for the Director's prompt to show some history. It spans however many turns of conversation
// it has to, which is the point: patience is measured in how long the world has gone without
// pressing, not in how much was said meanwhile.
const RecentBeats = 6

// beatPlan is one beat split between the two agents that can enact it.
//
// The Director answers with a move and, sometimes, a name; who receives what is Go's decision
// afterwards. A voiced move is the character's instruction and the Narrator gets none, because
// the Narrator can no longer make it (see agents.Move.Voiced) and a room told to make an offer
// nobody can speak writes around the gap.
type beatPlan struct {
	// Move is the slug, for storage. It goes on whichever turn actually enacted it, so the
	// pacing rule reads back a truthful history of how hard the world has been pressing.
	Move string
	// Speaker is the NPC who answers aloud after the narration, empty when nobody does.
	Speaker string
	// NPCBeat is the move's gloss when the move was the character's to make.
	NPCBeat string
}

// direct chooses the beat, writes the Narrator's half into its input, and returns the rest.
//
// Best-effort, like every other agent that is not the narration itself: an unreachable model,
// an unparseable answer or a slug outside the allowed set all fall back to a move derived
// from (seed, turn), so the turn still gets an instruction and the campaign still replays
// identically. The error is deliberately dropped — there is nothing the player could do about
// it and nothing about the turn that changes.
func (s *SessionService) direct(
	ctx context.Context, client *kobold.Client, in *agents.NarratorInput,
	tc turnContext, band rules.Band, rolled bool, mayVoice bool,
) beatPlan {
	// Two windows, one line apart, because two different things are asking.
	//
	// The pacing RULE reads across scene boundaries: patience is not a property of a scene, and
	// a curtain is not a press. Scene-scoped, `patient` was false on the first beat of every
	// scene in the game, which made the four moves that actually take something away
	// unreachable there — see store.PacingMoves for the symptom that found it.
	//
	// The Director's PROMPT reads this scene only, because it says "already made in this scene"
	// and means it. Handing it the campaign's beats would have it refusing to repeat a move
	// made before a boundary the player has already been told is behind them.
	recent, _ := s.st.RecentMoves(ctx, tc.Campaign.ID, tc.Scene.ID, RecentBeats)
	pacing, _ := s.st.PacingMoves(ctx, tc.Campaign.ID, RecentBeats)
	allowed := agents.AllowedMoves(agents.BandKey(band, rolled), pacing, tc.Scene.Pace)

	names := make([]string, 0, len(tc.Present))
	for _, npc := range tc.Present {
		names = append(names, npc.Name)
	}
	// Nobody can answer, so nothing that needs answering may be chosen. Narrowing the GRAMMAR
	// rather than fixing it up afterwards is the same discipline as the pacing rule's: an
	// unmakeable beat is unemittable instead of merely unlikely.
	mayVoice = mayVoice && len(names) > 0
	if !mayVoice {
		allowed = agents.WorldMoves(allowed)
	}

	beat, _ := agents.NewDirector(client).Choose(ctx, agents.DirectorInput{
		NarrativeLang: tc.Campaign.NarrativeLang,
		CharacterName: tc.PC.Name,
		Pressures:     in.Pressures,
		Present:       names,
		MayVoice:      mayVoice,
		Band:          agents.BandKey(band, rolled),
		Outcome:       in.Outcome,
		Recent:        recent,
		History:       in.History,
		PlayerInput:   in.PlayerInput,
		Seed:          tc.Campaign.Seed,
		Turn:          tc.Campaign.TurnCounter,
	}, allowed)

	plan := beatPlan{Move: beat.Move, Speaker: beat.Speaker}
	gloss := agents.MoveGloss(beat.Move, tc.Campaign.NarrativeLang)
	if agents.VoicedMove(beat.Move) && plan.Speaker != "" {
		// The move belongs to the person. The Narrator still writes the room — it simply has
		// no instruction about what the room should do to anybody, which is correct: on this
		// beat the pressure arrives through somebody's mouth.
		plan.NPCBeat = gloss
		return plan
	}
	in.Move = gloss
	in.MoveTarget = beat.Target
	return plan
}

// voice runs the second generation of a narrated turn: the character the Director named
// answers, in their own row of the transcript.
//
// Best-effort throughout, and the ordering is what makes that safe — the narration is already
// persisted before this is called, so every failure here costs a line of dialogue and nothing
// else. A missing NPC, an unbuildable digest and an unreachable model all leave the player
// with the beat they already read.
//
// Nothing about it is retried and nothing about it is announced. The player cannot tell a turn
// where somebody chose to speak from one where somebody was going to and the model fell over,
// and that is the correct amount of ceremony for an optional line.
func (s *SessionService) voice(
	ctx context.Context, campaignID string, c store.Campaign, pc store.Character,
	v spokenLine, tc turnContext,
) (store.Turn, error) {
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return store.Turn{}, err
	}
	npc, ok := findByName(npcs, v.Name)
	if !ok {
		// The name was validated against the present list before it got here, so this is a
		// character deleted mid-turn. Nobody is invented to cover for them: unlike an npc_talk,
		// the player never asked for this line.
		return store.Turn{}, apperr.New(apperr.CodeNotFound, "the speaker is gone")
	}

	built, err := s.npcInput(ctx, campaignID, c, pc, npc, tc.In, tc.In.PlayerInput)
	if err != nil {
		return store.Turn{}, err
	}
	// What they are answering INTO. The player's line is already the last message and their
	// own digest is already in the system prompt; this is the part they would have watched
	// happen while deciding to speak.
	built.Happening = v.Happening
	built.Beat = v.Beat

	s.stage(campaignID, StageSpeaking)
	// Before generating, not after: the play screen closes off the narration it has been
	// streaming when the speaker changes, so a late signal would leave the first words of the
	// answer appended to the Narrator's paragraph and wearing its colours.
	s.emit(EventSpeaker, npc.Name)

	text, genErr := s.generate(ctx, campaignID, tc.In, &built)
	if text == "" {
		return store.Turn{}, genErr
	}
	// A voiced move was this character's to make, so its slug belongs on this row — the
	// pacing rule reads moves back out of the transcript, and a beat recorded nowhere is a
	// beat the world gets to make again immediately.
	spoke, err := s.st.AppendTurn(ctx, store.TurnDraft{
		CampaignID: campaignID, SceneID: tc.Scene.ID,
		Role: store.RoleNPC, Speaker: npc.Name,
		Content: text, Move: v.Move,
	})
	if err != nil {
		return store.Turn{}, err
	}
	return spoke, genErr
}

// answeredInto is what the next voice in a beat can see: the narration, and the line somebody
// has already said into it.
//
// Composed here rather than left to History, which was assembled at the top of the turn and
// therefore contains neither of these rows. Without it the second character answers the
// Narrator's paragraph as though the first had never spoken, which reads as two people talking
// past each other — the exact impression a second voice is meant to remove.
//
// The speaker is NAMED, matching how the transcript itself now reaches a prompt: the line is
// somebody's, and a paragraph of unattributed dialogue in the "what just happened" block is the
// anonymity transcriptMessages exists to remove, reintroduced one field over.
func answeredInto(narration string, spoke store.Turn) string {
	said := strings.TrimSpace(spoke.Content)
	if said == "" {
		return narration
	}
	if who := strings.TrimSpace(spoke.Speaker); who != "" {
		said = who + ": " + said
	}
	if narration = strings.TrimSpace(narration); narration == "" {
		return said
	}
	return narration + "\n\n" + said
}

// answerBack lets somebody else in the room answer, while the voice budget lasts.
//
// This is what makes a room with three people in it sound like a room with three people in it,
// and it costs no model call to decide. Two separate things kept the cast down to one voice a
// beat. On a narrated beat the Director could name exactly one speaker. On a DIALOGUE turn it
// was worse than a limit: addressing somebody routes the turn straight to them and the Director
// is deliberately skipped, so there was no agent in the loop that could ask whether anybody else
// had something to say, and the answer was therefore always nobody. A player talking to one of
// two characters could go a whole scene without hearing the other.
//
// The signal is a NAME in the line just written, read with agents.Mentions — the same whole-word
// rule that decides who is in the room and which places a beat walked into. Somebody who was
// just named by another character was talked to, talked about, accused or appealed to, and has
// something to answer. Somebody who was not is a person standing there, which is not a reason to
// speak. It is the cheap half of the split placesNamedIn makes: Go reads the text, and no model
// is asked anything at all.
//
// THE MODEL WAS ASKED FIRST, and could not answer. The first version of this was an agent — one
// grammar-constrained call, the router's price, handed the line and the wants and asked whether
// anybody had a reason to speak into it. Measured on a 26B Q4 against a charged line (a
// character refusing the very question the other one in the room wants answered) and a dull one
// (turning a page), five runs each: the shipping prompt answered nobody 5/5 on the charged line
// and somebody 4/5 on the dull one — INVERTED, which is what noise looks like when it is
// wearing a judgement's clothes. Two looser phrasings answered somebody 5/5 on both. The
// question the agent existed to answer was not one this model can answer at any prompt; it was
// only ever reporting the prompt's own pressure back. The Director's speaker field came back
// empty 6 times out of 6 on the same scene, which is the same finding from the other side.
//
// So the agent was deleted rather than tuned. What is left is two rules that read what is
// actually there, and what they read — a name, a count of beats — is a fact rather than an
// inference. namedIn is the cue and silentTooLong is the fuse, and BOTH are needed: names alone
// measured 1 of 6 on one pass of the live fixture and 0 of 6 on the next, because prose does not
// repeat proper nouns. With the fuse, on a scene shaped like the actual complaint — the player
// addressing one of two characters six times running — the second character cut in on beat three
// with "She's lying through her teeth. Just spit it out, Sera", and the reply after it named him
// back. That is the cue taking over from the fuse, which is the shape this was aiming at: Go
// starts the conversation and the fiction sustains it.
//
// The budget is enforced twice over and both are needed. `used` counts the unprompted lines
// already spent from voiceSlots, which is what stops a quiet scene turning into a chorus; the
// MaxVoices cap counts the ROWS in this beat, including the addressed reply that voiceSlots
// deliberately does not budget for, which is what stops a beat running to three. Whoever has
// already spoken in this beat cannot be named into speaking again, so two characters cannot
// bounce a conversation off each other while the player watches.
func (s *SessionService) answerBack(
	ctx context.Context, campaignID string, c store.Campaign, pc store.Character,
	tc turnContext, last store.Turn, narration string, used int,
) store.Turn {
	slots := voiceSlots(tc.Turns)
	spoke := map[string]bool{strings.ToLower(last.Speaker): true}
	rows := 1
	happening := answeredInto(narration, last)

	for used < slots && rows < MaxVoices {
		next := namedIn(last.Content, tc.Present, spoke)
		if next == "" {
			// Nobody was named, so the other rule: somebody who has been standing in this
			// scene without a word for SilenceLimit beats gets one.
			next = silentTooLong(tc.Turns, tc.Present, spoke)
		}
		if next == "" {
			return last
		}
		line, err := s.voice(ctx, campaignID, c, pc, spokenLine{Name: next, Happening: happening}, tc)
		if err != nil || line.ID == "" {
			// Best-effort to the point of silence, like every other enrichment on this path:
			// the player has already read the reply this would have answered.
			return last
		}
		spoke[strings.ToLower(next)] = true
		happening = answeredInto(happening, line)
		last, rows, used = line, rows+1, used+1
	}
	return last
}

// SilenceLimit is how many beats somebody may stand in a scene without saying anything.
//
// PatienceLimit's shape, one system over, and for the same argument: that rule exists because a
// scene where nobody rolls is a scene where nothing can go wrong, and this one because a scene
// where the player talks to one person is a scene where the other never speaks. Both are fuses
// on a thing that would otherwise never happen, and both are lit by Go counting rather than by a
// model judging.
//
// Three, matching PatienceLimit. Two would fire on the ordinary rhythm of a conversation between
// three people, where somebody is quiet for a beat because it was not their turn; four is long
// enough that the person is furniture by the time it goes off.
//
// Speaking RESETS it, so this cannot fire twice for the same person in a row: at most one beat in
// three carries a patience voice, per character.
const SilenceLimit = 3

// silentTooLong returns the first person present who has not spoken in the last SilenceLimit
// beats, skipping anyone who has already spoken in this one.
//
// The two rules answer different questions and both are needed. namedIn is about THIS moment —
// somebody was just accused or appealed to, and has something to answer right now. This one is
// about the scene: prose does not repeat proper nouns, so a rule keyed on names alone fires
// rarely and unevenly, and it measured 0 of 6 on a scene where two characters argued through the
// player for six turns without either using the other's name once. What it cannot do is fire
// twice for the same person, which is what keeps a room from becoming a queue.
//
// Order is tc.Present's, which is newest-first: whoever the scene has most recently been about
// speaks before somebody it has forgotten. That reads oddly at first and is right — the person
// who dropped out one beat ago has more to say about what is happening than the one who has been
// silent for ten.
func silentTooLong(turns []store.Turn, present []store.Character, spoke map[string]bool) string {
	recent, beats := spokenWithin(turns, SilenceLimit)
	// A scene that has not yet RUN for SilenceLimit beats cannot have kept anybody quiet for
	// them. Without this the fuse goes off on the second beat of every scene, because a window
	// longer than the transcript reports everybody as silent throughout it — which is the
	// opposite of the rule and would make the first thing that happens in every scene a
	// spontaneous line from whoever has not spoken yet, which is everybody.
	if beats < SilenceLimit {
		return ""
	}
	for _, npc := range present {
		key := strings.ToLower(npc.Name)
		if !spoke[key] && !recent[key] {
			return npc.Name
		}
	}
	return ""
}

// spokenWithin returns who has spoken in the last n beats, and how many beats it actually found.
//
// Beats, not rows, counted by the player lines between them — the same unit voiceSlots uses and
// for the same reason: a beat is what the player experiences as a turn, and a scene where one
// beat happened to carry three rows is not a scene where more time passed.
//
// The count comes back because the window is only meaningful if the scene is at least that long,
// and a shorter one reports everybody as silent throughout it. The trailing player line is
// skipped, being the input to the beat now being built rather than part of any beat behind it —
// that off-by-one is the one that made the pacing rule inert for a milestone, and it is worth
// writing out twice.
func spokenWithin(turns []store.Turn, n int) (map[string]bool, int) {
	seen := map[string]bool{}
	i := len(turns) - 1
	for ; i >= 0 && turns[i].Role == store.RolePlayer; i-- {
	}
	beats, pending := 0, false
	for ; i >= 0 && beats < n; i-- {
		switch turns[i].Role {
		case store.RolePlayer:
			beats, pending = beats+1, false
		case store.RoleNPC:
			if turns[i].Speaker != "" {
				seen[strings.ToLower(turns[i].Speaker)] = true
			}
			pending = true
		default:
			pending = true
		}
	}
	// Rows with no player line behind them are the beat a scene opens on — the Narrator's
	// establishing paragraph, which is a beat like any other and the only one with nothing in
	// front of it.
	if i < 0 && pending {
		beats++
	}
	return seen, beats
}

// namedIn returns the first person in the room that a line names, skipping anyone who has
// already spoken this beat.
//
// FIRST rather than best, and in the order the cast is given rather than the order of the
// sentence: tc.Present is already newest-first — whoever the scene has been about most recently
// — so a line naming two people answers with the one the scene is actually about. Picking by
// position in the sentence would let a passing mention outrank the person being argued with.
//
// agents.MentionsPerson rather than strings.Contains or Mentions: the naive test finds "Kes"
// inside "Kessler" and would put the wrong person in the room, and the whole-name test finds
// "Sera Vane" in the roster and never in the dialogue, because nobody in a scene calls her that.
// Any substantial part of a name stands in for it — see MinNameWord.
func namedIn(line string, present []store.Character, spoke map[string]bool) string {
	for _, npc := range present {
		if spoke[strings.ToLower(npc.Name)] {
			continue
		}
		if agents.MentionsPerson(line, npc.Name) {
			return npc.Name
		}
	}
	return ""
}

// spokenLine is one character's turn to speak inside a beat.
//
// A struct rather than four parameters because there are now up to three of these in a turn —
// the addressed character, and up to MaxVoices unprompted ones — and the fields that differ
// between them are exactly the ones worth naming at the call site. Happening in particular:
// the second voice hears the first, and passing the wrong text there is how somebody answers a
// paragraph nobody read out.
type spokenLine struct {
	// Name is who speaks. Validated against the people present before it reaches voice.
	Name string
	// Beat is the Director's move as a gloss, when the move was this character's to make.
	Beat string
	// Move is the slug to file against this row, set only when Beat is — the pacing rule reads
	// moves back out of the transcript, and a beat filed against the wrong speaker tells it the
	// world pressed in a paragraph where nothing pressed.
	Move string
	// Happening is what this character is answering into: the narration, and — for the second
	// voice — the line the first one just said, which is not in History because History was
	// assembled before either existed.
	Happening string
}

// moveOf returns the slug to store against the character's line: the move, when the move was
// theirs to make, and nothing otherwise.
func moveOf(plan beatPlan) string {
	if plan.NPCBeat == "" {
		return ""
	}
	return plan.Move
}

// voiceSlots is how many people may answer the player UNPROMPTED this beat: 0, 1 or 2.
//
// Go's decision, like every other question of whether rather than how, and it is about cost as
// much as about pacing. A spontaneous answer is a generation of about five seconds on a server
// that does one thing at a time. It also stops being remarkable: the whole value of somebody
// speaking up is that they chose to, and a character who speaks on every beat has not chosen
// anything.
//
// It replaced a boolean that allowed ONE line and only when the previous reply was not an NPC.
// That rule was right about rationing and wrong about arithmetic: one is not a budget, it is a
// queue. A scene with three people in it could only ever produce one voice per beat, so the
// other two were furniture with wants written on them — and the player's next line arrived
// before either had opened their mouth, which is not how a room works. Worse in the case that
// provoked it: on a DIALOGUE turn the addressed character consumed the beat, the previous reply
// was then an NPC, and the narrated beat after it was silent too. A player talking to one of
// two characters could go a whole scene without hearing the other.
//
// The budget is now counted per BEAT rather than per row, and it is the previous beat that
// pays for this one: two lines last beat buys silence, one buys one, none buys two. That gives
// a room its rhythm without letting it become a chorus — a scene where everybody has just
// spoken is a scene where the next thing said should be the player's.
//
// The ADDRESSED character is outside this budget entirely. When the player speaks to somebody
// the answer is the point of the turn, and rationing it would mean a question that goes
// unanswered because of what happened one beat ago. What is budgeted is the unprompted voice.
//
// The transcript is the state: whoever answered is in it, so nothing new is stored and nothing
// can drift out of step with what the player is reading.
func voiceSlots(turns []store.Turn) int {
	spoke := npcLinesInLastBeat(turns)
	if slots := MaxVoices - spoke; slots > 0 {
		return slots
	}
	return 0
}

// MaxVoices is how many characters may answer one beat, counting the addressed one.
//
// Two. Three people all answering one line is a crowd scene, and it is also ~15 seconds of
// generation before the player may type again, which is the harder limit of the two.
const MaxVoices = 2

// npcLinesInLastBeat counts the character lines in the beat BEFORE this one.
//
// A beat runs from one player line to the next, so the count is taken between the last two
// player rows — skipping the trailing player line, which is the input to the beat now being
// built rather than part of the one before it. That off-by-one is the whole reason this is a
// function and not an inline loop: Submit appends the player's line BEFORE any of this runs,
// which is exactly the mistake that made the pacing rule inert for a milestone.
//
// Rows with no player line behind them at all — a scene that opens on a narrated beat — count
// as one beat, which is what they are.
func npcLinesInLastBeat(turns []store.Turn) int {
	i := len(turns) - 1
	for ; i >= 0 && turns[i].Role == store.RolePlayer; i-- {
		// The input to this beat, and any bare player lines behind it: a scene is a run of
		// them and none of them says anything about whether anyone wants to speak.
	}
	spoke := 0
	for ; i >= 0 && turns[i].Role != store.RolePlayer; i-- {
		if turns[i].Role == store.RoleNPC {
			spoke++
		}
	}
	return spoke
}

// MaxPressures caps how many characters' wants reach the Narrator.
//
// Four, because the block sits between the player's card and the format directive, and a
// campaign with thirty NPCs would otherwise push the directives a small model weights most
// off the end of the prompt. Four is also about as many people as a scene has in it.
const MaxPressures = 4

// pressures renders what the other people in this scene want.
//
// Presence is APPROXIMATED, because the schema has no presence: store.NPCs returns the whole
// campaign cast and nothing anywhere records who is in the room — the scene opening papers
// over the same hole with "may still be nearby, if it makes sense that they are". Whoever has
// spoken in this scene is certainly here; failing that, whoever this scene's prose has NAMED
// is very probably here. Both are better than handing the Narrator thirty strangers, and both
// are replaced by a real presence model when places land.
//
// Best-effort throughout: this is enrichment, and a storage hiccup must cost pressure rather
// than the turn.
func (s *SessionService) presentIn(
	ctx context.Context, campaignID, sceneID string, turns []store.Turn, limit int,
) []store.Character {
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil || len(npcs) == 0 {
		return nil
	}
	// Best-effort like everything else on this path: a storage hiccup reading the absences
	// costs the correction for one turn, and must not cost the turn.
	absent, _ := s.st.AbsentIn(ctx, sceneID)
	return presentAmong(npcs, turns, absent, limit)
}

// presentAmong is the pure half of presentIn: who, out of this cast, this scene has been
// about.
//
// Separated out because the referee needs the same answer inside resolveCheck, which has
// already loaded the cast — and because two definitions of "who is in the room" is how the
// rail, the pressure block and the target list start disagreeing with each other.
//
// `absent` is the player's own correction (store.SetAbsent), and it beats the scan: the
// transcript goes on naming somebody for the rest of the scene after they have walked out of
// it, which is the one failure of this approximation that the person playing can see and the
// engine cannot.
func presentAmong(
	npcs []store.Character, turns []store.Turn, absent map[string]bool, limit int,
) []store.Character {
	// Newest first: the people the scene has been about most recently are the ones worth
	// spending prompt on.
	seen := map[string]bool{}
	present := make([]store.Character, 0, limit)
	add := func(npc store.Character) {
		// The player's correction is applied INSIDE the scan rather than over the result, so
		// somebody who has been sent out does not occupy one of the `limit` places and push
		// out somebody who is actually here.
		if seen[npc.ID] || absent[npc.ID] || len(present) >= limit {
			return
		}
		seen[npc.ID] = true
		present = append(present, npc)
	}
	for i := len(turns) - 1; i >= 0 && len(present) < limit; i-- {
		t := turns[i]
		if t.Role == store.RoleNPC && t.Speaker != "" {
			if npc, ok := findByName(npcs, t.Speaker); ok {
				add(npc)
			}
		}
		for _, npc := range npcs {
			if agents.Mentions(t.Content, npc.Name) {
				add(npc)
			}
		}
	}

	return present
}

// npcsOf is store.NPCs with the error folded into an empty cast.
//
// Every caller here is best-effort enrichment: a cast that fails to load costs the pressure
// block and the target list for one turn, and must never cost the turn itself.
func npcsOf(ctx context.Context, st *store.Store, campaignID string) []store.Character {
	npcs, err := st.NPCs(ctx, campaignID)
	if err != nil {
		return nil
	}
	return npcs
}

// offstage reports whether a name belongs to somebody the cast already holds who is NOT in
// this scene.
//
// It is the one thing standing between a MENTION and a summons. The player recounting how
// they lifted a map off a guard three scenes ago names a real character, and both the router
// and the referee will happily answer with that name — at which point walkOn finds the
// existing row by name and hands it back, and a guard who is two districts away is suddenly
// in the room taking a swing. The walk-on path exists to bring somebody INTO being, not to
// bring somebody BACK: a name nobody holds is a person the Narrator just introduced, and a
// name the cast holds but the scene does not is somebody who is elsewhere.
//
// Deliberately keyed on presence rather than on tense. A model reading "the guard I stole the
// map from" may or may not decide that is an attempt; whether that guard is standing here is
// a question Go can answer without asking anybody.
func offstage(npcs, present []store.Character, name string) bool {
	if name == "" {
		return false
	}
	known := false
	for _, npc := range npcs {
		if agents.SameName(npc.Name, name) {
			known = true
			break
		}
	}
	if !known {
		return false
	}
	for _, npc := range present {
		if agents.SameName(npc.Name, name) {
			return false
		}
	}
	return true
}

// pressures renders what each of them wants.
func (s *SessionService) pressures(
	ctx context.Context, playerName string, present []store.Character,
) string {
	ps := make([]memory.Pressure, 0, len(present))
	for _, npc := range present {
		state, err := s.st.NPCState(ctx, npc.ID)
		if err != nil {
			continue
		}
		p := memory.Pressure{
			Name:        npc.Name,
			Wants:       state.ShortTermGoal,
			Blocked:     state.GoalStatus == store.GoalBlocked,
			NextStep:    state.NextStep,
			Disposition: state.Disposition,
		}
		// A character whose short-term goal is done, abandoned or never written still wants
		// what they have always wanted. Falling back to it keeps them a person with an aim
		// rather than a name with a feeling.
		if p.Wants == "" || state.GoalStatus == store.GoalAchieved || state.GoalStatus == store.GoalAbandoned {
			p.Wants, p.Blocked, p.NextStep = state.LongTermGoal, false, ""
		}
		ps = append(ps, p)
	}
	return memory.Pressures(ps, playerName)
}

// objectives renders what the player is working on, for the two agents that write prose.
//
// Open ones only: a finished quest is not a want and an abandoned one is the opposite of one,
// and both would be prompt spent on something the player has stopped caring about.
//
// Best-effort, like every other enrichment on this path: a storage hiccup costs the Narrator
// a section and must never cost the turn.
//
// The SKILL CHECK does not get this, and that is the load-bearing half. A referee that knows
// the player needs this roll to succeed will decide that it does — it is already choosing the
// consequences, and handing it the stakes turns a check into a formality.
func (s *SessionService) objectives(ctx context.Context, campaignID string, pc store.Character) string {
	open, err := s.st.OpenObjectives(ctx, campaignID, pc.ID)
	if err != nil || len(open) == 0 {
		return ""
	}
	out := make([]agents.Objective, 0, len(open))
	for _, o := range open {
		out = append(out, agents.Objective{
			Title: o.Title, Progress: o.Progress, NextStep: o.NextStep,
			Blocked: o.Status == store.GoalBlocked,
		})
	}
	return agents.ObjectiveBlock(pc.Name, out)
}

// playerCard renders the player character's card for a narrating agent, and returns their
// long-term goal alongside it.
//
// Best-effort on purpose: a card that fails to load costs description, and description must
// never be enough to stop a turn. The renderer already withholds secrets, voice and speech
// from this path — see memory.narratorCardOrder.
//
// The goal lives in npc_state, keyed by the player's own id. One home for "what this character
// is ultimately after", whichever kind of character it is; play never writes the player's,
// because the chronicler skips them and the world tick only ever targets NPCs.
func (s *SessionService) playerCard(ctx context.Context, pc store.Character) (string, string) {
	card, err := s.st.Card(ctx, pc.ID)
	if err != nil {
		return "", ""
	}
	block, err := memory.CardBlock(memoryCard(card), memory.CardBudget, nil)
	if err != nil {
		return "", ""
	}
	goal := ""
	if state, err := s.st.NPCState(ctx, pc.ID); err == nil {
		goal = state.LongTermGoal
	}
	return block.Text, goal
}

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
	if s.queueFor(campaignID).Busy() {
		return store.Turn{}, apperr.New(apperr.CodeBusy, "a turn is in progress")
	}
	if err := s.st.UpdateTurn(ctx, campaignID, turnID, content); err != nil {
		return store.Turn{}, codedStorageErr(err)
	}
	return s.turnByID(ctx, campaignID, turnID)
}

// SetScenePace overrides how hard the world may press in the scene on screen.
//
// Go picks a pace at every scene open from the rhythm of the ones behind it (see setNextPace),
// which is right most of the time and cannot know what the player is in the mood for. This is
// the override, and it is a real one: the value is read fresh on every beat, so it applies to
// the next thing that happens rather than to the next scene.
//
// NO ERR_BUSY GUARD, unlike EditTurn and RemoveTurn and like SetPresence's `here` path. Those
// refuse because a turn in flight is building a prompt out of the very thing being changed, and
// a rewrite underneath it would leave the beat and the rail describing two different scenes.
// The pace is read once, at the top of the Director's call, and a change that lands a moment
// later costs one beat's allowed set — not correctness, and not a contradiction on screen.
func (s *SessionService) SetScenePace(ctx context.Context, campaignID, pace string) error {
	if !slices.Contains(agents.ValidPaces(), pace) {
		return apperr.New(apperr.CodeInvalidInput, "no such pace")
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	if err := s.st.SetScenePace(ctx, campaignID, scene.ID, pace); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// SetPresence corrects who the engine believes is in the current scene.
//
// Presence is APPROXIMATED — there is no presence model, and `presentAmong` reads the scene's
// own turns for it — and the approximation has one failure the player can see and the engine
// cannot: the transcript goes on naming somebody for the rest of the scene after they have
// walked out of it. So they stay in the rail, they go on pressing the Narrator with what they
// want, and the router and the referee go on being allowed to reach them.
//
// This is not a fictional event and no system turn is written for it, unlike PlaceService.
// Travel. That line would have to say "X leaves" in the campaign's narrative language, and Go
// writes no narrative prose anywhere in this app — it is the reason the chronicler's
// disposition reason is left alone. The player is correcting what the engine believes about
// the room; if they want the story to say she left, they type it.
//
// Scoped to the scene, so a new one starts from the transcript again, and REVERSIBLE, which
// is why store.ClearAbsent deletes the row rather than flagging it: a control that looks like
// an undo and is not is worse than no control.
func (s *SessionService) SetPresence(ctx context.Context, campaignID, entityID string, here bool) error {
	// Refused rather than queued, exactly as EditTurn is: a turn in flight is building its
	// prompt from this list, and moving somebody out of the room underneath it would mean the
	// beat and the rail describing two different scenes.
	if s.queueFor(campaignID).Busy() {
		return apperr.New(apperr.CodeBusy, "a turn is in progress")
	}
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return codedStorageErr(err)
	}
	// The player character is deliberately unreachable here, and not merely unlisted: they are
	// in every scene they are playing by definition, and a row saying otherwise would empty
	// the pressure block and take the actor out of their own skill checks.
	if _, ok := findByID(npcs, entityID); !ok {
		return apperr.New(apperr.CodeInvalidInput, "no such character in this scene's cast")
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}

	// Never `return codedStorageErr(x)` on a path where x can be nil: Wrap returns a typed
	// *apperr.Error, and a nil one boxed into an error interface is not nil.
	if here {
		if err := s.st.ClearAbsent(ctx, scene.ID, entityID); err != nil {
			return codedStorageErr(err)
		}
		return nil
	}
	// The campaign's counter rather than the scene's start, so the row records WHEN in the
	// scene they were sent out. One small read on a click, which is not a turn.
	at := scene.StartedTurn
	if c, err := s.st.Campaign(ctx, campaignID); err == nil {
		at = c.TurnCounter
	}
	if err := s.st.SetAbsent(ctx, scene.ID, entityID, at); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// RemoveTurn deletes one turn from the transcript.
//
// Same caveat as EditTurn and a larger one: the turn counter is NOT rewound. Reusing a turn
// number would put two different generations at the same (seed, turn) point, and tag lifetimes
// are measured against the same counter. The gap in idx costs nothing — every read orders by
// it — but it does mean deleting a turn is not the same as it never having happened.
func (s *SessionService) RemoveTurn(ctx context.Context, campaignID, turnID string) error {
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

// EndScene closes the current scene, records what should be remembered, and expires the tags
// that only lasted the scene.
//
// The chronicler runs here rather than during a turn because KoboldCpp is sequential: a
// player waiting on bookkeeping is a player watching a spinner. It shares the same queue, so
// it can never overlap a turn.
func (s *SessionService) EndScene(ctx context.Context, campaignID string) (SceneReport, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return SceneReport{}, codedStorageErr(err)
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return SceneReport{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	var report SceneReport

	// Extraction is best-effort: a scene must always be closable, even with no model
	// reachable or a chronicler returning nonsense. Losing the record of one scene is a far
	// smaller failure than a campaign that cannot move on.
	//
	// Best-effort is not the same as silent, though. The failure is reported back so the
	// player is told the scene closed without being remembered, rather than pressing the
	// button again because nothing appeared to happen.
	if client := s.settings.koboldClient(); client != nil {
		if err := s.queueFor(campaignID).Run(ctx, func(runCtx context.Context) error {
			s.stage(campaignID, StageChronicling)
			recorded, err := s.chronicle(runCtx, campaignID, c, scene)
			report.Recorded = recorded
			return err
		}); err != nil {
			report.ErrorCode = apperr.CodeOf(err)
		}
	} else {
		report.ErrorCode = apperr.CodeNoModel
	}

	// Fold the record up a level when enough has accumulated. After the chronicle, because the
	// scene that just closed is one of the parts being folded and its summary is written by the
	// pass above; in its own queue slot, because a chronicle that failed must not stop a rollup
	// that reads only what is already stored.
	//
	// Silent on failure, and it is the one best-effort step here that is allowed to be. A failed
	// chronicle loses a scene permanently, which is why the player is told; a failed fold loses
	// nothing — every summary it would have folded is still stored, still reaches the prompt,
	// and still meets the threshold at the next close, so the pass retries itself.
	if client := s.settings.koboldClient(); client != nil {
		_ = s.queueFor(campaignID).Run(ctx, func(runCtx context.Context) error {
			s.stage(campaignID, StageSummarising)
			report.Recorded = append(report.Recorded, s.rollUp(runCtx, client, campaignID, c)...)
			return nil
		})
	}

	if _, err := s.st.ExpireBoundary(ctx, campaignID, rules.BoundaryScene, c.TurnCounter); err != nil {
		return SceneReport{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// Forget the walk-ons nothing kept — but only once the chronicler has had its say, since
	// its output IS the test of whether a character mattered. Running this before the record
	// was written would delete everyone the scene had just made memorable.
	//
	// Skipped entirely when the chronicle pass failed: with no record written, every walk-on
	// looks forgettable, and a model being unreachable must not quietly empty the cast.
	if report.ErrorCode == "" {
		forgotten, err := s.st.ForgetWalkOns(ctx, campaignID)
		if err != nil {
			return SceneReport{}, apperr.Wrap(apperr.CodeStorage, err)
		}
		report.Forgotten = forgotten
	}
	if err := s.st.EndScene(ctx, campaignID); err != nil {
		return SceneReport{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// A scene closing brings whatever is coming one step nearer, and a CALM one brings it
	// two. That is what stops a breather being free: a quiet scene is safe now and paid
	// for later, which is the interlock between the two halves of this milestone.
	//
	// The closing scene's own pace, read off the struct loaded before store.EndScene ran —
	// the deliberate statement about that scene, and the one the player could have
	// overruled, rather than a scan of what its beats turned out to be.
	//
	// NOT gated on report.ErrorCode, unlike ForgetWalkOns just above. That gate is right
	// there because with no record written every walk-on looks forgettable; this is
	// arithmetic over rows, and a failed chronicle means the scene was not remembered, not
	// that it did not happen.
	by, source := 1, store.WoundByScene
	if scene.Pace == agents.PaceCalm {
		by, source = 2, store.WoundByCalmScene
	}
	_, arrived := s.windThreat(ctx, campaignID, c.TurnCounter, by, source)

	// The world moves on its own, on one close in TickEvery.
	//
	// AFTER ForgetWalkOns, which is the sharpest hazard on this path and easy to get wrong
	// because that step runs BEFORE store.EndScene above. tickTargets reads store.NPCs, which
	// includes ephemeral walk-ons — ticking one that is about to be deleted spends a model call
	// and writes an episode onto an owner that stops existing seconds later.
	//
	// After store.EndScene because the events belong to the gap BETWEEN scenes, which is what
	// "while you were elsewhere" means. And before the opening, because the opening is the
	// curtain on a world that has already moved: run it after and the beat describes a world one
	// tick stale while the rail beside it already shows the new goals.
	s.tickWorldAtClose(ctx, campaignID, scene.ID, c.TurnCounter)

	// Decide how hard the world may press in the scene about to open, and open its row. A
	// threat that just filled its clock overrules the rhythm: the scene it lands in is a
	// pressing one whatever the last few were.
	s.setNextPace(ctx, campaignID, arrived)

	// Raise the curtain on the next one. Ending a scene is a transition, not a stop: without
	// this the player is handed a blank transcript and a cursor, which is the least inviting
	// thing a game can do. Best-effort like the chronicle — an unreachable model leaves an
	// empty scene the player can still write the first line of themselves.
	if client := s.settings.koboldClient(); client != nil {
		if err := s.queueFor(campaignID).Run(ctx, func(runCtx context.Context) error {
			s.stage(campaignID, StageOpening)
			return s.openScene(runCtx, campaignID)
		}); err != nil {
			report.OpenErrorCode = apperr.CodeOf(err)
		}
	} else {
		report.OpenErrorCode = apperr.CodeNoModel
	}

	view, err := s.View(ctx, campaignID)
	if err != nil {
		return SceneReport{}, err
	}
	report.View = view
	return report, nil
}

// openScene starts the next scene and has the Narrator set it up.
//
// CurrentScene creates the scene as a side effect of asking for it, which is what makes the
// opening land in the new scene rather than the one that just closed. The narration streams
// over the same event as any other, so the player watches the next scene arrive instead of
// waiting on a silent pause.
// setNextPace opens the next scene's row and decides how hard the world may press in it.
//
// Here rather than inside openScene, and that placement is the load-bearing half. openScene
// runs inside a queue slot and is skipped entirely when no model is reachable, so a pace
// decided there would be silently lost on exactly the closes where the app is already
// degraded — and the pace is the one thing on this path that needs no model at all. It is the
// same argument that put place inheritance in store.CurrentScene rather than in EndScene: a
// decision Go can make alone must not be downstream of one it cannot.
//
// Creating the row is a side effect of asking for the current scene, which is what openScene
// used to do a moment later. openScene's own CurrentScene then finds it already there and
// inherits place exactly as before.
//
// Best-effort throughout: every failure leaves the column's default, which is PaceEven, which
// is defined to be the behaviour every scene before migration 023 was played under. There is
// nothing here a player could act on and nothing about the close that changes.
func (s *SessionService) setNextPace(ctx context.Context, campaignID string, forced bool) {
	pace := agents.PacePressing
	if !forced {
		recent, err := s.st.RecentPaces(ctx, campaignID, agents.PaceWindow)
		if err != nil {
			return
		}
		pace = agents.NextPace(recent)
	}
	if pace == agents.PaceEven {
		return // the column's default already says so
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return
	}
	_ = s.st.SetScenePace(ctx, campaignID, scene.ID, pace)
}

func (s *SessionService) openScene(ctx context.Context, campaignID string) error {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return codedStorageErr(err)
	}
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return codedStorageErr(err)
	}
	scene, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	tags, err := s.st.EffectiveTags(ctx, campaignID, pc.ID)
	if err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	card, goal := s.playerCard(ctx, pc)

	// Inherited by CurrentScene when it created this scene, so the opening is told where it
	// is opening. Without it the one prompt with no transcript behind it is also the one with
	// no idea where anybody is standing.
	placeBlock := ""
	if place, ok, _ := s.st.ScenePlace(ctx, campaignID, scene.ID); ok {
		conditions, _ := s.st.ActiveTags(ctx, campaignID, place.ID)
		placeBlock = agents.PlaceBlock(place.Name, place.Description, conditions)
	}

	worldRules, err := s.st.WorldRules(ctx, campaignID)
	if err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	factions, err := s.st.Factions(ctx, campaignID)
	if err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	block, err := canon.Build(entriesFor(worldRules, factions), CanonBudget, canon.Estimate)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, err)
	}

	// Layered, like the Narrator's. Summaries arrive oldest first, so the last one is the scene
	// that just closed — the only one the opening needs to follow on from directly.
	//
	// It is the last one whatever level it is: a close that also folded a chapter leaves that
	// chapter newest, and following on from "the stretch amounted to" is still the right beat to
	// open on, since it ends where the closed scene ended.
	summaries := s.storySoFar(ctx, campaignID)
	var story []string
	last := ""
	for i, sum := range summaries {
		if i == len(summaries)-1 {
			last = sum.Text
			continue
		}
		story = append(story, "- "+sum.Text)
	}

	// Only characters the campaign is committed to. Offering the walk-ons would invite the
	// Narrator to reassemble a cast that was just, deliberately, dispersed.
	//
	// Each carries their live tags, because the opening is where continuity is most easily
	// lost: the transcript has just been cleared, so nothing else in the prompt remembers that
	// the smith was bleeding when the last scene ended.
	npcs, _ := s.st.NPCs(ctx, campaignID)
	byOwner, err := s.st.AllEffectiveTags(ctx, campaignID)
	if err != nil {
		byOwner = map[string][]rules.Tag{}
	}
	present := make([]agents.Presence, 0, len(npcs))
	for _, n := range npcs {
		if !n.Ephemeral {
			present = append(present, agents.Presence{Name: n.Name, Tags: byOwner[n.ID]})
		}
	}

	client := s.settings.koboldClient()
	if client == nil {
		return apperr.New(apperr.CodeNoModel, "no KoboldCpp endpoint configured")
	}

	var sb strings.Builder
	q := s.queueFor(campaignID)
	// What landed at the close and has not been narrated yet. The gap between arrived_turn
	// and announced_turn is what makes this retry itself: this whole function is best-effort
	// and reports its own OpenErrorCode, so a threat that filled its clock on a close with no
	// model reachable is picked up again at the next one rather than being lost silently.
	arrival := agents.Arrival{}
	pending, hasArrival, _ := s.st.ArrivedThreat(ctx, campaignID)
	if hasArrival {
		arrival = agents.Arrival{Name: pending.Name, Detail: pending.Detail}
	}

	err = agents.NewNarrator(client).Open(ctx, agents.OpeningInput{
		NarrativeLang: c.NarrativeLang,
		Canon:         block.Text,
		Brief:         c.Brief,
		StorySoFar:    strings.Join(story, "\n"),
		LastScene:     last,
		CharacterName: pc.Name,
		Persona:       pc.Persona,
		CardBlock:     card,
		LongTermGoal:  goal,
		Tags:          tags,
		Present:       present,
		Place:         placeBlock,
		Gear:          s.gearBlock(ctx, campaignID, pc),
		Objectives:    s.objectives(ctx, campaignID, pc),
		// Read off the row rather than recomputed: setNextPace wrote it a moment ago,
		// outside any queue slot, so it is already there whether or not a model was
		// reachable to raise the curtain at all.
		Pace:    scene.Pace,
		Arrival: arrival,
	}, func(chunk string) error {
		if sb.Len() == 0 {
			q.Streaming()
		}
		sb.WriteString(chunk)
		s.emit(EventNarrationDelta, chunk)
		return nil
	})

	text := strings.TrimSpace(sb.String())
	if err != nil {
		// Keep a partial opening for the same reason a partial narration is kept: half a
		// paragraph the player already read must not vanish.
		if text != "" {
			_, _ = s.st.AppendTurn(ctx, store.TurnDraft{
				CampaignID: campaignID, SceneID: scene.ID,
				Role: store.RoleNarrator, Content: text,
			})
		}
		return err
	}
	if text == "" {
		return apperr.New(apperr.CodeKoboldBadResponse, "the model returned nothing")
	}
	if _, err := s.st.AppendTurn(ctx, store.TurnDraft{
		CampaignID: campaignID, SceneID: scene.ID,
		Role: store.RoleNarrator, Content: text,
	}); err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	// Only once the beat has LANDED in the transcript. Marked any earlier and a threat
	// whose opening failed, or whose row would not write, would be recorded as announced
	// having never been narrated — a clock that filled for nothing, with no second chance,
	// which is precisely what announced_turn exists to prevent.
	if hasArrival {
		_ = s.st.MarkThreatAnnounced(ctx, campaignID, pending.ID, c.TurnCounter)
	}
	return nil
}

// Journal is the campaign's scene log, newest first.
//
// Read straight from the scene rows rather than reassembled from summaries: the journal is a
// record of what was played, so a scene with no summary still belongs in it — that absence is
// itself worth seeing, since it means the chronicler never ran or never succeeded.
func (s *SessionService) Journal(ctx context.Context, campaignID string) ([]SceneRecord, error) {
	scenes, err := s.st.Scenes(ctx, campaignID)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeStorage, err)
	}
	counts, err := s.st.TurnsPerScene(ctx, campaignID)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeStorage, err)
	}
	current, err := s.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeStorage, err)
	}

	out := make([]SceneRecord, 0, len(scenes))
	for _, sc := range scenes {
		rec := SceneRecord{Scene: sc, Turns: counts[sc.ID], Current: sc.ID == current.ID, Facts: []string{}}
		facts, err := s.st.FactsInScene(ctx, campaignID, sc.ID)
		if err != nil {
			return nil, apperr.Wrap(apperr.CodeStorage, err)
		}
		for _, f := range facts {
			rec.Facts = append(rec.Facts, f.Text)
		}
		out = append(out, rec)
	}
	return out, nil
}

// chronicle extracts and applies the record of one scene, returning what landed.
func (s *SessionService) chronicle(ctx context.Context, campaignID string, c store.Campaign, scene store.Scene) ([]string, error) {
	client := s.settings.koboldClient()
	if client == nil {
		return nil, nil
	}
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	// Only this scene's turns: the previous scene already has its own record. Asked for by
	// scene rather than filtered out of the recent ones by turn index, so a long scene cannot
	// be silently clipped by the limit on a campaign-wide read.
	turns, err := s.st.SceneTurns(ctx, campaignID, scene.ID, 100)
	if err != nil {
		return nil, err
	}

	transcript := make([]agents.Exchange, 0, len(turns))
	for _, t := range turns {
		transcript = append(transcript, agents.Exchange{Role: t.Role, Speaker: t.Speaker, Content: t.Content})
	}
	if len(transcript) == 0 {
		return nil, nil // nothing happened; nothing to remember
	}

	present := make([]string, 0, len(npcs))
	byName := map[string]string{strings.ToLower(pc.Name): pc.ID}
	// Only NPCs have goals and feelings to update. The player is a valid witness and can be
	// remembered, but writing npc_state for them would create a row nothing ever reads.
	isNPC := make(map[string]bool, len(npcs))
	for _, n := range npcs {
		present = append(present, n.Name)
		byName[strings.ToLower(n.Name)] = n.ID
		isNPC[n.ID] = true
	}

	// What is already on a clock, by name. KnownPlaces' argument and more sharply: a threat is
	// by definition still looming, so a model asked at every close whether anything is coming
	// will answer with the same one every time.
	comingNames := []string{}
	if coming, err := s.st.Threats(ctx, campaignID); err == nil {
		for _, t := range coming {
			if t.Looming() {
				comingNames = append(comingNames, t.Name)
			}
		}
	}

	// The map the campaign already holds, so the tavern is proposed once rather than at
	// every scene end that happens in it.
	knownPlaces := []string{}
	if places, err := s.st.Places(ctx, campaignID); err == nil {
		for _, p := range places {
			knownPlaces = append(knownPlaces, p.Name)
		}
	}
	// Open objectives only, offered as handles. A finished quest cannot be advanced and an
	// abandoned one should not be.
	open := []agents.OpenObjective{}
	if objectives, err := s.st.OpenObjectives(ctx, campaignID, pc.ID); err == nil {
		for _, o := range objectives {
			open = append(open, agents.OpenObjective{ID: o.ID, Title: o.Title, Progress: o.Progress})
		}
	}

	ch, err := agents.NewChronicler(client).Extract(ctx, agents.ChronicleInput{
		NarrativeLang: c.NarrativeLang,
		PlayerName:    pc.Name,
		Present:       present,
		Transcript:    transcript,
		KnownPlaces:   knownPlaces,
		// The PLACE catalog, so a proposed room can carry what the scene showed. Never the
		// condition one: a `wounded` tavern would hold an until-healed tag no healing path
		// reaches. Enumerated into the grammar, so an invented slug is unemittable.
		PlaceVocabulary: rules.PlaceConditionSlugs(),
		// Names only, so the pass proposes a monster once rather than at every close from
		// then on. How close each one is stays out deliberately: the question here is
		// "is this already known", and a chronicler shown a clock would write towards it.
		Coming:     comingNames,
		Objectives: open,
	})
	if err != nil {
		// A pass that produced nothing is exactly the one worth diagnosing, so it is logged
		// too. Recording only successes made the audit trail useless in the one case it
		// existed for.
		_ = s.st.LogChronicle(ctx, campaignID, c.TurnCounter, "", "FAILED: "+err.Error())
		return nil, err
	}

	applied := s.applyChronicle(ctx, campaignID, c, scene, ch, byName, isNPC)
	applied = append(applied, s.checkCanon(ctx, campaignID, c, ch)...)

	// The audit trail records what was proposed alongside what actually landed. Without it a
	// bad pass is undiagnosable: a corrupted campaign and no way to tell which pass did it.
	appliedJSON, _ := json.Marshal(applied)
	_ = s.st.LogChronicle(ctx, campaignID, c.TurnCounter, ch.Raw, string(appliedJSON))
	s.emit(EventChronicle, strings.Join(applied, "; "))
	return applied, nil
}

// checkCanon weighs the scene's new facts against authored world rules and records any
// contradiction for review.
//
// Never blocks and never rewrites: a checker that cites canon will sometimes flag a
// legitimate development, so the player decides what to do about it.
func (s *SessionService) checkCanon(ctx context.Context, campaignID string, c store.Campaign, ch agents.Chronicle) []string {
	client := s.settings.koboldClient()
	if client == nil || len(ch.Facts) == 0 {
		return nil
	}
	worldRules, err := s.st.WorldRules(ctx, campaignID)
	if err != nil {
		return nil
	}

	rules := make([]agents.CanonRule, 0, len(worldRules))
	for _, r := range worldRules {
		if r.Active {
			rules = append(rules, agents.CanonRule{ID: r.ID, Text: r.Text})
		}
	}
	facts := make([]string, 0, len(ch.Facts))
	for _, f := range ch.Facts {
		facts = append(facts, f.Text)
	}

	var out []string
	for _, pr := range agents.NewPlotCheck(client).Check(ctx, agents.PlotCheckInput{
		NarrativeLang: c.NarrativeLang, Rules: rules, NewFacts: facts, Summary: ch.Summary,
	}) {
		if _, err := s.st.AddContradiction(ctx, store.Contradiction{
			CampaignID: campaignID, RuleID: pr.Rule, Detail: pr.Detail, AtTurn: c.TurnCounter,
		}); err == nil {
			out = append(out, "flagged: "+pr.Detail)
		}
	}
	return out
}

// applyChronicle writes the extraction to the store, returning a readable account of what
// landed and what was refused.
func (s *SessionService) applyChronicle(
	ctx context.Context, campaignID string, c store.Campaign, scene store.Scene,
	ch agents.Chronicle, byName map[string]string, isNPC map[string]bool,
) []string {
	var applied []string
	id := func(name string) (string, bool) {
		v, ok := byName[strings.ToLower(strings.TrimSpace(name))]
		return v, ok
	}

	// The scene row carries the title and summary for the journal; the summaries table carries
	// the same text keyed by turn range, which is the shape prompt assembly reads. Two readers
	// with genuinely different needs, so both are written rather than one derived from the other.
	if ch.Title != "" || ch.Summary != "" {
		if err := s.st.SetSceneRecord(ctx, scene.ID, ch.Title, ch.Summary); err == nil && ch.Title != "" {
			applied = append(applied, "titled: "+ch.Title)
		}
	}

	if ch.Summary != "" {
		if _, err := s.st.AddSummary(ctx, store.Summary{
			CampaignID: campaignID, Level: store.LevelScene,
			CoversFrom: scene.StartedTurn, CoversTo: c.TurnCounter, Text: ch.Summary,
		}); err == nil {
			applied = append(applied, "summary")
		}
	}

	for _, f := range ch.Facts {
		witnesses := make([]string, 0, len(f.Witnesses))
		for _, w := range f.Witnesses {
			if entityID, ok := id(w); ok {
				witnesses = append(witnesses, entityID)
			}
		}
		if len(witnesses) == 0 {
			continue
		}
		if _, err := s.st.AddFact(ctx, store.Fact{
			CampaignID: campaignID, Text: f.Text, SceneID: scene.ID,
			CreatedTurn: c.TurnCounter, Salience: f.Salience, Witnesses: witnesses,
		}); err == nil {
			applied = append(applied, "fact: "+f.Text)
		}
	}

	for _, e := range ch.Episodes {
		entityID, ok := id(e.Entity)
		if !ok {
			continue
		}
		if _, err := s.st.AddEpisode(ctx, store.Episode{
			CampaignID: campaignID, EntityID: entityID, Text: e.Text,
			Salience: e.Salience, CreatedTurn: c.TurnCounter,
		}); err == nil {
			applied = append(applied, "episode for "+e.Entity)
		}
	}

	for _, u := range ch.Updates {
		entityID, ok := id(u.Entity)
		// Measured: the chronicler proposed a goal update for the player character. The reason
		// for skipping it has changed and the skip has not. The player now DOES have goals —
		// a long-term drive, authored on the sheet, which the Narrator reads — so this is no
		// longer a write nobody reads. It is a write nobody asked for: the player's ambitions
		// are theirs to state, and a pass that rewrote them unattended at scene end would be
		// the game deciding what its player wants.
		if !ok || !isNPC[entityID] {
			continue
		}
		state, err := s.st.NPCState(ctx, entityID)
		if err != nil {
			continue
		}
		// The agent capped the delta; the store clamps the absolute value.
		state.Disposition += u.DispositionDelta
		if u.Reason != "" {
			state.DispositionReason = u.Reason
		}
		if u.ShortTermGoal != "" {
			state.ShortTermGoal = u.ShortTermGoal
		}
		if u.GoalStatus != "" {
			state.GoalStatus = u.GoalStatus
		}
		if err := s.st.SetNPCState(ctx, state); err == nil {
			applied = append(applied, "updated "+u.Entity)
		}
	}

	applied = append(applied, s.proposeFromChronicle(ctx, campaignID, c, ch)...)

	for _, r := range ch.Rejected {
		applied = append(applied, "REJECTED "+r)
	}
	return applied
}

// proposeFromChronicle turns the scene's places, items and objectives into things the player
// can rule on.
//
// Nothing here creates a place or an item. They go to `proposals`, which is the whole point of
// the spine: an agent writes a proposal and only a player turns one into a row. Objectives are
// the one exception, and only halfway — a nudge to progress or a "stuck" is applied, because
// both are reversible in a click, while achieved and abandoned are downgraded to proposals.
func (s *SessionService) proposeFromChronicle(
	ctx context.Context, campaignID string, c store.Campaign, ch agents.Chronicle,
) []string {
	var applied []string

	propose := func(kind, payload, reason string) bool {
		_, err := s.st.AddProposal(ctx, campaignID, store.NewProposal{
			Kind: kind, Payload: payload, Source: store.SourceChronicler,
			AtTurn: c.TurnCounter, Reason: reason,
		})
		return err == nil
	}

	for _, place := range ch.Places {
		payload, err := json.Marshal(map[string]any{
			"name": place.Name, "description": place.Description,
			"conditions": place.Conditions,
		})
		if err != nil {
			continue
		}
		if propose(store.ProposalPlace, string(payload), "the scene happened here") {
			applied = append(applied, "proposed place: "+place.Name)
		}
	}

	for _, item := range ch.Items {
		payload, err := json.Marshal(map[string]any{
			"name": item.Item, "holder": item.Holder, "lost": item.Lost,
		})
		if err != nil {
			continue
		}
		reason := item.Holder + " has it now"
		if item.Lost {
			reason = item.Holder + " lost it"
		}
		if propose(store.ProposalItem, string(payload), reason) {
			applied = append(applied, "proposed item: "+item.Item)
		}
	}

	for _, threat := range ch.Threats {
		payload, err := json.Marshal(map[string]string{
			"name": threat.Name, "detail": threat.Detail,
		})
		if err != nil {
			continue
		}
		if propose(store.ProposalThreat, string(payload), "the scene pointed at this") {
			applied = append(applied, "proposed threat: "+threat.Name)
		}
	}

	for _, move := range ch.Objectives {
		objective, err := s.st.Objective(ctx, campaignID, move.ID)
		if err != nil {
			continue
		}
		if move.NeedsConfirming {
			payload, err := json.Marshal(map[string]any{
				"objectiveId": move.ID, "title": objective.Title, "status": move.Status,
			})
			if err != nil {
				continue
			}
			if propose(store.ProposalObjective, string(payload), move.Note) {
				applied = append(applied, "proposed "+move.Status+": "+objective.Title)
			}
			continue
		}

		proposed := fmt.Sprintf("move %+d status=%s", move.Move, move.Status)
		objective.Progress += move.Move
		if move.Status != "" {
			objective.Status = move.Status
		}
		if move.Note != "" {
			objective.NextStep = move.Note
		}
		if err := s.st.UpdateObjective(
			ctx, campaignID, objective, c.TurnCounter, store.MovedByChronicler, proposed,
		); err == nil {
			applied = append(applied, "moved objective: "+objective.Title)
		}
	}
	return applied
}

// resolveCheck runs a skill check: ask the agent which tags apply and what each band costs,
// roll, apply the winning branch, and return the readout for the Narrator.
//
// The agent commits to consequences for all three bands before the dice are rolled, so it
// states the stakes without knowing the result. Go owns the arithmetic and the state change.
// feelingsToward reports what the target thinks of the player and what their faction does.
//
// Both were declared on rules.Request from the first milestone and neither was ever set by the
// one caller that builds one, so a stranger, a friend and someone who hates you all rolled
// identically — and the readout, which exists to explain a roll, had nothing to explain.
//
// Best-effort: a missing row is a zero, which is the correct answer for someone nobody has
// feelings about.
func (s *SessionService) feelingsToward(
	ctx context.Context, campaignID, targetID string,
) (standing, disposition int) {
	if targetID == "" {
		return 0, 0
	}
	if state, err := s.st.NPCState(ctx, targetID); err == nil {
		disposition = state.Disposition
	}
	if factions, err := s.st.FactionsOf(ctx, campaignID, targetID); err == nil && len(factions) > 0 {
		// One membership's worth. Summing them would let a well-connected NPC carry three
		// standings into a single roll, which no other input to the dice can do.
		standing, _ = s.st.StandingWith(ctx, campaignID, factions[0].ID)
	}
	return standing, disposition
}

// checkResult is a resolved check: what to show the player, and what band it landed in.
//
// The band is separate from the readout rather than parsed back out of it. The Director's
// allowed moves are chosen from the band, and recovering a mechanical fact by reading a string
// built for human eyes is how that string becomes a format nobody can change.
type checkResult struct {
	Readout string
	// Aftermath is what the roll changed, rendered for the Narrator and stored on the turn.
	//
	// Separate from Readout because the two answer different questions and neither implies the
	// other: the readout is the arithmetic, this is the cost. The Narrator had only the first,
	// which is how a missed ambush produced a beat with no wound in it.
	Aftermath string
	Band      rules.Band
	// Detail is the same roll as a structure, for the screen. Never nil on a successful
	// check: a roll the player cannot take apart is a tag system they cannot see working.
	Detail *rules.Detail
}

func (s *SessionService) resolveCheck(
	ctx context.Context, campaignID string, c store.Campaign, pc store.Character,
	place store.Place, turns []store.Turn, absent map[string]bool, input string,
) (checkResult, error) {
	client := s.settings.koboldClient()
	if client == nil {
		return checkResult{}, apperr.New(apperr.CodeNoModel, "no model")
	}

	actorTags, err := s.st.EffectiveTags(ctx, campaignID, pc.ID)
	if err != nil {
		return checkResult{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	// Everything in the campaign that is not the player character is a potential target, and
	// everyone's gear counts: an armoured bandit is harder to hit whether the armour is a tag
	// somebody wrote or a coat they are wearing.
	byOwner, err := s.st.AllEffectiveTags(ctx, campaignID)
	if err != nil {
		return checkResult{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	delete(byOwner, pc.ID)
	// The cast, not the tag owners. Building this list from tags meant an NPC who had none
	// yet never appeared as a possible target — and an op owned by "target" is rejected when
	// there is no target, so a bandit could never take their FIRST wound. Every attack on
	// anyone unmarked silently did nothing.
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return checkResult{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	// Who is in THIS scene, not who the campaign has ever held. The prompt's heading has said
	// "Others present" since M0 and the list under it was the whole cast, so a guard the
	// player robbed three scenes ago was offered as a target every turn — and a line merely
	// RECOUNTING that robbery could be answered by rolling against him. An entity list is a
	// list of things that can be swung at, and somebody two districts away is not one.
	//
	// RailLimit rather than MaxPressures: the pressure block is a prompt budget for what four
	// people want, but this list decides what may be acted upon at all, and it must not be
	// narrower than the cast the rail is showing the player next to the text box.
	present := presentAmong(npcs, turns, absent, RailLimit)
	scene := make([]agents.SceneEntity, 0, len(present))
	for _, npc := range present {
		scene = append(scene, agents.SceneEntity{ID: npc.ID, Name: npc.Name, Tags: byOwner[npc.ID]})
	}

	// The room, as slugs and nothing else. It is deliberately NOT in `scene`: an entity list
	// is a list of things that can be swung at, and a referee offered "the Copper Kettle
	// (id: t3)" will target the building.
	placeSlugs := []string{}
	placeConditions, err := s.st.ActiveTags(ctx, campaignID, place.ID)
	if err != nil {
		return checkResult{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	for _, t := range placeConditions {
		placeSlugs = append(placeSlugs, t.Slug)
	}

	// What a roll may make true of the room, offered only when there is a room. A scene set
	// nowhere named has no row for a condition to attach to, so Resolve would reject the op —
	// and a prompt that invites an answer the engine then throws away is a prompt teaching the
	// model to waste tokens.
	placeVocabulary := []string{}
	if place.ID != "" {
		placeVocabulary = rules.PlaceConditionSlugs()
	}

	// What a roll may ruin. The player's things only, and the vocabulary comes with them — an
	// empty list removes both the handles from the grammar and the paragraph offering them, so
	// a character carrying nothing gets exactly the prompt this agent had before items existed.
	carried, handles := s.itemHandles(ctx, campaignID, pc.ID)
	itemVocabulary := []string{}
	if len(handles) > 0 {
		itemVocabulary = rules.ItemStateSlugs()
	}

	plan, err := agents.NewSkillCheck(client).Plan(ctx, agents.SkillCheckInput{
		NarrativeLang:   c.NarrativeLang,
		ActorName:       pc.Name,
		ActorID:         pc.ID,
		ActorTags:       actorTags,
		Scene:           scene,
		Vocabulary:      s.vocabulary(ctx, campaignID),
		PlaceConditions: placeSlugs,
		PlaceVocabulary: placeVocabulary,
		Items:           handles,
		ItemVocabulary:  itemVocabulary,
		PlayerInput:     input,
	})
	if err != nil {
		return checkResult{}, err
	}

	// The referee named someone the cast has never held — a character the Narrator introduced
	// in prose. Bring them into being now, so the blow has somewhere to land. They are marked
	// ephemeral and forgotten at scene end unless the story keeps them.
	//
	// Unless the cast DOES hold them and this scene does not. walkOn deduplicates by name, so
	// without this the narrowed list above buys nothing: the referee answers "the guard", no
	// handle matches, ProposedName says it is a usable name, and walkOn hands back the very
	// row that was left out of the prompt on purpose. An absent target resolves to none, which
	// is what an action on nobody in particular has always resolved to — the roll still
	// happens, and the consequences owned by "target" are dropped by resolveOps.
	if plan.Target == "" && plan.NewTarget != "" && !offstage(npcs, present, plan.NewTarget) {
		if walkOn, err := s.walkOn(ctx, campaignID, plan.NewTarget); err == nil {
			plan.Target = walkOn.ID
		}
	}

	// Whoever is actually attempting this. The referee names them and mostly names the player;
	// when it names somebody else — a healer asked to close a wound, a smith asked to mend a
	// blade — the roll becomes theirs, with their tags, and it can fail like any other.
	//
	// rules.Resolve has always supported this: the removed tactics code resolved every enemy
	// attack with the NPC as actor. Nothing in the turn loop ever built one, so an NPC could
	// be asked to do something and the only roll constructible was the player doing it to
	// themselves.
	// The player's own tags, kept before `actorTags` can be reassigned: the player is a
	// possible TARGET now, and byOwner has had them deleted from it.
	playerTags := actorTags

	actorID, actorName := pc.ID, pc.Name
	if npc, ok := findByID(npcs, plan.Actor); ok && plan.Actor != pc.ID {
		actorID, actorName = npc.ID, npc.Name
		// Their tags, not the player's — otherwise the healer rolls with the patient's wounds
		// counting against them, which is the wrong sign on the wrong person.
		actorTags = byOwner[npc.ID]
	}

	tagsOf := func(id string) []rules.Tag {
		if id == pc.ID {
			return playerTags
		}
		return byOwner[id]
	}

	target := &rules.Participant{ID: plan.Target, Tags: tagsOf(plan.Target)}
	if plan.Target == "" {
		target = nil // an action on nobody in particular, like forcing a door
	}

	riders, err := s.st.ActiveRiders(ctx, campaignID)
	if err != nil {
		return checkResult{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	// The room's conditions ride along as world rules rather than as tags on either
	// participant. On the actor they would be optional — the referee has to notice and name
	// them — and on both sides they cancel exactly, because a target's tags invert. Appended
	// after the authored riders so a place can never displace one.
	//
	// Which of them fire depends on plan.Kind, which the referee has just decided: a fire
	// hinders running and leaves the talking alone. See rules.PlaceRiders.
	riders = append(riders, rules.PlaceRiders(placeConditions)...)

	// How the target feels about the person acting on them. Skipped when the target IS the
	// player: the app models NPCs' feelings toward the player and not the reverse, so reading a
	// disposition row here would find none — and reading the player's standing with their own
	// faction would apply a modifier that means nothing.
	standing, disposition := 0, 0
	if plan.Target != pc.ID {
		standing, disposition = s.feelingsToward(ctx, campaignID, plan.Target)
	}

	res := rules.Resolve(rules.Request{
		Kind: plan.Kind, Seed: c.Seed, Turn: c.TurnCounter,
		Actor:       rules.Participant{ID: actorID, Tags: actorTags},
		Target:      target,
		ActorSlugs:  plan.ActorTags,
		TargetSlugs: plan.TargetTags,
		Standing:    standing,
		Disposition: disposition,
		// What `owner: "scene"` resolves to. Empty is the honest answer for a scene set
		// nowhere named, and resolveOps rejects the op rather than inventing an owner.
		PlaceID:      place.ID,
		Rules:        riders,
		Consequences: plan.Consequences(),
	})

	// LANDED, not proposed. A referee that answers `wounded` for somebody already wounded
	// proposes a change the store correctly ignores, and telling the Narrator about it would
	// have it write a fresh injury for a state that never moved.
	landed, err := s.st.ApplyEffects(ctx, campaignID, res.Effects, c.TurnCounter)
	if err != nil {
		return checkResult{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	// One check is one exchange. Clearing them here, after the effects land, is what makes an
	// exchange tag last exactly one: the ones just created survive, and whatever was earned
	// last turn has now been spent.
	if _, err := s.st.ExpireExchange(ctx, campaignID, c.TurnCounter); err != nil {
		return checkResult{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// The roll moved how the target feels, and this is where that lands.
	//
	// Guarded on the PLAYER being the one who acted, because the schema holds one feeling per
	// NPC and it is their feeling about the player: an NPC healing another NPC has nobody whose
	// row this could be. The reason is left alone deliberately — it is prose, it is rendered
	// into the target's own digest by memory.dispositionLine, and it would have to be written
	// in the campaign's narrative language, which is not something Go writes anywhere in this
	// app. The chronicler refreshes it at scene end; until then the standing explanation is
	// still the true one for most of the feeling.
	//
	// Best-effort, like the walk-on above it: a feeling that fails to move must not cost the
	// player the roll it came from.
	if res.DispositionShift != 0 && actorID == pc.ID && plan.Target != "" && plan.Target != pc.ID {
		_ = s.st.AdjustDisposition(ctx, plan.Target, res.DispositionShift, "")
	}
	// The target as a NAME. The referee answers with a handle, resolveTarget turns that into
	// a store id, and neither is a thing to show a player — least of all a walk-on's id, which
	// may not name anybody by the time the scene ends.
	targetName := ""
	switch {
	case plan.Target == "":
	case plan.Target == pc.ID:
		targetName = pc.Name
	default:
		if named, ok := findByID(npcs, plan.Target); ok {
			targetName = named.Name
		}
	}

	// The actor's name only when it was not the player, matching Detail.Actor's contract.
	rolledBy := ""
	if actorID != pc.ID {
		rolledBy = actorName
	}
	detail := rules.Describe(plan.Kind, rolledBy, targetName, res)
	return checkResult{
		Readout:   rules.Readout(res),
		Aftermath: agents.AftermathBlock(consequencesOf(landed, pc, npcs, place, carried, c.NarrativeLang)),
		Band:      res.Outcome.Band,
		Detail:    &detail,
	}, nil
}

// itemHandles picks the things a roll may ruin, and returns them beside the rows they came
// from so the aftermath can name what changed.
//
// Equipped first, then the rest, capped at agents.MaxItemHandles. What is in somebody's hands
// is what an attempt is most likely to damage, and the cap is a prompt budget on the shortest
// prompt in the app rather than a statement about how much anyone may carry.
//
// Money is excluded outright. A purse cannot be `blunt`, it grants nothing for a state to
// suppress, and offering it is one of four slots spent on the one kind of thing that has no
// mechanical surface at all.
//
// Best-effort: a failed read costs the referee the chance to break something this turn, which
// is not worth failing a player's turn over.
func (s *SessionService) itemHandles(
	ctx context.Context, campaignID, ownerID string,
) ([]store.Item, []agents.ItemHandle) {
	items, states := s.carriedBy(ctx, campaignID, ownerID, agents.MaxItemHandles)
	handles := make([]agents.ItemHandle, 0, len(items))
	for _, it := range items {
		handles = append(handles, agents.ItemHandle{ID: it.ID, Name: it.Name, States: states[it.ID]})
	}
	return items, handles
}

// gearBlock renders what the player has on them for a prose agent.
//
// A separate read from the referee's, on every narrated turn rather than only on a check —
// which is the point: the aftermath covers the beat a thing broke in, and this covers every
// beat after it, most of which have no roll in them at all. Two queries against ~5s of
// generation.
func (s *SessionService) gearBlock(ctx context.Context, campaignID string, pc store.Character) string {
	items, states := s.carriedBy(ctx, campaignID, pc.ID, agents.MaxGearShown)
	carried := make([]agents.CarriedItem, 0, len(items))
	for _, it := range items {
		carried = append(carried, agents.CarriedItem{Name: it.Name, States: states[it.ID]})
	}
	return agents.GearBlock(pc.Name, carried)
}

// wornBlock renders what an NPC is wearing and carrying, for their own prompt.
//
// The player's gearBlock is the same two reads against a different owner, and the two are kept
// apart only by which framing they end in — see agents.WornBlock, which asks for the thing
// agents.GearBlock forbids.
//
// Most calls find nothing. A walk-on is created with no item rows and stays that way unless
// somebody edits it, so this is two cheap queries that usually return empty against a ~4s
// generation, and it costs a turn nothing when the cast has no gear authored.
func (s *SessionService) wornBlock(ctx context.Context, campaignID string, npc store.Character) string {
	items, states := s.carriedBy(ctx, campaignID, npc.ID, agents.MaxGearShown)
	carried := make([]agents.CarriedItem, 0, len(items))
	for _, it := range items {
		carried = append(carried, agents.CarriedItem{Name: it.Name, States: states[it.ID]})
	}
	return agents.WornBlock(npc.Name, carried)
}

// carriedBy picks the things worth telling an agent about, with their states.
//
// Equipped first, then the rest, capped by the caller — what is in somebody's hands is both
// what a roll is most likely to ruin and what a beat is most likely to reach for. Money is
// excluded outright: a purse cannot be blunt, it grants nothing for a state to suppress, and
// naming it spends one of very few slots on the one kind of thing with no surface at all.
//
// Best-effort. A failed read costs the referee the chance to break something and the Narrator
// the chance to mention it, neither of which is worth failing a player's turn over.
func (s *SessionService) carriedBy(
	ctx context.Context, campaignID, ownerID string, limit int,
) ([]store.Item, map[string][]rules.Tag) {
	items, err := s.st.Items(ctx, campaignID, ownerID)
	if err != nil {
		return nil, nil
	}
	ordered := make([]store.Item, 0, len(items))
	for _, it := range items {
		if it.Kind != store.ItemMoney && it.Equipped {
			ordered = append(ordered, it)
		}
	}
	for _, it := range items {
		if it.Kind != store.ItemMoney && !it.Equipped {
			ordered = append(ordered, it)
		}
	}
	if len(ordered) > limit {
		ordered = ordered[:limit]
	}
	states, err := s.st.ItemStatesFor(ctx, campaignID, ordered)
	if err != nil {
		states = map[string][]rules.Tag{}
	}
	return ordered, states
}

// consequencesOf turns applied effects into something a prose agent can write from.
//
// Two jobs. Names, because an effect carries a store id and a prompt must never see one — and
// resolving them HERE rather than at read time is what keeps the line legible after a walk-on
// has been pruned, the same argument that put a speaker's name on a turn.
//
// And pairing. The wound ladder replaces rather than stacks, so `grazed → wounded` arrives as a
// remove and an add together; handing both over as separate facts would ask for a beat about
// somebody ceasing to be grazed AND becoming wounded, which is one event described as two and
// reads as a contradiction. An owner that gained something is therefore reported only on what
// they gained. A removal with no add beside it is a real event on its own — a condition lifted
// is worth a sentence — so it survives.
func consequencesOf(
	effects []rules.Effect, pc store.Character, npcs []store.Character,
	place store.Place, items []store.Item, lang string,
) []agents.Consequence {
	nameOf := func(id string) string {
		if id == pc.ID {
			return pc.Name
		}
		if npc, ok := findByID(npcs, id); ok {
			return npc.Name
		}
		// The room. Named here even though the referee that asked for it never saw the name —
		// the Narrator already has the place by name from PlaceBlock, and a beat told "is now
		// on fire" with nobody it is true of would attach the fire to a person.
		if place.ID != "" && id == place.ID {
			return place.Name
		}
		// A thing. Its own name rather than its owner's possessive, because an item name is
		// already a description — "a plain sword is now broken" reads, and "Kell's a plain
		// sword" does not. Without this branch a state the engine has committed to the
		// database reaches the prose by no route at all, which is the defect turns.effects
		// exists to fix, one owner kind later.
		for _, it := range items {
			if it.ID == id {
				return it.Name
			}
		}
		// Somebody the cast no longer holds. Nothing is invented to cover for them: a beat
		// told to describe a change to a person nobody can name would name one.
		return ""
	}
	// Which catalog explains a slug depends on whose it was, exactly as it does when the op is
	// normalized. Asking the condition catalog what `on-fire` means finds nothing, and the
	// answer would be "not good for them" by default — accidentally right, for the wrong
	// reason, and wrong the moment the room gains something that helps.
	meaning := func(ownerID, slug string) (label string, good bool) {
		if place.ID != "" && ownerID == place.ID {
			if c, ok := rules.CanonicalPlaceCondition(slug); ok {
				return rules.PlaceConditionLabel(slug, lang), c.Polarity > 0
			}
			return rules.PlaceConditionLabel(slug, lang), false
		}
		for _, it := range items {
			if it.ID == ownerID {
				// Every entry in that catalog is negative, so `good` is false either way — but
				// it is read from the catalog rather than hardcoded, because the day somebody
				// adds a positive one is the day a hardcoded false starts lying.
				c, ok := rules.CanonicalItemState(slug)
				return rules.ItemStateLabel(slug, lang), ok && c.Polarity > 0
			}
		}
		if c, ok := rules.Canonical(slug); ok {
			return rules.CanonicalLabel(slug, lang), c.Polarity > 0
		}
		return rules.CanonicalLabel(slug, lang), false
	}

	gained := map[string]bool{}
	for _, e := range effects {
		if e.Op == rules.OpAdd {
			gained[e.OwnerID] = true
		}
	}

	out := make([]agents.Consequence, 0, len(effects))
	for _, e := range effects {
		who := nameOf(e.OwnerID)
		if who == "" {
			continue
		}
		switch e.Op {
		case rules.OpAdd:
			out = append(out, agents.Consequence{Who: who, Label: e.Tag.Label, Good: e.Tag.Polarity > 0})
		case rules.OpRemove:
			if gained[e.OwnerID] {
				continue // the other half of a ladder step; the add says it better
			}
			// A remove carries no Tag, so the wording and the polarity both come from the
			// catalog — which is the authority on both anyway, and the only place a removed
			// tag's meaning still exists once the row is retired. An unknown slug falls back
			// to itself, which reads as a game term but is better than dropping the fact.
			label, good := meaning(e.OwnerID, e.Slug)
			out = append(out, agents.Consequence{
				Who: who, Label: label, Gone: true, Good: good,
			})
		}
	}
	return out
}

// walkOn returns the character of this name, creating them if the cast has none.
//
// Deduplicated by name because the two callers see the same road-thief differently: the
// referee is answering the player's "the bandit" while the router is answering "bandit", and
// creating one character per phrasing would fill a scene with strangers who are all the same
// person.
func (s *SessionService) walkOn(ctx context.Context, campaignID, name string) (store.Character, error) {
	npcs, err := s.st.NPCs(ctx, campaignID)
	if err != nil {
		return store.Character{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	for _, npc := range npcs {
		if agents.SameName(npc.Name, name) {
			return npc, nil
		}
	}
	if pc, err := s.st.PlayerCharacter(ctx, campaignID); err == nil && agents.SameName(pc.Name, name) {
		// The story does not get to invent a second version of the player.
		return store.Character{}, apperr.New(apperr.CodeInvalidInput, "that is the player")
	}

	walkOn, err := s.st.CreateWalkOn(ctx, campaignID, name)
	if err != nil {
		return store.Character{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	return walkOn, nil
}

// vocabulary is the campaign's condition slugs plus the built-in catalog, deduplicated.
// Passed to the agent so it reuses an existing slug rather than coining a synonym.
//
// The narrowing is store.TagVocabulary's, not this function's: all four catalogs are written
// into one `tags` table, and a referee offered `pitch-dark` for a person will eventually put
// it there. Nothing here may widen it back — a slug this list carries is one the referee can
// write onto a character, and NormalizeOp keeps an off-catalog slug rather than dropping it.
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

// findByID resolves a store id against the cast. Separate from findByName because ids are
// exact and names are not: matching a name forgives case and articles, and forgiving anything
// about an id would only mean matching the wrong character.
func findByID(npcs []store.Character, id string) (store.Character, bool) {
	if id == "" {
		return store.Character{}, false
	}
	for _, npc := range npcs {
		if npc.ID == id {
			return npc, true
		}
	}
	return store.Character{}, false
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
	tags, err := s.st.EffectiveTags(ctx, campaignID, npc.ID)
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
		// The rank is read per membership, so an NPC's digest can say "You are captain of the
		// Warriors of Winda" rather than the weaker "You belong to".
		memberRank, _ := s.st.RankIn(ctx, npc.ID, f.ID)
		mf = append(mf, memory.Faction{
			Name: f.Name, Tenets: tenets,
			Standing: f.Standing, StandingReason: f.StandingReason,
			Rank: memberRank,
		})
	}

	// What this NPC personally remembers, plus what they witnessed that bears on what the
	// player just said. Retrieval is witness-scoped, so an NPC who was not there gets
	// nothing back and cannot answer for it.
	episodes, _ := s.st.EpisodesFor(ctx, campaignID, npc.ID, 5)
	facts, _ := s.st.FactsKnownBy(ctx, campaignID, npc.ID, input, 5)

	me := make([]memory.Episode, 0, len(episodes))
	for _, e := range episodes {
		me = append(me, memory.Episode{Text: e.Text, Salience: e.Salience, Turn: e.CreatedTurn})
	}
	mfacts := make([]memory.Fact, 0, len(facts))
	for _, f := range facts {
		mfacts = append(mfacts, memory.Fact{Text: f.Text, Salience: f.Salience, Turn: f.CreatedTurn})
	}

	// Best-effort, like the player's: an NPC without their card is a thinner NPC, not a
	// failed turn.
	npcCard, _ := s.st.Card(ctx, npc.ID)

	digest, err := memory.Build(memory.DigestInput{
		Name:              npc.Name,
		PlayerName:        pc.Name,
		Persona:           npc.Persona,
		Voice:             npc.Voice,
		Card:              memoryCard(npcCard),
		LongTermGoal:      state.LongTermGoal,
		ShortTermGoal:     state.ShortTermGoal,
		GoalStatus:        state.GoalStatus,
		NextStep:          state.NextStep,
		Disposition:       state.Disposition,
		DispositionReason: state.DispositionReason,
		Tags:              tags,
		Factions:          mf,
		Episodes:          me,
		Facts:             mfacts,
		CurrentTurn:       c.TurnCounter,
	}, memory.DefaultBudget, nil)
	if err != nil {
		return agents.NPCInput{}, apperr.Wrap(apperr.CodeInternal, err)
	}

	return agents.NPCInput{
		NarrativeLang: c.NarrativeLang,
		Canon:         narratorIn.Canon,
		Digest:        digest.Text,
		Name:          npc.Name,
		PlayerName:    pc.Name,
		Gear:          s.wornBlock(ctx, campaignID, npc),
		History:       narratorIn.History,
		PlayerInput:   input,
	}, nil
}
