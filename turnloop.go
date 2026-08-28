package main

import (
	"context"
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
