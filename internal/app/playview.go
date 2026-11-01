package app

import (
	"context"
	"encoding/json"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// what the play screen reads: the whole campaign state in one call, the rail
// beside the prose, and the journal.
//
// Split out of sessionservice.go, which had grown to 3547 lines. Nothing moved but the
// declarations themselves; SessionService is one type across these files and worldtick.go
// and rollup.go, exactly as CanonService and PlaceService are each spread over two.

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
	// Pending is the roll this campaign is waiting on, not waiting when Waiting is false.
	//
	// It rides on the view rather than being fetched separately, which is Review's argument
	// verbatim: this screen already refreshes on precisely the schedule this changes on. It is
	// also what makes a pending check survive the app being closed — the row outlives the
	// process, so reopening the campaign restores the panel and the disabled composer instead
	// of stranding a six-second generation nobody can answer.
	Pending PendingView `json:"pending"`
	// Plan is what this scene is FOR, the zero value when it has none.
	Plan PlanView `json:"plan"`
}

// PlanView is the scene's intention, as much of it as the player is allowed to see.
//
// Which is the intent and what would end the scene, and NOT the steps. That withholding is the
// whole of the design here and it is TickReport.Events' argument: "three things happened while
// you were away" is a spoiler with the details filed off, and a rail listing "Sera Vane will
// name a price you cannot meet" is the same spoiler with none of them filed off at all. The
// player finds out what the world means to do by it happening to them.
//
// What the intent buys instead is the thing a scene has never had: a name for what it is about,
// so the player can tell a scene that is going somewhere from one that has run out. EndsWhen is
// a hint and never a trigger — scenes are ended by the player, and taking that away is the mode
// change this app keeps removing.
type PlanView struct {
	Intent   string `json:"intent"`
	EndsWhen string `json:"endsWhen"`
	// Spent and Total are how much of the plan the world has got through, as a count and
	// nothing more. It says the scene is moving without saying what moved — which is the same
	// line a threat's filled/segments already walks on this rail.
	Spent int `json:"spent"`
	Total int `json:"total"`
}

// PendingView is the question on screen: what is being attempted, against whom, and the
// arithmetic that will decide it.
//
// An assembled entry rather than the stored row, exactly as PlaceEntry and CastEntry are.
// The row carries the referee's plan and the preview as JSON strings, and handing those to
// Svelte would mean parsing them there — untyped, in the one panel whose whole promise is
// that the numbers on it are the numbers the engine will use. Parsed here, the bindings are
// typed and the modifiers are the same rules.Modifier the roll box already renders.
type PendingView struct {
	// Waiting is the question this whole struct answers, and it is a field rather than an
	// inference from an empty Kind: an action the referee could not classify is KindOther and
	// renders as nothing, which is not the same as no question at all.
	Waiting bool `json:"waiting"`
	// Said is what the player typed, so the panel can name what it is asking about.
	Said string `json:"said"`
	Kind string `json:"kind"`
	// ActorName is empty when the player is the one attempting it, matching Detail.Actor's
	// contract — the panel says "you" for itself and does not need to be told.
	ActorName  string `json:"actorName"`
	TargetName string `json:"targetName"`
	// Modifiers, Net and the thresholds are rules.Preview, flattened. Every one of them was
	// computed by the same function that will build the roll, at the same turn index, from the
	// same plan; see checkRequest.
	Modifiers   []rules.Modifier `json:"modifiers"`
	Net         int              `json:"net"`
	PartialFrom int              `json:"partialFrom"`
	FullFrom    int              `json:"fullFrom"`
}

// pendingView assembles the question, or reports that there is none.
//
// Best-effort throughout: a row whose stored JSON will not parse reports nothing pending
// rather than failing the view. That is the safe direction — the player sees a normal play
// screen and can carry on, and Roll clears the unreadable row itself when it hits the same
// failure — whereas a screen that will not load is a campaign nobody can reach at all.
func (s *SessionService) pendingView(
	ctx context.Context, campaignID string, cast []CastEntry,
) PendingView {
	row, ok, err := s.st.PendingCheck(ctx, campaignID)
	if err != nil || !ok {
		return PendingView{}
	}
	var plan agents.CheckPlan
	if err := json.Unmarshal([]byte(row.PlanJSON), &plan); err != nil {
		return PendingView{}
	}
	var preview rules.Preview
	if err := json.Unmarshal([]byte(row.PreviewJSON), &preview); err != nil {
		return PendingView{}
	}

	out := PendingView{
		Waiting: true, Said: row.Input, Kind: plan.Kind,
		Modifiers:   preview.Modifiers,
		Net:         preview.Net,
		PartialFrom: preview.PartialFrom,
		FullFrom:    preview.FullFrom,
	}
	if out.Modifiers == nil {
		out.Modifiers = []rules.Modifier{}
	}
	// Names, not ids. The referee answers in handles and the store speaks in ids, and neither
	// is a thing to put in front of somebody — least of all a walk-on's id, which may not name
	// anybody by the time the scene ends. Read off the cast the view has already built.
	for _, member := range cast {
		if member.ID == plan.Target {
			out.TargetName = member.Name
		}
		// The actor only when it is not the player, Detail.Actor's contract: the panel is
		// addressed to the player, so naming them as the actor of their own attempt is noise.
		if member.ID == plan.Actor && member.Kind != store.KindPC {
			out.ActorName = member.Name
		}
	}
	return out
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

// ConnectionState is a trimmed connection report for the play screen, so it can explain
// itself when no model is reachable instead of failing on submit.
type ConnectionState struct {
	Connected bool   `json:"connected"`
	Model     string `json:"model"`
	ErrorCode string `json:"errorCode"`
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

	// Cached, with a TTL — see SettingsService.healthTTL. This is read on every refresh the
	// play screen does, which is after every turn, retry, edit, delete, travel, presence
	// toggle and pace change, and Health is three HTTP round trips behind a 5s deadline. It
	// used to be paid in full every time, after the last token, where a pause reads as the
	// app still thinking.
	status := ConnectionState{}
	if info, err := s.settings.serverInfo(ctx); err != nil {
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
	cast := s.castOf(ctx, campaignID, scene.ID, turns)
	return PlayView{
		Campaign: c, Turns: turns, Scene: scene,
		State: string(s.queueFor(campaignID).State()), Status: status,
		Cast:  cast,
		Place: placeEntry(ctx, s.st, campaignID, place, names), KnownPlaces: known,
		Review: s.reviewCounts(ctx, campaignID), Paces: agents.ValidPaces(),
		Coming: s.comingThreats(ctx, campaignID), Pending: s.pendingView(ctx, campaignID, cast),
		Plan: s.planView(ctx, scene.ID),
	}, nil
}

// planView is what the rail may say about the scene's plan.
//
// Best-effort, like every other enrichment on this path: a plan that cannot be read costs the
// rail one line and must not cost the player the transcript.
func (s *SessionService) planView(ctx context.Context, sceneID string) PlanView {
	plan, ok, err := s.st.Plan(ctx, sceneID)
	if err != nil || !ok {
		return PlanView{}
	}
	out := PlanView{Intent: plan.Intent, EndsWhen: plan.EndsWhen, Total: len(plan.Steps)}
	for _, step := range plan.Steps {
		if !step.Open() {
			out.Spent++
		}
	}
	return out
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
	// One read for the whole cast, not one per character. This loop ran a query per NPC on
	// every View — after every turn, retry, edit, delete, travel, presence toggle and pace
	// change — serialized behind SetMaxOpenConns(1). Best-effort like the tags above it: a
	// failed read costs the rail its dispositions and must not cost the transcript.
	states, _ := s.st.AllNPCStates(ctx, campaignID)
	for _, npc := range npcs {
		entry := entryFor(npc)
		entry.Tags = byOwner[npc.ID]
		entry.Present = here[npc.ID]
		entry.SentOut = sentOut[npc.ID]
		state := store.StateOf(states, npc.ID)
		entry.Disposition = state.Disposition
		entry.DispositionReason = state.DispositionReason
		entry.ShortTermGoal = state.ShortTermGoal
		entry.NextStep = state.NextStep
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
