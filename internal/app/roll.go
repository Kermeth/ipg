package app

import (
	"context"
	"encoding/json"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// a check that stops and asks, and the half of a beat that runs once it has been answered.
//
// Rolls used to be silent: the referee planned one, Go rolled it, and the player read the
// arithmetic afterwards in the roll box beside prose that had already been written. The dice
// were the least visible part of a dice game. They are a question now — the modifiers, the
// target, and what it would take to succeed, with a button under them.
//
// The thing that makes this possible is the oldest decision in the engine: the referee commits
// to a consequence for every band BEFORE the roll. So there is a real moment in every check
// where the stakes are fully known and the outcome is not, and that moment can be handed to
// the player without anything downstream being able to soften what happens next.
//
// It is NOT possible to implement this by blocking. session.Queue.Run holds its one slot for
// the whole of the job it is given and refuses rather than queues, so waiting for a click
// inside it would leave a campaign permanently busy the first time somebody closed the app
// with a question on screen. The turn is split instead, across two exported methods with a row
// between them, and the row is what survives a restart.

// beatOutcome is what a roll contributed to a beat, or the zero value for a beat with no dice
// in it.
//
// Everything here comes from a resolved check and nothing from the model that is about to
// narrate. It is passed rather than recomputed because the two callers reach it by different
// routes — Roll has just resolved one, Submit and Decline never had one — and the alternative
// is a nil *checkResult that every reader has to remember to test.
type beatOutcome struct {
	Rolled    bool
	Band      rules.Band
	Detail    *rules.Detail
	Readout   string
	Aftermath string
}

// refuseWhilePending stops anything that would write into a beat that is waiting on a roll.
//
// The queue cannot catch this: nothing is running, the slot is free, and by every measure the
// campaign is idle — which is exactly the trap. A second Submit would start a beat on top of
// an unfinished one; Retry would rewrite a reply that has not been written; EndScene would
// close a scene around a question still on screen. All of them already refuse with ERR_BUSY
// when a generation is in flight, for the same reason and with the same words in the UI.
//
// A read error is treated as nothing pending. The alternative is a campaign that cannot be
// played because one query failed, and every caller of this is about to do a great deal more
// reading anyway — the failure will surface there, with a better error than this one could
// give.
//
// A free function rather than a method because PlaceService.Travel needs it too, and it needs
// nothing but the store — errors.go's argument for codedStorageErr, one file over.
func refuseWhilePending(ctx context.Context, st *store.Store, campaignID string) error {
	if _, pending, err := st.PendingCheck(ctx, campaignID); err == nil && pending {
		return apperr.New(apperr.CodePendingRoll, "a roll is waiting to be made")
	}
	return nil
}

// Pending is the check this campaign is waiting on, if any.
//
// Returned as data rather than as an error, ConnectionStatus's rule: a campaign waiting for a
// roll is a state the UI renders, not a fault. It rides on PlayView too, which is what
// restores the panel after a restart; this exists for the frontend to ask directly after it
// has been told something changed.
func (s *SessionService) Pending(ctx context.Context, campaignID string) (store.PendingCheck, error) {
	p, _, err := s.st.PendingCheck(ctx, campaignID)
	if err != nil {
		return store.PendingCheck{}, codedStorageErr(err)
	}
	return p, nil
}

// Roll answers the question: throw the dice the player was shown the odds for, apply what
// they made true, and finish the beat.
//
// No model is consulted about the outcome. Everything that decides it was decided before the
// player was asked — which band each consequence belongs to, who is attempting it, and which
// tags apply — and the dice themselves were fixed the moment the row was written, since they
// come from (seed, at_turn). Pressing the button cannot change the result and is not meant to:
// what is on offer is whether to go through with it, informed by arithmetic that used to be
// invisible until it was too late to matter.
func (s *SessionService) Roll(ctx context.Context, campaignID string) (store.Turn, error) {
	var narration store.Turn
	err := s.queueFor(campaignID).Run(ctx, func(runCtx context.Context) error {
		pending, ok, err := s.st.PendingCheck(runCtx, campaignID)
		if err != nil {
			return codedStorageErr(err)
		}
		if !ok {
			return apperr.New(apperr.CodeNothingToRetry, "no roll is waiting")
		}
		var plan agents.CheckPlan
		if err := json.Unmarshal([]byte(pending.PlanJSON), &plan); err != nil {
			// The stored plan is the only copy of a six-second generation and the only record
			// of what was pre-committed. If it will not parse there is nothing to roll for, so
			// the question is withdrawn rather than left on screen forever.
			_ = s.st.ClearPendingCheck(runCtx, campaignID)
			s.emitPending(campaignID, false)
			return apperr.Wrap(apperr.CodeInternal, err)
		}

		tc, err := s.buildInput(runCtx, campaignID, pending.Input)
		if err != nil {
			return err
		}
		dropAnsweredLine(&tc)

		// Built from the same function, the same plan and the same turn index as the preview
		// the player is looking at. That is the whole guarantee: nothing here re-decides
		// anything, it only reaches the roll the question was asked about.
		// The player is the attempter on every pending check: the world's dice are never
		// two-phased, because a Roll button with no decision behind it is a click. So this is
		// the same unpinned attempt askForRoll built, rebuilt from the row.
		att := attempt{Actor: tc.PC, Text: pending.Input}
		parts, err := s.checkRequest(runCtx, campaignID, tc.Campaign, tc.PC, tc.Place,
			tc.Cast, tc.Rail, plan, att, pending.AtTurn)
		if err != nil {
			return err
		}
		s.stage(campaignID, StageChecking)
		res, err := s.applyCheck(runCtx, campaignID, tc.Campaign, tc.PC, tc.Place, tc.Cast, plan, parts)
		if err != nil {
			return err
		}

		// Cleared before the beat is narrated, not after. Narration is a long streamed
		// generation that can be aborted, and a question that outlived the roll it was asking
		// about would be answerable a second time — the one way this design could apply a
		// consequence twice.
		if err := s.st.ClearPendingCheck(runCtx, campaignID); err != nil {
			return codedStorageErr(err)
		}
		s.emitPending(campaignID, false)
		s.emitRoll(res.Detail)

		narration, err = s.finishBeat(runCtx, campaignID, tc,
			agents.Decision{Kind: agents.KindSkillCheck}, beatOutcome{
				Rolled: true, Band: res.Band, Detail: res.Detail,
				Readout: res.Readout, Aftermath: res.Aftermath,
			})
		return err
	})
	return narration, err
}

// Decline withdraws from a check: no dice, no consequences, and a beat that says so.
//
// This is a narrative act rather than a cancel. The player's line is already in the transcript
// and the world has been standing still since they typed it, so the honest thing is a beat in
// which the character does not go through with it — the Director presses with whatever move
// the pacing rule allows, and the scene moves on. Nothing is applied, because nothing was
// rolled: the pre-committed consequences belonged to bands that never came up.
//
// It is also the abort path for a pending check, and the distinction matters in the UI's
// words. Queue.Abort cancels a generation that is running; there is no generation here, only
// an unanswered question, and the way to stop asking it is to answer it this way.
func (s *SessionService) Decline(ctx context.Context, campaignID string) (store.Turn, error) {
	var narration store.Turn
	err := s.queueFor(campaignID).Run(ctx, func(runCtx context.Context) error {
		pending, ok, err := s.st.PendingCheck(runCtx, campaignID)
		if err != nil {
			return codedStorageErr(err)
		}
		if !ok {
			return apperr.New(apperr.CodeNothingToRetry, "no roll is waiting")
		}
		tc, err := s.buildInput(runCtx, campaignID, pending.Input)
		if err != nil {
			return err
		}
		dropAnsweredLine(&tc)

		if err := s.st.ClearPendingCheck(runCtx, campaignID); err != nil {
			return codedStorageErr(err)
		}
		s.emitPending(campaignID, false)
		// The roll box is cleared explicitly. The player has been looking at a preview, and a
		// beat arriving underneath it while it stayed on screen would read as the roll having
		// been made after all.
		s.emitRoll(nil)

		// Narrated as an ordinary beat with no dice in it, which is exactly what it is. The
		// Director is free to make a hard move here — that path is guarded on !rolled and this
		// beat did not roll — so backing out of something can still cost, which is right.
		narration, err = s.finishBeat(runCtx, campaignID, tc,
			agents.Decision{Kind: agents.KindNarrate}, beatOutcome{})
		return err
	})
	return narration, err
}

// dropAnsweredLine takes the player's line out of the history, because it is passed separately.
//
// Submit records what the player typed BEFORE generating anything, so that an aborted turn
// still leaves it in the transcript. That was free while a turn was one call: buildInput ran
// first and the history it read did not contain the line yet. A check that stops and asks
// breaks the ordering — the second half builds its input long after the line was written — so
// without this the Narrator is handed it twice, once as history and once as the thing being
// attempted, and writes as though the player said it twice.
//
// Retry has the same problem for the same reason and solves it the same way; see the comment
// on its own trim, which is the more general version of this one.
func dropAnsweredLine(tc *turnContext) {
	if n := len(tc.Turns); n > 0 && tc.Turns[n-1].Role == store.RolePlayer {
		if h := len(tc.In.History); h > 0 {
			tc.In.History = tc.In.History[:h-1]
		}
		tc.Turns = tc.Turns[:n-1]
	}
}

// emitPending tells the play screen whether this campaign is waiting on a roll.
//
// A struct carrying the campaign id rather than a bare bool, for the reason turn.state and
// turn.stage are structs: one queue set serves every campaign, so an event with no campaign on
// it broadcasts — and a roll prompt appearing on a play screen that was not waiting for
// anything is the same defect as "Thinking…" appearing there.
func (s *SessionService) emitPending(campaignID string, pending bool) {
	s.emit(EventPending, TurnPending{CampaignID: campaignID, Pending: pending})
}

// finishBeat is everything after the dice: who answers, what they say, and what it costs.
//
// Reached three ways — a turn with no check in it, a roll the player made, and a check they
// withdrew from — and it must not be able to tell them apart beyond what beatOutcome carries.
// That is the point of it being one function: the Director, the pacing rule, the voices and
// the wayfinder are the same on every beat, and the alternative was three copies of them
// drifting from each other one fix at a time.
func (s *SessionService) finishBeat(
	ctx context.Context, campaignID string, tc turnContext,
	decision agents.Decision, roll beatOutcome,
) (store.Turn, error) {
	var narration store.Turn
	in, scene, c, pc := tc.In, tc.Scene, tc.Campaign, tc.PC
	npcs, present := tc.Cast, tc.Rail

	in.Outcome, in.Aftermath = roll.Readout, roll.Aftermath
	if roll.Rolled {
		// The band travels beside the readout rather than inside it. As one token at the end
		// of the arithmetic it was measurably not read: a MISS came back as a landed hit four
		// times in five.
		in.Band = roll.Band.String()
		if roll.Detail != nil {
			in.Actor, in.Target = roll.Detail.Actor, roll.Detail.Target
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
			if created, err := s.walkOn(ctx, campaignID, decision.NewTarget); err == nil {
				npcs = append(npcs, created)
				decision.Target = created.Name
			}
		}
		if npc, ok := findByName(npcs, decision.Target); ok {
			if built, buildErr := s.npcInput(ctx, campaignID, c, pc, npc, in, tc.In.PlayerInput); buildErr == nil {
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
		client := s.settings.koboldClient()
		if client == nil {
			return narration, apperr.New(apperr.CodeNoModel, "no KoboldCpp endpoint configured")
		}
		plan = s.direct(ctx, client, &in, tc, roll.Band, roll.Rolled, voiceSlots(tc.Turns) > 0)
	}
	// The world's own dice.
	//
	// Between the Director and the prose, which is the only place it can go: the step comes off
	// the Director's answer, and the narration has to be told the verdict. It fills exactly the
	// fields a player's check fills, so nothing downstream needs a branch — agents.OutcomeBlock
	// already names who was spared, and rules.Detail.Actor is already "empty when it was the
	// player", so the roll box shows the guard's dice with the guard's name on them.
	//
	// Best-effort, and silent. Everything up to here is written and shown; a world that failed
	// to roll is a beat where the world did not press, which is an ordinary beat.
	if att, ok := initiativeFrom(plan.Step, present, roll.Rolled); ok {
		if res, err := s.rollFor(ctx, campaignID, tc, att); err == nil {
			in.Outcome, in.Aftermath = res.Readout, res.Aftermath
			in.Band = res.Band.String()
			if res.Detail != nil {
				in.Actor, in.Target = res.Detail.Actor, res.Detail.Target
			}
			roll = beatOutcome{
				Rolled: true, Band: res.Band, Detail: res.Detail,
				Readout: res.Readout, Aftermath: res.Aftermath,
			}
			s.emitRoll(res.Detail)
		}
	}

	// The move is stored on the turn that ENACTS it. A voiced move is made by the
	// character, so putting its slug on the narration would tell the pacing rule the world
	// pressed in a paragraph where nothing pressed at all.
	move := plan.Move
	if plan.NPCBeat != "" {
		move = ""
	}

	s.stage(campaignID, StageNarrating)
	text, err := s.generate(ctx, campaignID, in, npcIn)
	if err != nil {
		// Keep whatever streamed before an abort: half a paragraph the player already
		// read must not vanish from the transcript.
		if text != "" {
			narration, _ = s.st.AppendTurn(ctx, store.TurnDraft{
				CampaignID: campaignID, SceneID: scene.ID,
				Role: speakerRole, Speaker: speakerName,
				Content: text, Outcome: in.Outcome, Effects: in.Aftermath,
				Move: move, PlanStep: stepOf(plan), Roll: roll.Detail,
			})
		}
		return narration, err
	}

	narration, err = s.st.AppendTurn(ctx, store.TurnDraft{
		CampaignID: campaignID, SceneID: scene.ID,
		Role: speakerRole, Speaker: speakerName,
		Content: text, Outcome: in.Outcome, Effects: in.Aftermath,
		Move: move, PlanStep: stepOf(plan), Roll: roll.Detail,
	})
	if err != nil {
		return narration, apperr.Wrap(apperr.CodeStorage, err)
	}

	// A hard move on a beat with no dice in it is allowed to cost something.
	//
	// Guarded on `!rolled`, and that guard is the whole design: on a check the referee has
	// already pre-committed a consequence for every band and applyCheck has already applied
	// it, so charging again here would make one missed roll cost twice for a reason nothing on
	// screen explains. What it fixes is the other case — a scene where nobody rolls, where the
	// world presses in prose and the sheet never moves. The move was chosen from a set Go
	// computed, and PatienceLimit is what let a hard one be chosen at all after three soft
	// beats. A withdrawn check reaches this too, which is correct: backing out is a beat with
	// no dice in it, and the world is entitled to press on one.
	//
	// After the narration rather than before it: the move's gloss is what drove the prose,
	// so the beat already describes this, and putting the tag on first would only mean the
	// aftermath block claiming the dice decided something they had no part in.
	if !roll.Rolled {
		if slug := agents.MoveCondition(move); slug != "" {
			s.applyMoveCost(ctx, campaignID, c, pc, slug)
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
		s.windThreat(ctx, campaignID, c.TurnCounter, 1, store.WoundByMove)
	}

	// What the beat did to the scene's plan. Free — no model is asked anything here: the
	// Director's answer IS the record, exactly as MoveWinds reads the catalog and winds a clock
	// off that same answer, and the absent-step sweep reads the cast this turn already loaded.
	//
	// After the narration for applyMoveCost's reason: the step's intent is part of what drove
	// the prose, and closing it before the beat exists would record an intention as carried out
	// by a paragraph that had not been written.
	if tc.Plan.ID != "" {
		s.advanceStep(ctx, campaignID, tc.Plan, plan.Step, c.TurnCounter)
		s.blockAbsentSteps(ctx, campaignID, tc.Plan, present, c.TurnCounter)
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
		first := spokenLine{
			Name: plan.Speaker, Beat: plan.NPCBeat, Move: moveOf(plan),
			// The step goes with the move, onto whichever row enacted it. On a voiced beat that
			// is this character's line, not the narration — stepOf returns empty there for
			// exactly this reason, and a step recorded on neither row would tell the replan
			// fuse the plan had stalled on the beat that carried it furthest.
			Step: voicedStepOf(plan), Happening: text,
		}
		if spoke, _ := s.voice(ctx, campaignID, c, pc, first, tc); spoke.ID != "" {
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
		narration = s.answerBack(ctx, campaignID, c, pc, tc, narration, text, used)
	}
	// Where the beat leaves them. Last, because it is a reading of prose that is already
	// written and shown: nothing else in the turn waits on it, and the extra second lands
	// after the player has everything to read.
	//
	// Only when the NARRATOR answered. An NPC's turn is a line they say, not an account
	// of the world, and their prompt forbids narrating it — so a place name in their
	// dialogue is somewhere they mentioned by definition.
	if npcIn == nil {
		client := s.settings.koboldClient()
		if client != nil {
			s.followPlace(ctx, client, campaignID, pc, scene, tc.Place, tc.In.PlayerInput, text)
		}
	}

	// And last of all, whether the scene has walked away from its plan far enough to be worth
	// rewriting it. followPlace's position and its argument: nothing else in the turn waits on
	// this, so the couple of seconds land after the player already has everything to read — and
	// like followPlace it asks the model nothing on the great majority of beats, because the
	// fuse in shouldReplan is read off rows.
	//
	// The transcript this reads is the one built at the top of the turn, so the beat just
	// written is not in it. That is correct rather than a bug: a plan advanced by THIS beat has
	// already been closed above, and shouldReplan is asking about the run of beats that led
	// here.
	if npcIn == nil && tc.Plan.ID != "" {
		s.replan(ctx, campaignID, tc, text)
	}
	return narration, nil
}

// stepOf is the id of the step a beat advanced, for the turn row.
//
// Empty when nothing was advanced, and empty when the move was VOICED — moveOf's rule and its
// reason. A voiced move is the character's to make, so the narration did not enact it, and a
// step filed against a paragraph that did not carry it would tell the replan fuse the plan is
// moving when it is not.
func stepOf(plan beatPlan) string {
	if plan.NPCBeat != "" {
		return ""
	}
	return plan.Step.ID
}

// voicedStepOf is stepOf's other half: the step id when the move was the character's to make.
//
// moveOf's shape exactly, and the two are separate functions for moveOf's reason — the pair has
// to be exhaustive and mutually exclusive, and one function with a flag is one call site away
// from putting the step on both rows.
func voicedStepOf(plan beatPlan) string {
	if plan.NPCBeat == "" {
		return ""
	}
	return plan.Step.ID
}

// rollFor runs a whole check for somebody who is not the player, start to finish.
//
// The world's half of a beat, and it is deliberately NOT two-phased: a Roll button on a guard's
// attempt is a click with no decision behind it. The player finds out what happened by reading
// the beat and the roll box, which is how they found out about every roll before checks learned
// to stop and ask.
//
// One model call, the referee's, at about six seconds. That is the whole cost of the feature on
// the beats it fires — the trigger came free off the Director's answer.
func (s *SessionService) rollFor(
	ctx context.Context, campaignID string, tc turnContext, att attempt,
) (checkResult, error) {
	s.stage(campaignID, StageChecking)
	plan, err := s.planCheck(ctx, campaignID, tc.Campaign, tc.PC, tc.Place, tc.Cast, tc.Rail, att)
	if err != nil {
		return checkResult{}, err
	}
	// The live counter, not a stored one: nothing is suspended here, so the turn the dice come
	// from is the turn they are thrown on.
	parts, err := s.checkRequest(ctx, campaignID, tc.Campaign, tc.PC, tc.Place,
		tc.Cast, tc.Rail, plan, att, tc.Campaign.TurnCounter)
	if err != nil {
		return checkResult{}, err
	}
	return s.applyCheck(ctx, campaignID, tc.Campaign, tc.PC, tc.Place, tc.Cast, plan, parts)
}
