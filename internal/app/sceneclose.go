package app

import (
	"context"
	"slices"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/canon"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// ending a scene and raising the curtain on the next one.
//
// Split out of sessionservice.go, which had grown to 3547 lines. Nothing moved but the
// declarations themselves; SessionService is one type across these files and worldtick.go
// and rollup.go, exactly as CanonService and PlaceService are each spread over two.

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

	// Give whatever just landed a body, if it has none yet.
	//
	// BEFORE the opening, and that order is the whole point: openScene builds agents.Arrival,
	// and until this ran the only thing it had to build one from was a name and a line of prose.
	// Run after, the beat would introduce a monster the app knows nothing about and the
	// character would appear in the cast a scene late, having missed its own entrance.
	//
	// Its own queue slot rather than sharing the opening's, following tickWorldAtClose: the two
	// are separate generations with separate failure modes, and a body that could not be made
	// must still leave a scene that opens.
	s.embodyArrivalAtClose(ctx, campaignID, c)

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

	// And decide what the scene that just opened is FOR.
	//
	// AFTER the opening, which is the placement that makes it affordable: the opening streams,
	// so the player is reading a paragraph while this generates and the several seconds land
	// where they are already occupied. Before it, they would be dead silence at the worst
	// possible moment — the one point in the app where nothing at all is on screen.
	//
	// Its own queue slot and its own stage, following tickWorldAtClose and embodyArrivalAtClose
	// on both counts: separate generations with separate failure modes, and any long backend
	// step needs its own visible state or it reads as a hang.
	//
	// SILENT on failure, and nothing about it reaches SceneReport. That is tickWorldAtClose's
	// contract rather than the chronicler's, and the difference is what the player loses: a
	// scene that was not remembered is gone for good and they have to be told, whereas a scene
	// with no plan is exactly the game this was before plans existed. It does NOT retry itself
	// within the scene, unlike the arrival announcement: shouldReplan refuses a plan that does
	// not exist, deliberately, because the alternative is a generation every PlanCooldown beats
	// forever in any campaign whose model is unreachable. The retry is the next close.
	if client := s.settings.koboldClient(); client != nil {
		_ = s.queueFor(campaignID).Run(ctx, func(runCtx context.Context) error {
			s.stage(campaignID, StagePlanning)
			return s.planScene(runCtx, campaignID)
		})
	}

	view, err := s.View(ctx, campaignID)
	if err != nil {
		return SceneReport{}, err
	}
	report.View = view
	return report, nil
}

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

// openScene starts the next scene and has the Narrator set it up.
//
// CurrentScene creates the scene as a side effect of asking for it, which is what makes the
// opening land in the new scene rather than the one that just closed. The narration streams
// over the same event as any other, so the player watches the next scene arrive instead of
// waiting on a silent pause.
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
		arrival = s.arrivalOf(ctx, campaignID, pending)
	}

	err = agents.NewNarrator(client).Open(ctx, agents.OpeningInput{
		NarrativeLang: c.NarrativeLang,
		Register:      c.Register,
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
