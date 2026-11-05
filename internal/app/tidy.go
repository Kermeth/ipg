package app

import (
	"context"
	"encoding/json"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// StageTidying is the stage shown while an imported card is reorganised.
const StageTidying = "tidying"

// originalCard is the card text a tidy replaced, kept so the user can put it back.
type originalCard struct {
	Description string   `json:"description"`
	Personality string   `json:"personality"`
	Core        string   `json:"core"`
	MesExample  string   `json:"mesExample"`
	Strengths   []string `json:"strengths"`
	Weaknesses  []string `json:"weaknesses"`
}

// TidyCard reorganises a freshly imported card with one model call: the description becomes
// labelled paragraphs of what lasts, with no length cap, and what belongs elsewhere moves
// there: a core line, personality, roll tags, example lines (when the card has none), the
// outfit and inventory (when nothing tracks them yet) and the stories of their past, which
// become memory events only they witnessed. The replaced text is kept for RestoreCard. A card
// already tidied is returned unchanged.
func (s *ChatService) TidyCard(ctx context.Context, worldID, characterID string) (store.Character, error) {
	var out store.Character
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		c, err := s.st.Character(ctx, characterID)
		if err != nil {
			return codedStorageErr(err)
		}
		out = c
		if c.WorldID != worldID {
			return apperr.New(apperr.CodeNotFound, "character not in world")
		}
		if c.HasOriginal || c.IsPlayer || strings.TrimSpace(c.Description) == "" {
			return nil
		}
		w, err := s.st.World(ctx, worldID)
		if err != nil {
			return codedStorageErr(err)
		}
		s.queue.stage(worldID, StageTidying)
		msgs, grammar := prompt.BuildTidy(prompt.TidyInput{
			WorldName: w.Name, WorldDescription: w.Description,
			Name: c.Name, Description: c.Description, Personality: c.Personality, Scenario: c.Scenario,
		})
		t := 0.4
		res, err := client.Chat(ctx, llm.ChatRequest{
			Messages:  msgs,
			MaxTokens: prompt.TidyMaxTokens,
			Samplers:  llm.Samplers{Temperature: &t},
			Grammar:   grammar,
		})
		if err != nil {
			return err
		}
		td, err := prompt.ParseTidy(res.Text)
		if err != nil {
			return apperr.New(apperr.CodeLLMBadResponse, "%v", err)
		}
		out, err = s.applyTidy(ctx, c, td)
		return err
	})
	return out, err
}

// applyTidy writes a tidy over a card, recording what it replaced first.
func (s *ChatService) applyTidy(ctx context.Context, c store.Character, td prompt.Tidy) (store.Character, error) {
	orig, _ := json.Marshal(originalCard{
		Description: c.Description, Personality: c.Personality, Core: c.Core, MesExample: c.MesExample,
		Strengths: c.Strengths, Weaknesses: c.Weaknesses,
	})
	if err := s.st.SetOriginal(ctx, c.ID, string(orig)); err != nil {
		return c, codedStorageErr(err)
	}
	f := fieldsOf(c)
	f.Description = td.Description
	if td.Personality != "" {
		f.Personality = td.Personality
	}
	if td.Core != "" {
		f.Core = td.Core
	}
	if len(f.Strengths) == 0 {
		f.Strengths = td.Strengths
	}
	if len(f.Weaknesses) == 0 {
		f.Weaknesses = td.Weaknesses
	}
	if strings.TrimSpace(f.MesExample) == "" && len(td.Examples) > 0 {
		f.MesExample = "<START>\n{{char}}: " + strings.Join(td.Examples, "\n{{char}}: ")
	}
	next, err := s.st.UpdateCharacter(ctx, c.ID, f)
	if err != nil {
		return c, codedStorageErr(err)
	}
	// What they wear and carry is tracked state, seeded only when nothing tracks it yet.
	if td.Outfit != "" || len(td.Inventory) > 0 {
		states, err := s.st.States(ctx, c.WorldID)
		if err != nil {
			return next, codedStorageErr(err)
		}
		st, ok := states[c.ID]
		if !ok {
			st = store.CharacterState{CharacterID: c.ID}
		}
		if st.Outfit == "" && len(st.Inventory) == 0 {
			st.Outfit, st.Inventory = td.Outfit, td.Inventory
			if err := s.st.SetState(ctx, st); err != nil {
				return next, codedStorageErr(err)
			}
		}
	}
	// Their past is memory only they hold, from before the story began.
	for _, p := range td.Backstory {
		if _, err := s.st.AddEvent(ctx, c.WorldID, store.NewEvent{
			Kind: "other", Importance: p.Importance, Text: p.Text, Characters: []string{c.Name},
			Persist: true, Origin: store.OriginCard, Witnesses: []string{c.ID},
		}); err != nil {
			return next, codedStorageErr(err)
		}
	}
	return next, nil
}

// RestoreCard puts back the card text a tidy replaced and removes the backstory it brought.
// The outfit and inventory stay: they are tracked state, which the story may have moved on.
func (s *CharacterService) RestoreCard(ctx context.Context, id string) (store.Character, error) {
	c, err := s.st.Character(ctx, id)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	raw, err := s.st.Original(ctx, id)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	var o originalCard
	if raw == "" || json.Unmarshal([]byte(raw), &o) != nil {
		return store.Character{}, apperr.New(apperr.CodeNotFound, "no original card")
	}
	f := fieldsOf(c)
	f.Description, f.Personality, f.Core, f.MesExample = o.Description, o.Personality, o.Core, o.MesExample
	f.Strengths, f.Weaknesses = o.Strengths, o.Weaknesses
	if _, err := s.st.UpdateCharacter(ctx, id, f); err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	if err := s.st.DeleteCardEvents(ctx, id); err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	if err := s.st.SetOriginal(ctx, id, ""); err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	return s.Get(ctx, id)
}

// fieldsOf is a character's editable card.
func fieldsOf(c store.Character) store.CharacterFields {
	return store.CharacterFields{
		Name: c.Name, Description: c.Description, Personality: c.Personality, Core: c.Core,
		Scenario: c.Scenario, FirstMes: c.FirstMes, AlternateGreetings: c.AlternateGreetings,
		MesExample: c.MesExample, SystemPrompt: c.SystemPrompt, PostHistory: c.PostHistory,
		HonourCardPrompts: c.HonourCardPrompts, Strengths: c.Strengths, Weaknesses: c.Weaknesses,
	}
}
