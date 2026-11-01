package app

import (
	"context"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/store"
)

// rewriting the last reply without re-running the turn behind it.
//
// Split out of sessionservice.go, which had grown to 3547 lines. Nothing moved but the
// declarations themselves; SessionService is one type across these files and worldtick.go
// and rollup.go, exactly as CanonService and PlaceService are each spread over two.

// Retry writes the last reply again, with the same dice.
//
// The outcome is reused verbatim from the stored turn rather than resolved afresh. That is
// not only so the numbers match: resolveCheck APPLIES its consequences as it runs, so a
// second pass would wound the same target twice. Nothing here rolls, and nothing here
// re-runs a check.
func (s *SessionService) Retry(ctx context.Context, campaignID string) (store.Turn, error) {
	// There is no reply to write again yet — the beat is waiting on a roll. Refused with its
	// own code rather than ERR_NOTHING_TO_RETRY, which would be true and useless: the player
	// would be told there is nothing there while a panel asking them to roll is on screen.
	// First, for Submit's reason: it is the state they can do something about.
	if err := refuseWhilePending(ctx, s.st, campaignID); err != nil {
		return store.Turn{}, err
	}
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
