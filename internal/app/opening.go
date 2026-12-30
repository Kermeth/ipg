package app

import (
	"context"
	"strings"
	"time"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// StageSetting is the stage shown while the opening's place and company are chosen.
const StageSetting = "setting"

// openingHintKey stores a world's opening wish, so regenerating the opening keeps it.
func openingHintKey(worldID string) string { return "opening.hint." + worldID }

// Begin writes the story's first message. One short call first chooses where it opens (when
// the scene has no place yet) and who of the cast is there; the app puts them there, and the
// narrator then opens that scene from the world, the place, the cast and their lore. Card greetings are not used; this replaces them.
// hint is the user's own wish for the opening and may be empty. A world that already has a
// transcript is refused.
func (s *ChatService) Begin(ctx context.Context, worldID, hint string) (ChatView, error) {
	hint = strings.TrimSpace(hint)
	if s.settings.llmClient() == nil {
		return ChatView{}, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		sc, err := s.load(ctx, worldID)
		if err != nil {
			return err
		}
		if len(sc.msgs) > 0 {
			return apperr.New(apperr.CodeInvalidInput, "the story has already begun")
		}
		if err := s.st.SetSetting(ctx, openingHintKey(worldID), hint); err != nil {
			return codedStorageErr(err)
		}
		// People of the lore the wish names join the cast first, so the setup can place them.
		fromLore, err := s.castFromLore(ctx, sc, hint)
		if err != nil {
			return err
		}
		if len(fromLore) > 0 {
			if sc, err = s.load(ctx, worldID); err != nil {
				return err
			}
		}
		// Where the story opens and who is there are app state, decided before the narrator
		// writes, so the map and the scene match what it describes.
		if err := s.setUpOpening(ctx, sc, hint); err != nil {
			return err
		}
		// Whoever the wish named is in the opening, whatever the setup chose.
		if err := s.bringLoreIn(ctx, worldID, fromLore); err != nil {
			return err
		}
		if sc, err = s.load(ctx, worldID); err != nil {
			return err
		}
		s.announceScene(ctx, sc, SceneKindOpening, "", 0, false)
		res, err := s.generate(ctx, genRequest{sc: sc, mode: genOpening, noRoll: true, hint: hint})
		if res.text == "" {
			return err
		}
		if _, werr := s.st.AppendMessage(keepCtx(ctx), store.NewMessage{
			WorldID: worldID, SceneID: sc.sceneID, Role: store.RoleNarrator,
			SpeakerName: prompt.NarratorName, Swipes: []string{res.text}, Reasoning: res.reasoning,
		}); werr != nil {
			return codedStorageErr(werr)
		}
		return keepPartial(err)
	})
	if err != nil {
		return ChatView{}, err
	}
	s.scheduleBackground(worldID)
	return s.View(ctx, worldID)
}

// isOpening reports whether the transcript is nothing but the narrator's opening, so that
// regenerating it writes another opening rather than a reply to nothing.
func isOpening(sc scene) bool {
	return len(sc.msgs) == 1 && sc.msgs[0].Role == store.RoleNarrator
}

// openingInput is who the opening writes with: the cast present once the setup is applied.
func openingInput(sc scene, hint string) prompt.OpeningInput {
	in := prompt.OpeningInput{PlayerName: sc.player.Name, Hint: hint, Now: sc.clock.String()}
	for _, c := range sc.present {
		in.Present = append(in.Present, prompt.OpeningChar{Name: c.Name, Core: prompt.CoreOf(toPromptChar(c), plainEx(c, sc))})
	}
	return in
}

// setupTimeout bounds the setup call: a choice of names, not a story.
const setupTimeout = 60 * time.Second

// setUpOpening chooses and applies where the story opens and who is there with the player.
// The model chooses with one grammar-constrained call; when it fails or answers nothing
// usable, the story opens where a chosen (or else any) placed character is, and with nobody
// when nobody is placed. A scene that already has a place keeps it.
func (s *ChatService) setUpOpening(ctx context.Context, sc scene, hint string) error {
	worldID := sc.world.ID
	locs, err := s.st.Locations(ctx, worldID)
	if err != nil {
		return codedStorageErr(err)
	}
	keep := map[string]bool{}
	placesNamedIn(keep, locs, hint)
	for _, c := range sc.cast {
		keep[c.LocationID] = true
	}
	locs = labelled(locs)
	locName := map[string]string{}
	byName := map[string]string{}
	for _, l := range locs {
		locName[l.ID] = l.Name
		byName[l.Name] = l.ID
	}
	in := prompt.SetupInput{
		WorldName: sc.world.Name, WorldDescription: sc.world.Description,
		PlayerName: sc.player.Name, PlayerAbout: sc.player.Description, Hint: hint,
	}
	if sc.location != nil {
		in.Here = sc.location.Name
	} else {
		for _, l := range listedPlaces(locs, nil, "", keep) {
			in.Places = append(in.Places, l.Name)
		}
	}
	chars := map[string]store.Character{}
	for _, c := range sc.cast {
		if c.IsPlayer || isPresent(sc.present, c.ID) {
			continue
		}
		chars[c.Name] = c
		in.People = append(in.People, prompt.OpeningChar{
			Name: c.Name, Core: prompt.CoreOf(toPromptChar(c), plainEx(c, sc)), Where: locName[c.LocationID],
		})
	}
	if len(in.Places) == 0 && len(in.People) == 0 {
		return nil
	}
	var setup prompt.Setup
	if client := s.settings.llmClient(); client != nil {
		s.queue.stage(worldID, StageSetting)
		msgs, grammar := prompt.BuildSetup(in)
		cctx, cancel := context.WithTimeout(ctx, setupTimeout)
		t := 0.7
		res, err := client.Chat(cctx, llm.ChatRequest{Purpose: capture.Setup,
			Messages: msgs, MaxTokens: prompt.SetupMaxTokens,
			Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
		})
		cancel()
		if ctx.Err() != nil {
			return apperr.New(apperr.CodeLLMAborted, "stopped")
		}
		// Nobody to write the opening either: fail before anything is placed, so trying again
		// starts clean.
		if code := apperr.CodeOf(err); err != nil && (code == apperr.CodeLLMUnreachable || code == apperr.CodeLLMAuth) {
			return err
		}
		if err == nil {
			setup = prompt.ParseSetup(res.Text, in)
			s.capture(capture.Record{Purpose: capture.Setup, WorldID: worldID, MsgIdx: lastIdx(sc.msgs),
				Messages: msgs, Grammar: grammar}, in, res.Text, setup, nil)
		}
	}
	open := sc.open
	if sc.location == nil && len(in.Places) > 0 {
		place := byName[setup.Place]
		// No usable answer: open where somebody chosen, or anybody, already is.
		for _, n := range append(append([]string{}, setup.With...), names(in.People)...) {
			if place != "" {
				break
			}
			place = chars[n].LocationID
		}
		if place != "" {
			present := make([]string, len(sc.present))
			for i, c := range sc.present {
				present[i] = c.ID
			}
			if open, err = locateScene(ctx, s.st, worldID, open, sc.player.ID, present, sc.cast, place); err != nil {
				return codedStorageErr(err)
			}
		}
	}
	for _, n := range setup.With {
		if err := joinScene(ctx, s.st, worldID, open, chars[n].ID); err != nil {
			return codedStorageErr(err)
		}
	}
	return nil
}

func names(cs []prompt.OpeningChar) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Name
	}
	return out
}

// plainEx expands a character's own macros for the opening's cast list.
func plainEx(c store.Character, sc scene) func(string) string {
	return func(s string) string {
		return strings.TrimSpace(prompt.Expand(s, prompt.Vars{"char": c.Name, "user": sc.player.Name, "world": sc.world.Name}))
	}
}

// openingSeed stands in for the missing history when the opening looks up lore and memory:
// the world, the place, the player and the cast, so entries keyed on any of them activate.
func openingSeed(sc scene, in prompt.OpeningInput) []store.Message {
	parts := []string{sc.world.Name, sc.world.Description, sc.player.Name, sc.player.Description}
	if sc.location != nil {
		parts = append(parts, sc.location.Name, sc.location.Description)
	}
	for _, c := range in.Present {
		parts = append(parts, c.Name, c.Core)
	}
	parts = append(parts, in.Hint)
	var keep []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			keep = append(keep, p)
		}
	}
	return []store.Message{{Role: store.RoleNarrator, Content: strings.Join(keep, "\n")}}
}
