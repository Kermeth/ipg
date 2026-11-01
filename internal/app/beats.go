package app

import (
	"context"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/kobold"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// the Director's beat: which move the world may make, and who answers out loud.
//
// Split out of sessionservice.go, which had grown to 3547 lines. Nothing moved but the
// declarations themselves; SessionService is one type across these files and worldtick.go
// and rollup.go, exactly as CanonService and PlaceService are each spread over two.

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
	// Step is the plan step this beat advances, the zero value when it advances none — which
	// is most beats, and every beat of a scene with no plan.
	//
	// The whole row rather than its id, because the caller needs its intent for the audit log
	// and its id for the turn, and re-reading the plan to get from one to the other would be a
	// read against a plan that may since have been revised.
	Step store.Step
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
	allowed := agents.AllowedMovesFor(agents.BandKey(band, rolled), pacing, tc.Scene.Pace, tc.Campaign.Register)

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

	// The open steps whose actor is in the room, as handles. An empty list leaves both the
	// prompt and the grammar exactly as they were before plans existed, which is what keeps
	// every measurement in director_live_test.go standing.
	steps, byHandle := stepHandles(tc.Plan, tc.Present)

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
		Intent:        tc.Plan.Intent,
		Steps:         steps,
		Seed:          tc.Campaign.Seed,
		Turn:          tc.Campaign.TurnCounter,
	}, allowed)

	plan := beatPlan{Move: beat.Move, Speaker: beat.Speaker, Step: byHandle[beat.Step]}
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
		Content: text, Move: v.Move, PlanStep: v.Step,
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
	// One preparation of the line, asked once per candidate. MentionsPerson tries the whole
	// name and then every part of it, so the passage would otherwise be converted several
	// times over for each character in the room.
	hay := agents.NewHaystack(line)
	for _, npc := range present {
		if spoke[strings.ToLower(npc.Name)] {
			continue
		}
		if hay.MentionsPerson(npc.Name) {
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
	// Step is the plan step to file against this row, set only when Move is and for its reason.
	Step string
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
