package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"ipg/internal/apperr"
	"ipg/internal/llm"
	"ipg/internal/preset"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// NarratorID addresses the narrator explicitly in Send.
const NarratorID = "narrator"

// pickRecent is how many lines the speaker pick sees.
const pickRecent = 6

// errCut stops a stream when the reply starts writing for somebody else.
var errCut = errors.New("reply crossed into another speaker")

// scene is one generation's loaded state.
type scene struct {
	world   store.World
	sceneID string
	player  store.Character
	cast    []store.Character // everyone, player included
	present []store.Character // present NPCs, in join order
	msgs    []store.Message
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
	if sc.msgs, err = s.st.SceneMessages(ctx, open.ID); err != nil {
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
		if text != "" {
			if _, err := s.st.AppendMessage(ctx, store.NewMessage{
				WorldID: worldID, SceneID: sc.sceneID, Role: store.RolePlayer,
				SpeakerID: sc.player.ID, SpeakerName: sc.player.Name, Swipes: []string{text},
			}); err != nil {
				return codedStorageErr(err)
			}
			// Reload so the speaker pick sees the line it is judging.
			if sc, err = s.load(ctx, worldID); err != nil {
				return err
			}
		}
		sp, err := s.chooseSpeaker(ctx, &sc, addressee)
		if err != nil {
			return err
		}
		return s.reply(ctx, worldID, sp)
	})
	if err != nil {
		return ChatView{}, err
	}
	return s.View(ctx, worldID)
}

// chooseSpeaker resolves who answers, reloading the scene if somebody had to join it.
func (s *ChatService) chooseSpeaker(ctx context.Context, sc *scene, addressee string) (speaker, error) {
	switch addressee {
	case NarratorID:
		return speaker{}, nil
	case "":
		if len(sc.present) == 0 {
			return speaker{}, nil
		}
		s.queue.stage(sc.world.ID, StagePicking)
		return s.pick(ctx, *sc), nil
	}
	c, ok := sc.find(addressee)
	if !ok || c.IsPlayer {
		return speaker{}, apperr.New(apperr.CodeNotFound, "no such character to address")
	}
	if !isPresent(sc.present, c.ID) {
		if err := s.st.SetPresence(ctx, sc.world.ID, sc.sceneID, c.ID, true); err != nil {
			return speaker{}, codedStorageErr(err)
		}
		sc.present = append(sc.present, c)
	}
	return speaker{char: &c}, nil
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
	req := prompt.BuildPick(prompt.PickInput{PlayerName: sc.player.Name, Candidates: cands, Recent: lines})
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	t := 0.0
	res, err := client.Chat(ctx, llm.ChatRequest{
		Messages:  req.Messages,
		MaxTokens: prompt.PickMaxTokens,
		Samplers:  llm.Samplers{Temperature: &t},
		Grammar:   req.Grammar,
	})
	if err != nil {
		return speaker{}
	}
	i := prompt.ParsePick(res.Text, req.Names)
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
	text, err := s.generate(ctx, sc, sp, sc.msgs, "")
	if text == "" {
		return err
	}
	if _, werr := s.st.AppendMessage(ctx, store.NewMessage{
		WorldID: worldID, SceneID: sc.sceneID, Role: sp.role(),
		SpeakerID: sp.id(), SpeakerName: sp.name(), Swipes: []string{text},
	}); werr != nil {
		return codedStorageErr(werr)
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

// Regenerate writes a new swipe for the last reply, by the same speaker. When the last message
// is the player's, it writes the reply they never got.
func (s *ChatService) Regenerate(ctx context.Context, worldID string) (ChatView, error) {
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		sc, err := s.load(ctx, worldID)
		if err != nil {
			return err
		}
		if len(sc.msgs) == 0 {
			return apperr.New(apperr.CodeNothingToRetry, "empty scene")
		}
		last := sc.msgs[len(sc.msgs)-1]
		if last.Role == store.RolePlayer || last.Role == store.RoleSystem {
			sp, err := s.chooseSpeaker(ctx, &sc, "")
			if err != nil {
				return err
			}
			return s.reply(ctx, worldID, sp)
		}
		sp := s.speakerOf(sc, last)
		text, err := s.generate(ctx, sc, sp, sc.msgs[:len(sc.msgs)-1], "")
		if text == "" {
			return err
		}
		swipes := append(append([]string(nil), last.Swipes...), text)
		if _, werr := s.st.SetSwipes(ctx, last.ID, swipes, len(swipes)-1); werr != nil {
			return codedStorageErr(werr)
		}
		return keepPartial(err)
	})
	if err != nil {
		return ChatView{}, err
	}
	return s.View(ctx, worldID)
}

// Continue extends the last reply where it stopped.
func (s *ChatService) Continue(ctx context.Context, worldID string) (ChatView, error) {
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		sc, err := s.load(ctx, worldID)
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
		more, err := s.generate(ctx, sc, sp, sc.msgs[:len(sc.msgs)-1], last.Content)
		if more == "" {
			return err
		}
		swipes := append([]string(nil), last.Swipes...)
		swipes[last.ActiveSwipe] = joinContinuation(last.Content, more)
		if _, werr := s.st.SetSwipes(ctx, last.ID, swipes, last.ActiveSwipe); werr != nil {
			return codedStorageErr(werr)
		}
		return keepPartial(err)
	})
	if err != nil {
		return ChatView{}, err
	}
	return s.View(ctx, worldID)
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

// generate streams one reply for sp over history, cleaning it as it goes. It returns whatever
// text it has along with any error, so an abort keeps what was written.
func (s *ChatService) generate(ctx context.Context, sc scene, sp speaker, history []store.Message, prefill string) (string, error) {
	client := s.settings.llmClient()
	if client == nil {
		return "", apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	s.queue.stage(sc.world.ID, StageWriting)

	ps := s.activePreset(ctx, sc.world.ID)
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

	in := prompt.Input{
		Preset:           ps,
		WorldName:        sc.world.Name,
		WorldDescription: sc.world.Description,
		Player:           toPromptChar(sc.player),
		History:          toLines(history),
		Prefill:          prefill,
		ContextSize:      ctxSize,
		MaxTokens:        maxTokens,
	}
	// Budgeted by estimate, not by the server's tokeniser: exact counting is one round trip
	// per message, and the estimate over-counts, which is the safe direction.
	for _, c := range sc.present {
		in.Present = append(in.Present, toPromptChar(c))
	}
	if sp.char == nil {
		in.Speaker = prompt.Narrator()
		in.Narrating = true
	} else {
		in.Speaker = toPromptChar(*sp.char)
	}
	out := prompt.Build(in)

	// OpenAI caps stop lists at four; KoboldCpp takes sixteen.
	stop := out.Stop
	limit := 4
	if info.Kobold {
		limit = 16
	}
	if len(stop) > limit {
		stop = stop[:limit]
	}

	s.queue.report(EventChatStream, ChatStream{WorldID: sc.world.ID, SpeakerID: sp.id(), SpeakerName: sp.name(), Reset: true})
	var acc strings.Builder
	first := true
	res, err := client.ChatStream(ctx, llm.ChatRequest{
		Messages:  out.Messages,
		MaxTokens: maxTokens,
		Samplers:  samplersOf(ps.Samplers),
		Stop:      stop,
	}, func(chunk string) error {
		if first {
			s.queue.q.Streaming()
			first = false
		}
		acc.WriteString(chunk)
		s.queue.report(EventChatStream, ChatStream{WorldID: sc.world.ID, SpeakerID: sp.id(), SpeakerName: sp.name(), Chunk: chunk})
		if prompt.Cutoff(acc.String(), out.Others) >= 0 {
			return errCut
		}
		return nil
	})
	if errors.Is(err, errCut) {
		err = nil
	}
	raw := res.Text
	if raw == "" {
		raw = acc.String()
	}
	var text string
	if prefill != "" {
		// A continuation must not have its first word mistaken for a speaker label.
		text = strings.TrimRight(raw, " \t\r\n")
		if i := prompt.Cutoff(text, out.Others); i >= 0 {
			text = text[:i]
		}
	} else {
		text = prompt.CleanReply(raw, sp.name(), out.Others)
	}
	if text == "" && err == nil {
		err = apperr.New(apperr.CodeLLMBadResponse, "empty reply")
	}
	return text, err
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

func toPromptChar(c store.Character) prompt.Character {
	return prompt.Character{
		ID:           c.ID,
		Name:         c.Name,
		Description:  c.Description,
		Personality:  c.Personality,
		Scenario:     c.Scenario,
		MesExample:   c.MesExample,
		SystemPrompt: c.SystemPrompt,
		PostHistory:  c.PostHistory,
		Honour:       c.HonourCardPrompts,
	}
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
		upTo := len(sc.msgs)
		for i, m := range sc.msgs {
			if m.ID == messageID {
				upTo = i + 1
				break
			}
		}
		s.queue.stage(worldID, StageDrafting)
		msgs, grammar := prompt.BuildDraft(prompt.DraftInput{
			WorldName:        sc.world.Name,
			WorldDescription: sc.world.Description,
			PlayerName:       sc.player.Name,
			Who:              who,
			Recent:           toLines(sc.msgs[:upTo]),
		})
		t := 0.7
		res, err := client.Chat(ctx, llm.ChatRequest{
			Messages:  msgs,
			MaxTokens: prompt.DraftMaxTokens,
			Samplers:  llm.Samplers{Temperature: &t},
			Grammar:   grammar,
		})
		if err != nil {
			return err
		}
		d, err := prompt.ParseDraft(res.Text)
		if err != nil {
			return apperr.New(apperr.CodeLLMBadResponse, "%v", err)
		}
		out = store.CharacterFields{
			Name:               d.Name,
			Description:        d.Description,
			Personality:        d.Personality,
			AlternateGreetings: []string{},
		}
		if d.Example != "" {
			out.MesExample = "<START>\n{{char}}: " + d.Example
		}
		return nil
	})
	return out, err
}
