package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/dice"
	"ipg/internal/llm"
	"ipg/internal/preset"
	"ipg/internal/prompt"
	"ipg/internal/store"
	"ipg/internal/trace"
	"ipg/internal/world"
)

// NarratorID addresses the narrator explicitly in Send.
const NarratorID = "narrator"

// loadWindow is how many of the latest messages a turn loads.
const loadWindow = 400

// pickRecent is how many lines the speaker pick sees.
const pickRecent = 6

// errCut stops a stream when the reply starts writing for somebody else.
var errCut = errors.New("reply crossed into another speaker")

// scene is one generation's loaded state.
type scene struct {
	world   store.World
	sceneID string
	open    store.Scene
	player  store.Character
	cast    []store.Character // everyone, player included
	present []store.Character // present NPCs, in join order
	msgs    []store.Message   // the world's whole transcript
	// location is where the scene is, or nil; exits are the ways on from it.
	location *store.Location
	// here is the place's own name among all (labelled); inside names what it lies in, from the
	// nearest out, and insideAbout describes the nearest.
	here        string
	inside      []string
	insideAbout string
	exits       []prompt.Exit
	clock       world.Clock
	// states holds tracked state by character id; joined is the message counter each person
	// present joined the open scene at, for telling a position from before they left.
	states map[string]store.CharacterState
	joined map[string]int
	// windows are the memory extraction windows, for ghosting.
	windows []store.Window
	// Regeneration reads these alongside the restored trackers, before the
	// temporary undo is rolled back. Other turns read them in buildPlan.
	beforeReply *trackerContext
}

type trackerContext struct {
	notHere []string
	open    []prompt.ThreadRef
	rumour  *prompt.ThreadRef
}

func (s *ChatService) trackerContext(ctx context.Context, sc scene) *trackerContext {
	open, rumour := s.sceneThreads(ctx, sc)
	return &trackerContext{notHere: s.notHere(ctx, sc), open: open, rumour: rumour}
}

// Hooks belong to the player's journal. There is no witness list on a
// thread or its edits. NPCs instead learn from dialogue and witnessed events.
func (tc *trackerContext) threadsFor(actor string, player store.Character) string {
	switch actor {
	case "":
		return prompt.ThreadBlock(tc.open, tc.rumour, player.Name)
	case player.ID:
		return prompt.ThreadBlock(tc.open, nil, player.Name)
	default:
		return ""
	}
}

func (s *ChatService) load(ctx context.Context, worldID string) (scene, error) {
	var sc scene
	w, err := s.st.World(ctx, worldID)
	if err != nil {
		return sc, codedStorageErr(err)
	}
	sc.world = w
	if sc.player, err = ensurePlayer(ctx, s.st, worldID); err != nil {
		return sc, codedStorageErr(err)
	}
	open, err := s.st.OpenScene(ctx, worldID)
	if err != nil {
		return sc, codedStorageErr(err)
	}
	sc.sceneID = open.ID
	sc.open = open
	sc.clock = world.At(w.Clock, w.CalendarStart)
	if open.LocationID != "" {
		if l, err := s.st.Location(ctx, open.LocationID); err == nil {
			sc.location = &l
			locs, err := s.st.Locations(ctx, worldID)
			if err != nil {
				return sc, codedStorageErr(err)
			}
			conns, err := s.st.Connections(ctx, worldID)
			if err != nil {
				return sc, codedStorageErr(err)
			}
			sc.exits = exitsOf(open.LocationID, locs, conns)
			byID := map[string]store.Location{}
			for i, l := range labelled(locs) {
				byID[l.ID] = locs[i]
				if l.ID == open.LocationID {
					sc.here = l.Name
				}
			}
			for i, id := range store.PlaceTree(locs).Chain(open.LocationID) {
				if i > 0 {
					sc.inside = append(sc.inside, byID[id].Name)
				}
				if i == 1 {
					sc.insideAbout = clipText(byID[id].Description, maxContainerAbout)
				}
			}
		}
	}
	if sc.cast, err = s.st.Characters(ctx, worldID); err != nil {
		return sc, codedStorageErr(err)
	}
	ids, err := s.st.PresentIDs(ctx, open.ID)
	if err != nil {
		return sc, codedStorageErr(err)
	}
	for _, id := range ids {
		if c, ok := sc.find(id); ok && !c.IsPlayer {
			sc.present = append(sc.present, c)
		}
	}
	if sc.states, err = s.st.States(ctx, worldID); err != nil {
		return sc, codedStorageErr(err)
	}
	if sc.joined, err = s.st.Joined(ctx, open.ID); err != nil {
		return sc, codedStorageErr(err)
	}
	if sc.windows, err = s.st.Windows(ctx, worldID); err != nil {
		return sc, codedStorageErr(err)
	}
	// History spans scenes, but a turn reads only the latest loadWindow messages: far more than
	// a prompt holds, and the past beyond them reaches the model through memory. Work that
	// needs older messages (extraction, an edited old window) reads them from the store.
	if sc.msgs, err = s.st.LatestMessages(ctx, worldID, loadWindow); err != nil {
		return sc, codedStorageErr(err)
	}
	return sc, nil
}

func (sc scene) find(id string) (store.Character, bool) {
	for _, c := range sc.cast {
		if c.ID == id {
			return c, true
		}
	}
	return store.Character{}, false
}

// speaker is who writes the next message: a character, or the narrator when char is nil.
type speaker struct {
	char *store.Character
}

func (sp speaker) name() string {
	if sp.char == nil {
		return prompt.NarratorName
	}
	return sp.char.Name
}

func (sp speaker) id() string {
	if sp.char == nil {
		return ""
	}
	return sp.char.ID
}

func (sp speaker) role() string {
	if sp.char == nil {
		return store.RoleNarrator
	}
	return store.RoleCharacter
}

// Send posts the player's message (if any) and generates the reply.
//
// addressee picks who answers: a character id, NarratorID, or "" to let the app decide.
// Addressing a character who is not present brings them into the scene: the player talking to
// someone is the clearest signal there is that they are here. An empty text asks for a reply
// without saying anything, as in SillyTavern.
func (s *ChatService) Send(ctx context.Context, worldID, text, addressee string) (ChatView, error) {
	text = strings.TrimSpace(text)
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		sc, err := s.load(ctx, worldID)
		if err != nil {
			return err
		}
		var sp speaker
		if addressee != "" && addressee != NarratorID {
			c, ok := sc.find(addressee)
			if !ok || c.IsPlayer {
				return apperr.New(apperr.CodeNotFound, "no such character to address")
			}
			sp.char = &c
		}
		// The join takes the index of the line about to be posted. Keep them
		// together so a failed post cannot move a character or consume a roll.
		arriving := sp.char != nil && !isPresent(sc.present, addressee)
		err = s.st.Atomic(ctx, func(tx *store.Store) error {
			if err := tx.ClearPendingRoll(ctx, worldID); err != nil {
				return err
			}
			if arriving {
				if err := joinScene(ctx, tx, worldID, sc.open, addressee); err != nil {
					return err
				}
			}
			if text == "" {
				return nil
			}
			_, err := tx.AppendMessage(ctx, store.NewMessage{
				WorldID: worldID, SceneID: sc.sceneID, Role: store.RolePlayer,
				SpeakerID: sc.player.ID, SpeakerName: sc.player.Name, Swipes: []string{text},
			})
			return err
		})
		if err != nil {
			return codedStorageErr(err)
		}
		if text != "" || arriving {
			// Reload so the speaker pick sees the line it is judging.
			if sc, err = s.load(ctx, worldID); err != nil {
				return err
			}
		}
		// People the story has just reached in the lorebooks join the cast first; narrating an
		// arrival also reads the journey's pitch.
		seed := ""
		if p, ok := s.arrivalOf(ctx, sc); ok {
			seed = p.Pitch
		}
		if joined, err := s.castFromLore(ctx, sc, seed); err != nil {
			return err
		} else if len(joined) > 0 {
			if sc, err = s.load(ctx, worldID); err != nil {
				return err
			}
		}
		if addressee == "" {
			sp = s.chooseSpeaker(ctx, sc)
		}
		return s.reply(ctx, worldID, sp)
	})
	if err != nil {
		return ChatView{}, err
	}
	s.scheduleBackground(worldID)
	return s.View(ctx, worldID)
}

// chooseSpeaker resolves an automatic turn once the new line and cast are available.
func (s *ChatService) chooseSpeaker(ctx context.Context, sc scene) speaker {
	if len(sc.present) == 0 {
		return speaker{}
	}
	s.queue.stage(sc.world.ID, StagePicking)
	return s.pick(ctx, sc)
}

func isPresent(present []store.Character, id string) bool {
	for _, c := range present {
		if c.ID == id {
			return true
		}
	}
	return false
}

// pick asks the model who answers. Best-effort: any failure falls back to the narrator,
// because a turn must not fail over a one-second classification.
func (s *ChatService) pick(ctx context.Context, sc scene) speaker {
	client := s.settings.llmClient()
	if client == nil {
		return speaker{}
	}
	cands := make([]prompt.Character, len(sc.present))
	for i, c := range sc.present {
		cands[i] = toPromptChar(c)
	}
	lines := toLines(sc.msgs)
	if len(lines) > pickRecent {
		lines = lines[len(lines)-pickRecent:]
	}
	pin := prompt.PickInput{PlayerName: sc.player.Name, Candidates: cands, Recent: lines}
	req := prompt.BuildPick(pin)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	t := 0.0
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Pick,
		Messages:  req.Messages,
		MaxTokens: prompt.PickMaxTokens,
		Samplers:  llm.Samplers{Temperature: &t},
		Grammar:   req.Grammar,
	})
	if err != nil {
		return speaker{}
	}
	i := prompt.ParsePick(res.Text, req.Names)
	s.capture(capture.Record{Purpose: capture.Pick, WorldID: sc.world.ID, MsgIdx: lastIdx(sc.msgs),
		Messages: req.Messages, Grammar: req.Grammar}, pin, res.Text, i, nil)
	if i < 0 || i >= len(sc.present) {
		return speaker{} // the narrator is last in Names, or nothing matched
	}
	c := sc.present[i]
	return speaker{char: &c}
}

// reply generates a new message for sp and appends it.
func (s *ChatService) reply(ctx context.Context, worldID string, sp speaker) error {
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return err
	}
	req := genRequest{sc: sc, sp: sp, history: sc.msgs}
	if p, ok := s.arrivalOf(ctx, sc); ok && sp.char == nil {
		// The narrator's first words in a scene Travel began open it at the new place.
		req = genRequest{sc: sc, history: sc.msgs, mode: genSceneOpening, noRoll: true, hint: p.Pitch, elapsed: p.Elapsed}
	}
	res, err := s.generate(ctx, req)
	if res.text == "" && res.roll == nil {
		return err
	}
	m, werr := s.st.AppendMessage(keepCtx(ctx), store.NewMessage{
		WorldID: worldID, SceneID: sc.sceneID, Role: sp.role(),
		SpeakerID: sp.id(), SpeakerName: sp.name(), Swipes: []string{res.text}, Reasoning: res.reasoning,
	})
	if werr != nil {
		return codedStorageErr(werr)
	}
	if res.roll != nil && err == nil {
		return s.settleRoll(ctx, worldID, m.ID, sp, *res.roll)
	}
	return keepPartial(err)
}

// keepPartial treats a user abort as success once some text was kept.
func keepPartial(err error) error {
	if apperr.CodeOf(err) == apperr.CodeLLMAborted {
		return nil
	}
	return err
}

// keepCtx is the context a new reply is saved under. Stop cancels the job's own, and the words
// already on the screen would be lost with it.
func keepCtx(ctx context.Context) context.Context { return context.WithoutCancel(ctx) }

// Regenerate writes a new swipe for the last reply, by the same speaker. When the last message
// is the player's, it writes the reply they never got.
func (s *ChatService) Regenerate(ctx context.Context, worldID string) (ChatView, error) {
	err := s.queue.run(ctx, worldID, func(runCtx context.Context) error {
		msgs, err := s.st.LatestMessages(runCtx, worldID, 1)
		if err != nil {
			return codedStorageErr(err)
		}
		if len(msgs) == 0 {
			return apperr.New(apperr.CodeNothingToRetry, "empty scene")
		}
		last := msgs[0]
		if last.Role == store.RolePlayer || last.Role == store.RoleSystem {
			sc, err := s.load(runCtx, worldID)
			if err != nil {
				return err
			}
			return s.reply(runCtx, worldID, s.chooseSpeaker(runCtx, sc))
		}
		// Read the scene as it was before the reply, then release the
		// connection and keep the original world intact while streaming.
		var sc scene
		err = s.st.Preview(runCtx, func(tx *store.Store) error {
			local := ChatService{st: tx}
			if err := local.retrack(runCtx, last, &revisionChanges{}); err != nil {
				return err
			}
			var err error
			if sc, err = local.load(runCtx, worldID); err != nil {
				return err
			}
			sc.beforeReply = local.trackerContext(runCtx, sc)
			return nil
		})
		if err != nil {
			return codedStorageErr(err)
		}
		sp := s.speakerOf(sc, last)
		req := genRequest{sc: sc, sp: sp, history: sc.msgs[:len(sc.msgs)-1]}
		if isOpening(sc) {
			hint, _ := s.st.Setting(runCtx, openingHintKey(worldID), "")
			req = genRequest{sc: sc, mode: genOpening, noRoll: true, hint: hint}
		} else if p, ok := s.sceneOpeningOf(runCtx, sc); ok {
			// Regenerating a new scene's opening writes it again from the same pitch.
			req = genRequest{sc: sc, history: sc.msgs[:len(sc.msgs)-1], mode: genSceneOpening, noRoll: true,
				hint: p.Pitch, elapsed: p.Elapsed}
		}
		return s.generateRevision(ctx, runCtx, req, last)
	})
	if err != nil {
		return ChatView{}, err
	}
	s.scheduleBackground(worldID)
	return s.View(ctx, worldID)
}

// Continue extends the last reply where it stopped.
func (s *ChatService) Continue(ctx context.Context, worldID string) (ChatView, error) {
	err := s.queue.run(ctx, worldID, func(runCtx context.Context) error {
		sc, err := s.load(runCtx, worldID)
		if err != nil {
			return err
		}
		if len(sc.msgs) == 0 {
			return apperr.New(apperr.CodeNothingToRetry, "empty scene")
		}
		last := sc.msgs[len(sc.msgs)-1]
		if last.Role != store.RoleCharacter && last.Role != store.RoleNarrator {
			return apperr.New(apperr.CodeNothingToRetry, "last message is not a reply")
		}
		sp := s.speakerOf(sc, last)
		// A reply that already rolled may not ask again.
		rolled := strings.Contains(last.Content, dice.RollPrefix)
		req := genRequest{sc: sc, sp: sp, history: sc.msgs, mode: genContinue, noRoll: rolled}
		return s.generateRevision(ctx, runCtx, req, last)
	})
	if err != nil {
		return ChatView{}, err
	}
	s.scheduleBackground(worldID)
	return s.View(ctx, worldID)
}

// generateRevision stages a complete replacement, including any NPC roll, before
// changing the transcript. Stop cancels runCtx but still lets us save partial
// prose under the caller's context. A provider failure never replaces a reply.
func (s *ChatService) generateRevision(ctx, runCtx context.Context, req genRequest, last store.Message) error {
	res, err := s.generate(runCtx, req)
	if err != nil && (res.text == "" || keepPartial(err) != nil) {
		return err
	}
	text := res.text
	active := len(last.Swipes)
	swipes := slices.Clone(last.Swipes)
	if req.mode == genContinue {
		active = last.ActiveSwipe
		text = joinContinuation(last.Content, text)
		if res.formats {
			text = prompt.FormatProse(text)
		}
	} else {
		swipes = append(swipes, "")
	}
	var pending *store.PendingRoll
	if res.roll != nil && err == nil {
		sc := req.sc
		// Same index and seed, so regenerating never rerolls.
		if r := s.npcRoll(runCtx, sc, last.Idx, *res.roll); r != nil {
			msg := &sc.msgs[len(sc.msgs)-1]
			msg.Content = text
			msg.Content = withRollLine(text, r.LineIn(rollLanguage(sc.msgs, text, res.roll.Action)))
			text, err = s.narrateRoll(runCtx, sc, req.sp, msg.Content, resultNudge(*r))
			if keepPartial(err) != nil {
				return err
			}
		} else {
			p := pendingRoll(last, req.sp, *res.roll)
			pending = &p
		}
	}
	swipes[active] = text
	return s.revise(ctx, last, func(tx *store.Store) error {
		if _, err := tx.SetSwipes(ctx, last.ID, swipes, active); err != nil {
			return err
		}
		if req.mode != genContinue {
			if err := tx.SetReasoning(ctx, last.ID, res.reasoning); err != nil {
				return err
			}
		}
		if pending != nil {
			return tx.SetPendingRoll(ctx, *pending)
		}
		return nil
	})
}

// joinContinuation glues a continuation onto what it continues. Servers differ on whether a
// continuation starts with its own leading space, so one is added only when neither side has
// whitespace at the seam and the new text does not start with punctuation.
func joinContinuation(prev, more string) string {
	if prev == "" || more == "" {
		return prev + more
	}
	last := prev[len(prev)-1]
	first := more[0]
	if strings.ContainsRune(" \n\t", rune(last)) || strings.ContainsRune(" \n\t.,;:!?)'\"…—-", rune(first)) {
		return prev + more
	}
	return prev + " " + more
}

// speakerOf is who wrote a message, falling back to the narrator if they are gone.
func (s *ChatService) speakerOf(sc scene, m store.Message) speaker {
	if m.Role == store.RoleCharacter {
		if c, ok := sc.find(m.SpeakerID); ok {
			return speaker{char: &c}
		}
	}
	return speaker{}
}

// genMode says what a generation is for.
type genMode int

const (
	genReply genMode = iota
	genContinue
	genImpersonate
	// genOpening is the narrator's first message of a world, written over no history.
	genOpening
	// genSceneOpening is the narrator's opening of a scene NewScene began, over the history.
	genSceneOpening
)

// genRequest is one generation to build: who writes, over which history, and why. For a
// continuation, history includes the message being continued as its last entry.
type genRequest struct {
	sc      scene
	sp      speaker
	history []store.Message
	mode    genMode
	// noRoll strips roll markers instead of obeying them: after a roll, and when writing for
	// the player.
	noRoll bool
	// nudge, when set, replaces the preset's continue nudge (the roll result, for instance)
	// and forces nudge mode over prefill.
	nudge string
	// hint is the user's wish for an opening (genOpening), or the new scene's pitch
	// (genSceneOpening).
	hint string
	// elapsed is how much time passed before a new scene, written out (genSceneOpening).
	elapsed string
}

// genPlan is a built generation, ready to send or to preview.
type genPlan struct {
	out         prompt.Output
	chat        llm.ChatRequest
	contextSize int
	maxTokens   int
	// writer is whose name the reply is cleaned against: the speaker, or the player when
	// impersonating.
	writer string
	// ghosted counts history messages covered by memory or outside the speaker's scope.
	ghosted int
	memory  recallResult
	// formats says the preset asks for the *narration* / "dialogue" convention, so the
	// finished reply is normalised to it.
	formats bool
	// bans is what the generation avoids (see planBans).
	bans banPlan
}

// buildPlan assembles the prompt and request. The preview uses exactly this, so what it shows
// is what would be sent.
func (s *ChatService) buildPlan(ctx context.Context, req genRequest) genPlan {
	ps := loadActivePreset(ctx, s.st)
	info, _ := s.settings.serverInfo(ctx)
	ctxSize := ps.Samplers.ContextSize
	if ctxSize <= 0 {
		ctxSize = info.MaxContext
	}
	if ctxSize <= 0 {
		ctxSize = preset.DefaultContext
	}
	maxTokens := ps.Samplers.MaxTokens
	if maxTokens <= 0 {
		maxTokens = preset.DefaultMaxTokens
	}

	// If memory is unavailable, the scope still protects unwitnessed dialogue.
	scope, _ := s.scopeFor(ctx, req.sc, req.sp, req.mode)
	visible := scope.history(req.history)
	history := req.history
	in := prompt.Input{
		Preset:           ps,
		WorldName:        req.sc.world.Name,
		WorldDescription: req.sc.world.Description,
		WorldRules:       req.sc.world.Rules,
		Player:           toPromptChar(req.sc.player),
		ContextSize:      ctxSize,
		MaxTokens:        maxTokens,
		Now:              req.sc.clock.String(),
		// Off KoboldCpp the request ends on a user turn: Gemini, for one, refuses a
		// continuation or a roll's outcome that ends on the speaker's own line.
		EndOnUser: !info.Kobold,
	}
	// During impersonation sp is the previous speaker for card macros, but
	// the character whose knowledge matters is the player.
	actor := req.sp.id()
	if req.mode == genImpersonate {
		actor = req.sc.player.ID
	}
	tracked := []prompt.TrackedChar{storyTracker(req.sc.player, req.sc, actor)}
	for _, c := range req.sc.present {
		tracked = append(tracked, storyTracker(c, req.sc, actor))
	}
	// While clothes are changing (something open or off), what everyone wears rides at depth
	// 0 with the positions, where small models follow it, and the trackers block leaves it out.
	var dress []prompt.Dress
	for _, t := range tracked {
		dress = append(dress, prompt.Dress{Name: t.Name, Garments: t.Garments})
	}
	stateLines := tracked
	if in.Dress = prompt.DressLines(dress); in.Dress != nil {
		stateLines = slices.Clone(tracked)
		for i := range stateLines {
			stateLines[i].Outfit, stateLines[i].Garments = "", nil
		}
	}
	in.Trackers = prompt.TrackerBlock(stateLines, req.sc.player.Name)
	tc := req.sc.beforeReply
	if tc == nil {
		tc = s.trackerContext(ctx, req.sc)
	}
	in.NotHere = tc.notHere
	if loadTrackerOptions(ctx, s.st).Positions {
		for _, t := range tracked {
			if t.Position != "" || t.Spot != "" {
				in.Positions = append(in.Positions, prompt.Position{Name: t.Name, Spot: t.Spot, At: t.Position})
			}
		}
	}
	if th := tc.threadsFor(actor, req.sc.player); th != "" {
		in.Trackers = strings.TrimSpace(in.Trackers + "\n" + th)
	}
	if l := req.sc.location; l != nil {
		in.Location = l.Name
		in.LocationDescription = l.Description
		in.Inside, in.InsideAbout = req.sc.inside, req.sc.insideAbout
		in.Exits = req.sc.exits
		if loadTrackerOptions(ctx, s.st).Positions {
			in.Spots = prompt.PlaceSpots(l.Name, l.Spots)
		}
	}
	switch req.mode {
	case genContinue:
		if req.nudge != "" {
			in.Nudge = req.nudge
		} else if len(visible) > 0 && visible[len(visible)-1].Idx == history[len(history)-1].Idx && ps.ContinuePrefill && info.Kobold {
			// The partial reply goes last as the assistant's own unfinished turn. Only
			// KoboldCpp continues one: hosted models refuse it or answer it afresh.
			in.Prefill = history[len(history)-1].Content
			history = history[:len(history)-1]
		} else {
			in.Nudge = ps.ContinueNudge
		}
	case genImpersonate:
		in.Impersonate = true
		in.Nudge = ps.ImpersonationPrompt
	}
	// Lore and memory look things up from the latest messages; the opening has none, so it
	// looks them up from the world, the place and the cast instead.
	lookup := visible
	if req.mode == genOpening {
		oi := openingInput(req.sc, req.hint)
		in.Nudge = prompt.OpeningNudge(oi)
		lookup = openingSeed(req.sc, oi)
	}
	if req.mode == genSceneOpening {
		oi := openingInput(req.sc, req.hint)
		place := ""
		if req.sc.location != nil {
			place = req.sc.location.Name
		}
		in.Nudge = prompt.SceneNudge(prompt.SceneOpeningInput{
			PlayerName: req.sc.player.Name, Pitch: req.hint, Elapsed: req.elapsed, Place: place, Present: oi.Present,
			Now: oi.Now,
		})
		// Lore and memory look up the new scene as well as how the last one ended.
		lookup = append(append([]store.Message{}, visible...), openingSeed(req.sc, oi)...)
	}
	// Messages that memory covers leave the history (beyond the latest few); the memory
	// blocks speak for them instead.
	mopts := loadMemoryOptions(ctx, s.st)
	query := queryTextN(lookup, mopts.lines())
	embed := s.lazyEmbed(ctx, query)
	mp := s.memoryFor(ctx, req.sc, scope, history, query, embed, mopts)
	history, ghosted, mem := mp.history, mp.ghosted, mp.res
	in.MemoryRecall, in.MemoryRecent, in.News = mem.recall, mem.recent, mem.news
	lr := s.loreBlocks(ctx, req.sc.world.ID, lookup, embed, s.sceneLoreSkip(ctx, req.sc)...)
	in.LoreBefore, in.LoreAfter = lr.before, lr.after
	in.History = toLines(history)
	// Budgeted by estimate, not by the server's tokeniser: exact counting is one round trip
	// per message, and the estimate over-counts, which is the safe direction.
	// The arc: what the story has made of everyone, as far as whoever this is for may know.
	viewer, self := req.sc.player.ID, ""
	if req.sp.char != nil && req.mode != genImpersonate {
		viewer, self = req.sp.char.ID, req.sp.char.ID
	}
	look := s.loadArcLook(ctx, req.sc, viewer, self)
	in.Player = look.dress(in.Player, req.sc.player)
	for _, c := range req.sc.present {
		in.Present = append(in.Present, look.dress(toPromptChar(c), c))
	}
	if req.sp.char == nil {
		in.Speaker = prompt.Narrator()
		in.Narrating = true
	} else {
		in.Speaker = look.dress(toPromptChar(*req.sp.char), *req.sp.char)
	}
	// Story generations avoid overused phrases: KoboldCpp bans them outright, elsewhere a note
	// names them. Structured calls never get a ban (it could break their JSON).
	// Detect repeats before ghosting, over the history the speaker can read.
	bans := planBans(loadSlopOptions(ctx, s.st), req.sc, visible, info.Kobold)
	in.Avoid = bans.note
	// A reply to a line that attempts something is reminded, last, to ask for a roll rather
	// than decide it: a small model often wrote the outcome itself.
	in.Attempt = req.mode == genReply && !req.noRoll && prompt.TeachesDice(ps) && attemptLast(visible)
	out := prompt.Build(in)

	// OpenAI caps stop lists at four; KoboldCpp takes sixteen. "]]" ends a roll marker, so a
	// reply that asks for a roll stops right there.
	stop := out.Stop
	if !req.noRoll && req.mode != genImpersonate {
		stop = append([]string{"]]"}, stop...)
	}
	limit := 4
	if info.Kobold {
		limit = 16
	}
	if len(stop) > limit {
		stop = stop[:limit]
	}
	writer := req.sp.name()
	if req.mode == genImpersonate {
		writer = req.sc.player.Name
	}
	return genPlan{
		out: out,
		chat: llm.ChatRequest{
			Messages:  out.Messages,
			MaxTokens: maxTokens,
			Samplers:  samplersOf(ps.Samplers),
			Stop:      stop,
			Extra:     banExtra(bans),
		},
		bans:        bans,
		contextSize: ctxSize,
		maxTokens:   maxTokens,
		writer:      writer,
		ghosted:     ghosted,
		memory:      mem,
		formats:     formatsProse(ps),
	}
}

// attemptLast reports whether the history ends with the player's line and it attempts
// something (prompt.Attempts). A hand roll's line after it means they rolled already.
func attemptLast(history []store.Message) bool {
	if len(history) == 0 {
		return false
	}
	last := history[len(history)-1]
	return last.Role == store.RolePlayer && prompt.Attempts(last.Content)
}

// formatsProse reports whether the preset's Formatting block is on (see prompt.FormatsProse).
func formatsProse(ps preset.Preset) bool { return prompt.FormatsProse(ps) }

// genResult is a finished generation: the reply text and any reasoning written before it.
type genResult struct {
	text      string
	reasoning string
	// roll is the roll the reply asked for, if it did; text is then the prose before it.
	roll *dice.Marker
	// formats says the text should be put through prompt.FormatProse. A continuation is
	// returned raw, so the caller formats it once it is joined to what it continues.
	formats bool
}

// generate streams one generation, keeping reasoning out of the reply and cutting the reply
// where it starts writing for somebody else. It returns whatever it has along with any error,
// so an abort keeps what was written.
func (s *ChatService) generate(ctx context.Context, req genRequest) (genResult, error) {
	client := s.settings.llmClient()
	if client == nil {
		return genResult{}, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	worldID := req.sc.world.ID
	s.queue.stage(worldID, StageWriting)
	built := time.Now()
	plan := s.buildPlan(ctx, req)
	traceTurn(req, plan, time.Since(built))
	end := trace.Span(trace.OpTurn, trace.ID("world", worldID), trace.OneOf("mode", modeNames[req.mode], modeNames[:]...),
		trace.N("msgIdx", lastIdx(req.history)))

	event := ChatStream{WorldID: worldID, SpeakerID: req.sp.id(), SpeakerName: req.sp.name(),
		Impersonate: req.mode == genImpersonate}
	if event.Impersonate {
		event.SpeakerID, event.SpeakerName = req.sc.player.ID, req.sc.player.Name
	}
	send := func(e ChatStream) { s.queue.report(EventChatStream, e) }
	reset := event
	reset.Reset = true
	send(reset)

	var reply, reasoning strings.Builder
	var filter prompt.ThinkFilter
	first := true
	think := func(r string) {
		if r == "" {
			return
		}
		reasoning.WriteString(r)
		e := event
		e.Chunk, e.Reasoning = r, true
		send(e)
	}
	plan.chat.OnReasoning = think
	plan.chat.Purpose = capture.Reply
	rolls := !req.noRoll && req.mode != genImpersonate
	streamed, err := client.ChatStream(ctx, plan.chat, func(chunk string) error {
		if first {
			s.queue.q.Streaming()
			first = false
		}
		r, th := filter.Feed(chunk)
		think(th)
		if r != "" {
			reply.WriteString(r)
			e := event
			e.Chunk = r
			send(e)
		}
		if prompt.Cutoff(reply.String(), plan.out.Others) >= 0 {
			return errCut
		}
		if rolls {
			if _, _, ok := dice.Split(reply.String()); ok && strings.Contains(reply.String(), "]]") {
				return errCut
			}
		}
		return nil
	})
	if errors.Is(err, errCut) {
		err = nil
	}
	r, th := filter.Flush()
	reply.WriteString(r)
	think(th)

	fin := prompt.ReplyInput{Writer: plan.writer, Others: plan.out.Others, Continue: req.mode == genContinue,
		Formats: plan.formats && req.mode != genContinue, Rolls: rolls,
		// Out of tokens mid-sentence: trimmed to the last whole one. Stopped by hand, it is not.
		Cut: err == nil && streamed.FinishReason == "length"}
	done := prompt.FinishReply(reply.String(), fin)
	think(done.Reasoning)
	text, roll := done.Text, done.Roll
	s.capture(capture.Record{Purpose: capture.Reply, WorldID: worldID, MsgIdx: lastIdx(req.history),
		Messages: plan.chat.Messages}, fin, reply.String(), done, nil)
	if text == "" && roll == nil && err == nil {
		err = apperr.New(apperr.CodeLLMBadResponse, "empty reply (finish_reason %q, %d characters before cleanup, %d of reasoning)",
			streamed.FinishReason, reply.Len(), reasoning.Len())
	}
	end(err, trace.N("chars", len(text)), trace.B("roll", roll != nil), trace.B("lengthCut", fin.Cut), trace.N("rawChars", reply.Len()),
		trace.N("reasoningChars", reasoning.Len()))
	return genResult{text: text, reasoning: strings.TrimSpace(reasoning.String()), roll: roll, formats: plan.formats}, err
}

// modeNames are the generation modes, as the trace names them.
var modeNames = [...]string{genReply: "reply", genContinue: "continue", genImpersonate: "impersonate",
	genOpening: "opening", genSceneOpening: "sceneOpening"}

// tracedBlocks are the app's own markers, traced by name; every other preset block counts
// as "preset" (a preset's identifiers are the user's to write).
var tracedBlocks = []string{
	preset.MarkerWorldInfoBefore, preset.MarkerPersonaDescription, preset.MarkerCharDescription,
	preset.MarkerCharPersonality, preset.MarkerScenario, preset.MarkerWorldInfoAfter,
	preset.MarkerDialogueExamples, preset.MarkerChatHistory, preset.MarkerWorldDescription,
	preset.MarkerLocationDescription, preset.MarkerPresentCast, preset.MarkerTrackers,
	preset.MarkerMemoryRecall, preset.MarkerMemoryRecent, preset.MarkerCharAnchor, prompt.BlockWorldRules,
}

// blockNames are the keys of a plan's block sizes.
var blockNames = append([]string{"preset"}, tracedBlocks...)

// traceTurn writes what a generation's prompt is made of: who speaks (as a kind and an id),
// how the context was spent, block by block, and what memory did. Sizes only.
func traceTurn(req genRequest, plan genPlan, build time.Duration) {
	who := "narrator"
	switch {
	case req.mode == genImpersonate:
		who = "player"
	case req.sp.char != nil:
		who = "character"
	}
	fields := []trace.Field{
		trace.ID("world", req.sc.world.ID), trace.OneOf("speaker", who, "narrator", "character", "player"),
		trace.ID("speakerId", req.sp.id()), trace.N("present", len(req.sc.present)),
		trace.Ms("buildMs", build), trace.N("contextSize", plan.contextSize), trace.N("maxTokens", plan.maxTokens),
		trace.N("tokens", plan.out.Tokens), trace.N("historyUsed", plan.out.HistoryUsed),
		trace.N("historyDropped", plan.out.HistoryDropped), trace.N("ghosted", plan.ghosted),
		trace.N("recallHits", len(plan.memory.hits)), trace.B("dense", plan.memory.dense),
		trace.N("recallChars", len(plan.memory.recall)), trace.N("recentChars", len(plan.memory.recent)),
		trace.N("stops", len(plan.chat.Stop)), trace.B("noRoll", req.noRoll),
		trace.N("banned", len(plan.bans.all())), trace.N("bannedAuto", len(plan.bans.auto)),
	}
	sums := map[string]int{}
	for _, b := range plan.out.Blocks {
		k := "preset"
		if slices.Contains(tracedBlocks, b.Identifier) {
			k = b.Identifier
		}
		sums[k] += b.Tokens
	}
	fields = append(fields, trace.Sizes("blocks", sums, blockNames...))
	trace.Event(trace.OpPlan, fields...)
}

// samplersOf maps a preset's samplers onto a request.
func samplersOf(p preset.Samplers) llm.Samplers {
	return llm.Samplers{
		Temperature:       p.Temperature,
		TopP:              p.TopP,
		TopK:              p.TopK,
		MinP:              p.MinP,
		FrequencyPenalty:  p.FrequencyPenalty,
		PresencePenalty:   p.PresencePenalty,
		RepetitionPenalty: p.RepetitionPenalty,
	}
}

// toPromptChar is a character as the prompt sees them. A card's scenario is left out on
// purpose: it is a card author's world, which the world description and lore replace (the
// import tidy moves it into a lorebook), and it would reach the model only on that
// character's turns. Its system prompt and post-history instructions are left out too: the
// active preset is the one place instructions come from.
func toPromptChar(c store.Character) prompt.Character {
	return prompt.Character{
		ID:          c.ID,
		Name:        c.Name,
		Description: c.Description,
		Personality: c.Personality,
		Core:        c.Core,
		Role:        c.Role,
		MesExample:  c.MesExample,
		Strengths:   c.Strengths,
		Weaknesses:  c.Weaknesses,
		Bonds:       promptBonds(c.Bonds),
	}
}

func promptBonds(in []store.Bond) []prompt.Bond {
	out := make([]prompt.Bond, 0, len(in))
	for _, b := range in {
		out = append(out, prompt.Bond{With: b.With, Bond: b.Bond})
	}
	return out
}

func toLines(msgs []store.Message) []prompt.Line {
	out := make([]prompt.Line, 0, len(msgs))
	for _, m := range msgs {
		if m.Hidden {
			continue
		}
		out = append(out, prompt.Line{SpeakerID: m.SpeakerID, Name: m.SpeakerName, Role: m.Role, Content: m.Content})
	}
	return out
}

// StageDrafting is the stage shown while a character card is drafted.
const StageDrafting = "drafting"

// DraftCharacter proposes a card for somebody the story introduced without one, from the
// transcript up to messageID. who is the user's own words for them ("the farmer"). Nothing is
// stored: the user reviews the draft and saves it through CharacterService.Create.
func (s *ChatService) DraftCharacter(ctx context.Context, worldID, messageID, who string) (store.CharacterFields, error) {
	if blank(who) {
		return store.CharacterFields{}, apperr.New(apperr.CodeInvalidInput, "who is empty")
	}
	return s.draftCard(ctx, worldID, messageID, who, "", "")
}

// draftCard drafts a card from the transcript up to messageID: for who, or, with no who, for
// somebody known only by role at a place, whose name the model invents.
func (s *ChatService) draftCard(ctx context.Context, worldID, messageID, who, role, placeID string) (store.CharacterFields, error) {
	var out store.CharacterFields
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		sc, err := s.load(ctx, worldID)
		if err != nil {
			return err
		}
		// The transcript up to the message they appeared in, however old it is.
		recent := sc.msgs
		if m, err := s.st.Message(ctx, messageID); err == nil && m.WorldID == worldID {
			if recent, err = s.st.MessagesBefore(ctx, worldID, m.Idx+1, 24); err != nil {
				return codedStorageErr(err)
			}
		}
		s.queue.stage(worldID, StageDrafting)
		din := prompt.DraftInput{
			WorldName:        sc.world.Name,
			WorldDescription: sc.world.Description,
			WorldRules:       sc.world.Rules,
			PlayerName:       sc.player.Name,
			Who:              who,
			Recent:           toLines(recent),
		}
		if role != "" {
			din.Role = role
			if l, err := s.st.Location(ctx, placeID); err == nil && l.WorldID == worldID {
				din.Place = l.Name
			}
			din.Who = prompt.RoleLabel(role)
			din.Known = s.knownAboutRole(ctx, worldID, sc.player.ID, role, place{placeID, din.Place})
			din.Initial = nameInitial()
			din.Taken = []string{sc.player.Name}
			for _, c := range sc.cast {
				din.Taken = append(din.Taken, c.Name)
			}
		} else {
			din.Known = s.knownAbout(ctx, worldID, sc.player.ID, who)
		}
		msgs, grammar := prompt.BuildDraft(din)
		t := 0.7
		res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Draft,
			Messages:  msgs,
			MaxTokens: prompt.DraftMaxTokens,
			Samplers:  llm.Samplers{Temperature: &t},
			Grammar:   grammar,
		})
		if err != nil {
			return err
		}
		d, err := prompt.ParseDraftFor(res.Text, din)
		s.capture(capture.Record{Purpose: capture.Draft, WorldID: worldID, MsgIdx: lastIdx(recent),
			Messages: msgs, Grammar: grammar}, din, res.Text, d, err)
		if err != nil {
			return apperr.New(apperr.CodeLLMBadResponse, "%v", err)
		}
		out = store.CharacterFields{
			Name:               d.Name,
			Description:        d.Description,
			Personality:        d.Personality,
			Core:               d.Core,
			AlternateGreetings: []string{},
		}
		out.MesExample = prompt.ExampleBlock(d.Examples)
		return nil
	})
	return out, err
}

// maxDraftKnown is how many remembered events about somebody a draft reads.
const maxDraftKnown = 6

// knownAbout is what the player has witnessed of somebody named who, from memory: the latest
// few events naming them, oldest first. Words like "the farmer" match nothing, which is fine.
func (s *ChatService) knownAbout(ctx context.Context, worldID, playerID, who string) []string {
	evs, err := s.st.Events(ctx, worldID)
	if err != nil {
		return nil
	}
	var out []string
	for i := len(evs) - 1; i >= 0 && len(out) < maxDraftKnown; i-- {
		e := evs[i]
		if !slices.Contains(e.Witnesses, playerID) {
			continue
		}
		for _, n := range e.Characters {
			if prompt.SameName(n, who) {
				out = append(out, e.Text)
				break
			}
		}
	}
	slices.Reverse(out)
	return out
}

// Impersonate writes the player's next turn and returns it for the composer. Nothing is
// stored: the player edits and sends it like anything they typed.
func (s *ChatService) Impersonate(ctx context.Context, worldID string) (string, error) {
	var text string
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		sc, err := s.load(ctx, worldID)
		if err != nil {
			return err
		}
		res, err := s.generate(ctx, genRequest{sc: sc, sp: s.lastSpeaker(sc), history: sc.msgs, mode: genImpersonate, noRoll: true})
		text = res.text
		if text == "" {
			return err
		}
		return keepPartial(err)
	})
	return text, err
}

// lastSpeaker is whoever spoke last apart from the player, as the {{char}} of an impersonation.
func (s *ChatService) lastSpeaker(sc scene) speaker {
	for i := len(sc.msgs) - 1; i >= 0; i-- {
		if r := sc.msgs[i].Role; r == store.RoleCharacter || r == store.RoleNarrator {
			return s.speakerOf(sc, sc.msgs[i])
		}
	}
	return speaker{}
}

// PromptPreview is exactly what the next reply would send.
type PromptPreview struct {
	SpeakerName    string        `json:"speakerName"`
	Messages       []llm.Message `json:"messages"`
	Tokens         int           `json:"tokens"`
	ContextSize    int           `json:"contextSize"`
	MaxTokens      int           `json:"maxTokens"`
	HistoryUsed    int           `json:"historyUsed"`
	HistoryDropped int           `json:"historyDropped"`
	// Ghosted counts older messages covered by memory or outside the speaker's scope.
	Ghosted int                `json:"ghosted"`
	Blocks  []prompt.BlockCost `json:"blocks"`
	// Banned are the phrases this generation avoids, the repeats found in the latest replies
	// first (Repeats of them); BanMode says how: "ban" on KoboldCpp, "note" elsewhere.
	Banned  []string `json:"banned"`
	Repeats int      `json:"repeats"`
	BanMode string   `json:"banMode"`
}

// Preview builds the prompt the next reply would use, without calling the model. addressee
// works as in Send; with "" it previews whoever spoke last, since the real pick costs a call.
func (s *ChatService) Preview(ctx context.Context, worldID, addressee string) (PromptPreview, error) {
	sc, err := s.load(ctx, worldID)
	if err != nil {
		return PromptPreview{}, err
	}
	sp := s.lastSpeaker(sc)
	switch addressee {
	case "":
	case NarratorID:
		sp = speaker{}
	default:
		if c, ok := sc.find(addressee); ok && !c.IsPlayer {
			sp = speaker{char: &c}
		}
	}
	req := genRequest{sc: sc, sp: sp, history: sc.msgs}
	if len(sc.msgs) == 0 && addressee == "" {
		// An empty world begins with the opening, unless somebody is addressed directly.
		req = genRequest{sc: sc, mode: genOpening, noRoll: true}
		sp = speaker{}
	}
	plan := s.buildPlan(ctx, req)
	return PromptPreview{
		SpeakerName:    sp.name(),
		Messages:       plan.out.Messages,
		Tokens:         plan.out.Tokens,
		ContextSize:    plan.contextSize,
		MaxTokens:      plan.maxTokens,
		HistoryUsed:    plan.out.HistoryUsed,
		HistoryDropped: plan.out.HistoryDropped,
		Ghosted:        plan.ghosted,
		Blocks:         plan.out.Blocks,
		Banned:         plan.bans.all(),
		Repeats:        len(plan.bans.auto),
		BanMode:        plan.bans.mode(),
	}, nil
}
