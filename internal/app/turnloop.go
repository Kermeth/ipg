package app

import (
	"context"
	"encoding/json"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// one player turn, start to finish.
//
// Split out of sessionservice.go, which had grown to 3547 lines. Nothing moved but the
// declarations themselves; SessionService is one type across these files and worldtick.go
// and rollup.go, exactly as CanonService and PlaceService are each spread over two.

// Submit runs the first half of one turn: record the player's input, work out what kind of
// thing it is, and either finish the beat or STOP and ask for a roll.
//
// Narration streams over EventNarrationDelta rather than being returned, so the first words
// reach the screen while the rest is still generating — on local hardware that is the
// difference between a responsive game and a progress bar.
//
// addressee names a character the player is deliberately speaking to, and is empty when they
// are not. It overrides routing entirely rather than nudging it: the player pointing at
// someone is a fact, not a hint, and a classifier is not entitled to overrule it.
//
// A skill check ENDS this call. The referee has committed to consequences for all three bands
// before the dice — the oldest decision in this engine — so there is a real moment where the
// stakes are known and the outcome is not, and that is the moment the player is asked. What
// comes back is the turn they typed rather than a narration; the beat is finished by Roll or
// by Decline. See roll.go.
func (s *SessionService) Submit(ctx context.Context, campaignID, input, addressee string) (store.Turn, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return store.Turn{}, apperr.New(apperr.CodeInvalidInput, "empty input")
	}
	// A beat is already in flight, waiting on a question the player has not answered. Refused
	// for the reason a second Submit has always been refused while the queue is busy: two
	// half-finished beats in one transcript. The queue itself cannot catch this one — nothing
	// is running — which is why the check is here and in every other method that writes.
	//
	// BEFORE the model check, and deliberately. Both are true when the endpoint has gone away
	// mid-check, and of the two only this one describes something the player can act on: the
	// panel in front of them has a Withdraw button, and being told the model is unreachable
	// while looking at it explains nothing about why they cannot type.
	if err := refuseWhilePending(ctx, s.st, campaignID); err != nil {
		return store.Turn{}, err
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
		scene := tc.Scene

		// The player's turn is recorded before generation, so an aborted or failed
		// narration still leaves what they said in the transcript. It is also what makes a
		// pending check safe to abandon: the line survives whatever happens to the beat.
		if _, err := s.st.AppendTurn(runCtx, store.TurnDraft{
			CampaignID: campaignID, SceneID: scene.ID,
			Role: store.RolePlayer, Content: input,
		}); err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}

		// Route first so only the agents that are needed run. A sequential server makes
		// every avoidable call seconds of dead time.
		s.stage(campaignID, StageRouting)
		// Both read off turnContext rather than queried again. The router is told who is in
		// the room, not who the campaign has ever held: its prompt calls this list
		// "Characters present" and answers npc_talk against it, so the whole cast in there
		// means every name the player has ever met is somebody they can be routed into
		// talking to — including the one they just mentioned in the past tense.
		npcs, present := tc.Cast, tc.Rail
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

		if decision.Kind == agents.KindSkillCheck {
			s.stage(campaignID, StageChecking)
			asked, err := s.askForRoll(runCtx, campaignID, tc, input)
			if err == nil && asked {
				// The beat stops here. Everything the referee decided is on a row, the
				// player has the arithmetic in front of them, and the queue slot is
				// released — see roll.go for why this is a row and not a blocked goroutine.
				return nil
			}
			// A check that could not be planned must not sink the turn: fall through and
			// narrate, so the player gets prose rather than an error for an ordinary action.
			s.emitRoll(nil)
		}

		narration, err = s.finishBeat(runCtx, campaignID, tc, decision, beatOutcome{})
		return err
	})
	if err != nil {
		return narration, err
	}
	return narration, nil
}

// askForRoll plans a check and puts the question to the player.
//
// Reports whether the beat should stop. It stops on success and only on success: a referee
// that could not be reached, an answer that would not parse, or a request that could not be
// built all mean there is no question worth asking, and the caller narrates instead — which
// is exactly what a failed check has always done.
//
// The preview and the roll are built by the same function (checkRequest), at the same turn
// index, from the same plan. That is the guarantee the whole feature rests on: what the player
// is shown is what the dice will use.
func (s *SessionService) askForRoll(
	ctx context.Context, campaignID string, tc turnContext, input string,
) (bool, error) {
	// The player is attempting it and is not pinned: the referee may still hand the roll to
	// somebody else, which is what makes "close this wound for me" the healer's check.
	att := attempt{Actor: tc.PC, Text: input}

	plan, err := s.planCheck(ctx, campaignID, tc.Campaign, tc.PC, tc.Place, tc.Cast, tc.Rail, att)
	if err != nil {
		return false, err
	}
	// The turn index the dice will come from, fixed now. tc.Campaign was read before the
	// player's line was appended, so this is the counter as it stood when they typed — and it
	// is written down rather than re-read later, because anything appended while the question
	// is on screen would otherwise move the roll.
	atTurn := tc.Campaign.TurnCounter

	parts, err := s.checkRequest(ctx, campaignID, tc.Campaign, tc.PC, tc.Place, tc.Cast, tc.Rail, plan, att, atTurn)
	if err != nil {
		return false, err
	}
	planJSON, err := json.Marshal(plan)
	if err != nil {
		return false, apperr.Wrap(apperr.CodeInternal, err)
	}
	previewJSON, err := json.Marshal(rules.PreviewRoll(parts.Request))
	if err != nil {
		return false, apperr.Wrap(apperr.CodeInternal, err)
	}

	if _, err := s.st.SetPendingCheck(ctx, campaignID, store.NewPendingCheck{
		SceneID: tc.Scene.ID, AtTurn: atTurn, Input: input,
		PlanJSON: string(planJSON), PreviewJSON: string(previewJSON),
	}); err != nil {
		return false, apperr.Wrap(apperr.CodeStorage, err)
	}
	// No stage is emitted for the waiting itself. Every stage the screen renders is a caption
	// on a spinner, and there is no spinner here: the queue goes idle the moment this returns
	// and the panel with the question on it IS the state. A stage nothing can display is a
	// stage that lies to the next person who reads the list.
	s.emitPending(campaignID, true)
	return true, nil
}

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
