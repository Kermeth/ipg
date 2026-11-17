package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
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
	// Split names everyone a card of several characters became, Character first; Untidied
	// those of them whose tidy failed (they keep the whole card's text). Both empty for a card
	// of one.
	Split    []string `json:"split"`
	Untidied []string `json:"untidied"`
}

// cardBookName names the lorebook holding what a card said about the world.
func cardBookName(name string) string { return "From " + name + "'s card" }

// TidyCard reorganises a freshly imported card. One short call first asks whom the card is
// meant to play; a card of several (sisters, a party, a household) becomes a character each:
// the imported one takes the first name, the others are created beside it with the card's
// text and portrait, and each is tidied for themselves alone, with bonds to the rest. The
// card's world lore is taken once, by the first. A tidy (one call per character) makes the
// description labelled paragraphs of what lasts, with no length cap, and moves what belongs
// elsewhere there: a core line, personality, roll tags, example lines (when the card has
// none), the outfit and inventory (when nothing tracks them yet), the stories of their past,
// which become memory events only they witnessed, their bonds, and what the card says about
// the world (its scenario, mostly), which becomes a lorebook of its own; the scenario field is
// then emptied, since nothing reads it. One more short call then drafts how they look as image
// tags, for the image prompts, when nothing is written there yet. The replaced text is kept for RestoreCard. A card
// already tidied is returned unchanged.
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
		in := prompt.TidyInput{
			WorldName: w.Name, WorldDescription: w.Description,
			Name: prompt.CardName(c.Name), Description: c.Description, Personality: c.Personality, Scenario: c.Scenario,
		}
		members, err := s.castOfCard(ctx, client, c)
		if err != nil {
			return err
		}
		if len(members) < 2 {
			td, err := s.tidyCall(ctx, client, c.WorldID, in)
			if err != nil {
				return err
			}
			name := prompt.CardName(c.Name)
			if out, err = s.applyTidy(ctx, c, td, name, cardBookName(name)); err != nil {
				return err
			}
			s.seedAppearance(ctx, client, c.ID)
			out.Character, _ = s.st.Character(ctx, c.ID)
			return nil
		}
		if out, err = s.tidyGroup(ctx, client, c, in, members); err != nil {
			return err
		}
		out.Character, _ = s.st.Character(ctx, out.Character.ID)
		return nil
	})
	if err == nil && out.Lore > 0 {
		// New lore wants embedding and a place reading, which the background run does.
		s.scheduleBackground(worldID)
	}
	return out, err
}

// castOfCard asks whom a card is meant to play. Anything but a clear list of two or more is
// a card of one: a failed or odd answer costs the split, never the import.
func (s *ChatService) castOfCard(ctx context.Context, client *llm.Client, c store.Character) ([]string, error) {
	in := prompt.SplitInput{
		Name: c.Name, Description: c.Description, Personality: c.Personality, Scenario: c.Scenario, FirstMes: c.FirstMes,
	}
	msgs, grammar := prompt.BuildSplit(in)
	t := 0.2
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Split,
		Messages:  msgs,
		MaxTokens: prompt.SplitMaxToken,
		Samplers:  llm.Samplers{Temperature: &t},
		Grammar:   grammar,
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, nil
	}
	members := prompt.ParseSplit(res.Text, c.Name)
	s.capture(capture.Record{Purpose: capture.Split, WorldID: c.WorldID, MsgIdx: -1, Messages: msgs, Grammar: grammar},
		in, res.Text, members, nil)
	return members, nil
}

// tidyGroup splits a card of several characters: the imported one becomes the first member,
// the others are created (except someone already in the world, who is only named to the rest
// for their bonds), and each is tidied on their own. A member whose tidy fails keeps the
// card's text and is reported; only a group where every tidy failed is an error.
func (s *ChatService) tidyGroup(ctx context.Context, client *llm.Client, c store.Character, in prompt.TidyInput, members []string) (CardTidy, error) {
	out := CardTidy{Character: c}
	cast, err := s.st.Characters(ctx, c.WorldID)
	if err != nil {
		return out, codedStorageErr(err)
	}
	var made []string
	for i, m := range members {
		known := false
		for _, x := range cast {
			known = known || (x.ID != c.ID && prompt.SameName(x.Name, m))
		}
		if i == 0 || !known {
			made = append(made, m)
		}
	}
	mime, picture, _ := s.st.Portrait(ctx, c.ID)
	stageMime, stagePicture, _ := s.st.StageImage(ctx, c.ID)
	var failed error
	for i, m := range made {
		target := c
		if i > 0 {
			if target, err = s.st.CreateCharacter(ctx, c.WorldID, store.CharacterFields{
				Name: m, Description: c.Description, Personality: c.Personality, Scenario: c.Scenario, MesExample: c.MesExample,
			}, ""); err != nil {
				return out, codedStorageErr(err)
			}
			if len(picture) > 0 {
				// A group picture serves each of them until they get their own.
				_ = s.st.SetStageImage(ctx, target.ID, stageMime, stagePicture)
				_, _ = s.st.SetPortrait(ctx, target.ID, mime, picture)
			}
		}
		out.Split = append(out.Split, m)
		fin := in
		fin.Focus, fin.NoLore = m, i > 0
		fin.Others = slices.DeleteFunc(slices.Clone(members), func(x string) bool { return x == m })
		td, err := s.tidyCall(ctx, client, c.WorldID, fin)
		if err != nil {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			failed = err
			out.Untidied = append(out.Untidied, m)
			if i == 0 {
				// The lead keeps the card's text but takes their own name.
				f := fieldsOf(c)
				f.Name = m
				if next, err := s.st.UpdateCharacter(ctx, c.ID, f); err == nil {
					out.Character = next
				}
			}
			continue
		}
		book := ""
		if i == 0 {
			book = cardBookName(prompt.CardName(c.Name))
		}
		res, err := s.applyTidy(ctx, target, td, m, book)
		if err != nil {
			return out, err
		}
		s.seedAppearance(ctx, client, target.ID)
		if i == 0 {
			out.Character, out.Lore, out.LoreBook = res.Character, res.Lore, res.LoreBook
		}
	}
	if len(out.Untidied) == len(made) {
		return out, failed
	}
	return out, nil
}

// tidyCall runs one tidy and reads its answer.
func (s *ChatService) tidyCall(ctx context.Context, client *llm.Client, worldID string, in prompt.TidyInput) (prompt.Tidy, error) {
	// Only KoboldCpp enforces the grammar; anywhere else the prompt must state the shape.
	if info, _ := s.settings.serverInfo(ctx); !info.Kobold {
		in.Shape = true
	}
	msgs, grammar := prompt.BuildTidy(in)
	t := 0.4
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Tidy,
		Messages:  msgs,
		MaxTokens: prompt.TidyMaxTokens,
		Samplers:  llm.Samplers{Temperature: &t},
		Grammar:   grammar,
	})
	if err != nil {
		return prompt.Tidy{}, err
	}
	td, err := prompt.ParseTidy(res.Text)
	s.capture(capture.Record{Purpose: capture.Tidy, WorldID: worldID, MsgIdx: -1, Messages: msgs, Grammar: grammar},
		in, res.Text, td, err)
	if err != nil {
		return prompt.Tidy{}, apperr.New(apperr.CodeLLMBadResponse, "%v", err)
	}
	return td, nil
}

// applyTidy writes a tidy over a card, recording what it replaced first. name is what the
// character is called from now on; book names the lorebook for the card's world lore, and ""
// leaves the lore out (another member of the card took it).
func (s *ChatService) applyTidy(ctx context.Context, c store.Character, td prompt.Tidy, name, book string) (CardTidy, error) {
	res := CardTidy{Character: c}
	o := originalCard{
		Description: c.Description, Personality: c.Personality, Core: c.Core, MesExample: c.MesExample,
		Strengths: c.Strengths, Weaknesses: c.Weaknesses, Scenario: c.Scenario,
		Name: c.Name, Bonds: c.Bonds,
	}
	if o.Bonds == nil {
		o.Bonds = []store.Bond{}
	}
	if book == "" {
		td.Lore = nil
	}
	// The card's world lore goes in a book of its own, so it can be switched off or removed whole.
	if len(td.Lore) > 0 {
		b, err := s.st.CreateLorebook(ctx, defaultBook(c.WorldID, book))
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
	if err := s.seedCardState(ctx, next, td.Outfit, td.Inventory); err != nil {
		return res, err
	}
	if err := s.addBackstory(ctx, next, name, td.Backstory); err != nil {
		return res, err
	}
	return res, nil
}

// seedCardState seeds what a card says they wear and carry, and how close a bond puts them to
// the player, as tracked state, only when nothing tracks it yet.
func (s *ChatService) seedCardState(ctx context.Context, c store.Character, outfit string, inventory []string) error {
	toPlayer := 0
	for _, b := range c.Bonds {
		if prompt.BondIsPlayer(b.With) {
			toPlayer = b.Closeness * prompt.MaxCloseness / store.MaxBondClose
		}
	}
	if outfit == "" && len(inventory) == 0 && toPlayer == 0 {
		return nil
	}
	states, err := s.st.States(ctx, c.WorldID)
	if err != nil {
		return codedStorageErr(err)
	}
	st, ok := states[c.ID]
	if !ok {
		st = store.CharacterState{CharacterID: c.ID}
	}
	changed := false
	if st.Outfit == "" && len(st.Garments) == 0 && len(st.Inventory) == 0 && (outfit != "" || len(inventory) > 0) {
		st.Outfit, st.Inventory = outfit, inventory
		changed = true
	}
	if st.Relation == "" && st.Closeness == 0 && toPlayer != 0 {
		st.Closeness = toPlayer
		changed = true
	}
	if !changed {
		return nil
	}
	return codedStorageErr(s.st.SetState(ctx, st))
}

// addBackstory writes a card's past as memory only they hold, from before the story began.
func (s *ChatService) addBackstory(ctx context.Context, c store.Character, name string, past []prompt.Past) error {
	for _, p := range past {
		if _, err := s.st.AddEvent(ctx, c.WorldID, store.NewEvent{
			Kind: "other", Importance: p.Importance, Text: p.Text, Characters: []string{name},
			Persist: true, Origin: store.OriginCard, Witnesses: []string{c.ID},
		}); err != nil {
			return codedStorageErr(err)
		}
	}
	return nil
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
		Name: c.Name, Description: c.Description, Personality: c.Personality, Core: c.Core, Role: c.Role, Appearance: c.Appearance,
		Scenario: c.Scenario, FirstMes: c.FirstMes, AlternateGreetings: c.AlternateGreetings,
		MesExample: c.MesExample, SystemPrompt: c.SystemPrompt, PostHistory: c.PostHistory,
		HonourCardPrompts: c.HonourCardPrompts, Strengths: c.Strengths, Weaknesses: c.Weaknesses,
		Bonds: c.Bonds,
	}
}
