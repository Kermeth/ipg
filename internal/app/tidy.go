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
	Scenario    string   `json:"scenario"`
	// Name and Bonds are absent from originals kept before bonds existed: then they stay.
	Name  string       `json:"name,omitempty"`
	Bonds []store.Bond `json:"bonds,omitempty"`
	// LoreBook is the book the tidy made for the card's world lore, if any.
	LoreBook string `json:"loreBook,omitempty"`
}

// CardTidy is a tidied card and what it brought to the world.
type CardTidy struct {
	Character store.Character `json:"character"`
	// Lore counts the entries the card added, in the book named LoreBook.
	Lore     int    `json:"lore"`
	LoreBook string `json:"loreBook"`
}

// cardBookName names the lorebook holding what a card said about the world.
func cardBookName(name string) string { return "From " + name + "'s card" }

// TidyCard reorganises a freshly imported card with one model call: the description becomes
// labelled paragraphs of what lasts, with no length cap, and what belongs elsewhere moves
// there: a core line, personality, roll tags, example lines (when the card has none), the
// outfit and inventory (when nothing tracks them yet), the stories of their past, which
// become memory events only they witnessed, and what the card says about the world (its
// scenario, mostly), which becomes a lorebook of its own; the scenario field is then emptied,
// since nothing reads it. The replaced text is kept for RestoreCard. A card already tidied is
// returned unchanged.
func (s *ChatService) TidyCard(ctx context.Context, worldID, characterID string) (CardTidy, error) {
	var out CardTidy
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		c, err := s.st.Character(ctx, characterID)
		if err != nil {
			return codedStorageErr(err)
		}
		out.Character = c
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
			Name: prompt.CardName(c.Name), Description: c.Description, Personality: c.Personality, Scenario: c.Scenario,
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
	if err == nil && out.Lore > 0 {
		// New lore wants embedding and a place reading, which the background run does.
		s.scheduleBackground(worldID)
	}
	return out, err
}

// applyTidy writes a tidy over a card, recording what it replaced first.
func (s *ChatService) applyTidy(ctx context.Context, c store.Character, td prompt.Tidy) (CardTidy, error) {
	res := CardTidy{Character: c}
	o := originalCard{
		Description: c.Description, Personality: c.Personality, Core: c.Core, MesExample: c.MesExample,
		Strengths: c.Strengths, Weaknesses: c.Weaknesses, Scenario: c.Scenario,
		Name: c.Name, Bonds: c.Bonds,
	}
	if o.Bonds == nil {
		o.Bonds = []store.Bond{}
	}
	name := prompt.CardName(c.Name)
	// The card's world lore goes in a book of its own, so it can be switched off or removed whole.
	if len(td.Lore) > 0 {
		b, err := s.st.CreateLorebook(ctx, defaultBook(c.WorldID, cardBookName(name)))
		if err != nil {
			return res, codedStorageErr(err)
		}
		o.LoreBook, res.LoreBook = b.ID, b.Name
		for _, n := range td.Lore {
			if _, err := s.st.SaveLoreEntry(ctx, store.LoreEntry{
				LorebookID: b.ID, Title: n.Title, Keys: n.Keys, Content: n.Content, Enabled: true,
				Position: "before", Logic: "and_any", WholeWords: true,
			}); err != nil {
				return res, codedStorageErr(err)
			}
			res.Lore++
		}
	}
	orig, _ := json.Marshal(o)
	if err := s.st.SetOriginal(ctx, c.ID, string(orig)); err != nil {
		return res, codedStorageErr(err)
	}
	f := fieldsOf(c)
	f.Scenario = ""
	f.Name = name
	f.Description = td.Description
	if len(f.Bonds) == 0 {
		for _, b := range td.Bonds {
			f.Bonds = append(f.Bonds, store.Bond{With: b.With, Bond: b.Bond, Closeness: b.Closeness})
		}
	}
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
		f.MesExample = prompt.ExampleBlock(td.Examples)
	}
	next, err := s.st.UpdateCharacter(ctx, c.ID, f)
	if err != nil {
		return res, codedStorageErr(err)
	}
	res.Character = next
	// What they wear and carry, and how close they are to the player, is tracked state, seeded
	// only when nothing tracks it yet.
	toPlayer := 0
	for _, b := range next.Bonds {
		if prompt.BondIsPlayer(b.With) {
			toPlayer = b.Closeness * prompt.MaxCloseness / store.MaxBondClose
		}
	}
	if td.Outfit != "" || len(td.Inventory) > 0 || toPlayer != 0 {
		states, err := s.st.States(ctx, c.WorldID)
		if err != nil {
			return res, codedStorageErr(err)
		}
		st, ok := states[c.ID]
		if !ok {
			st = store.CharacterState{CharacterID: c.ID}
		}
		changed := false
		if st.Outfit == "" && len(st.Inventory) == 0 && (td.Outfit != "" || len(td.Inventory) > 0) {
			st.Outfit, st.Inventory = td.Outfit, td.Inventory
			changed = true
		}
		if st.Relation == "" && st.Closeness == 0 && toPlayer != 0 {
			st.Closeness = toPlayer
			changed = true
		}
		if changed {
			if err := s.st.SetState(ctx, st); err != nil {
				return res, codedStorageErr(err)
			}
		}
	}
	// Their past is memory only they hold, from before the story began.
	for _, p := range td.Backstory {
		if _, err := s.st.AddEvent(ctx, c.WorldID, store.NewEvent{
			Kind: "other", Importance: p.Importance, Text: p.Text, Characters: []string{name},
			Persist: true, Origin: store.OriginCard, Witnesses: []string{c.ID},
		}); err != nil {
			return res, codedStorageErr(err)
		}
	}
	return res, nil
}

// RestoreCard puts back the card text a tidy replaced and removes the backstory and the
// lorebook it brought. The outfit and inventory stay: they are tracked state, which the story
// may have moved on.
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
	f.Strengths, f.Weaknesses, f.Scenario = o.Strengths, o.Weaknesses, o.Scenario
	if o.Name != "" {
		f.Name, f.Bonds = o.Name, o.Bonds
	}
	if _, err := s.st.UpdateCharacter(ctx, id, f); err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	if err := s.st.DeleteCardEvents(ctx, id); err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	if b, ok := cardBook(ctx, s.st, c); ok {
		if err := s.st.DeleteLorebook(ctx, b.ID); err != nil {
			return store.Character{}, codedStorageErr(err)
		}
	}
	if err := s.st.SetOriginal(ctx, id, ""); err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	return s.Get(ctx, id)
}

// cardBook is the lorebook a character's import tidy made, if it still exists in their world:
// it may have been deleted by hand, and an imported world's archive holds the old id.
func cardBook(ctx context.Context, st *store.Store, c store.Character) (store.Lorebook, bool) {
	raw, err := st.Original(ctx, c.ID)
	if err != nil || raw == "" {
		return store.Lorebook{}, false
	}
	var o originalCard
	if json.Unmarshal([]byte(raw), &o) != nil || o.LoreBook == "" {
		return store.Lorebook{}, false
	}
	b, err := st.Lorebook(ctx, o.LoreBook)
	if err != nil || b.WorldID != c.WorldID {
		return store.Lorebook{}, false
	}
	return b, true
}

// fieldsOf is a character's editable card.
func fieldsOf(c store.Character) store.CharacterFields {
	return store.CharacterFields{
		Name: c.Name, Description: c.Description, Personality: c.Personality, Core: c.Core,
		Scenario: c.Scenario, FirstMes: c.FirstMes, AlternateGreetings: c.AlternateGreetings,
		MesExample: c.MesExample, SystemPrompt: c.SystemPrompt, PostHistory: c.PostHistory,
		HonourCardPrompts: c.HonourCardPrompts, Strengths: c.Strengths, Weaknesses: c.Weaknesses,
		Bonds: c.Bonds,
	}
}
