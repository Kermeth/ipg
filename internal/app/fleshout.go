package app

import (
	"context"
	"encoding/json"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Fleshing out a thin card: the invention call (BuildConceive) with the card as facts to keep.
// FleshOut proposes and stores nothing; ApplyFleshOut writes what the user kept onto the
// character, keeping the replaced text as an original so RestoreCard puts it back, as after
// an import's tidy.

// FleshOut proposes a full card for an existing character from what their card says, taken
// further the way hint says (may be empty). The player's own character works too: described,
// never decided for, with everything in the description (see prompt.ExistingCard.Player).
// Nothing is stored.
func (s *ChatService) FleshOut(ctx context.Context, worldID, characterID, hint string) (Conceived, error) {
	var out Conceived
	// With a model that can see, their picture goes along, so the look and the feel follow the
	// art (M16). Asked before the queue: the check is a request of its own.
	picture := ""
	if s.settings.llmClient() != nil && s.settings.vision(ctx) {
		picture, _ = s.pictureOf(ctx, characterID)
	}
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		c, err := s.st.Character(ctx, characterID)
		if err != nil || c.WorldID != worldID {
			return apperr.New(apperr.CodeNotFound, "character not in world")
		}
		sc, err := s.load(ctx, worldID)
		if err != nil {
			return err
		}
		in, _, err := s.conceiveInput(ctx, sc, ConceiveRequest{Idea: hint}, nil, &c)
		if err != nil {
			return err
		}
		s.queue.stage(worldID, StageConceiving)
		msgs, grammar := prompt.BuildConceive(in)
		withPicture(msgs, picture)
		t := 0.8
		res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Conceive,
			Messages: msgs, MaxTokens: prompt.ConceiveMaxTokens,
			Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar,
		})
		if ctx.Err() != nil {
			return apperr.New(apperr.CodeLLMAborted, "stopped")
		}
		if err != nil {
			return err
		}
		con, err := prompt.ParseConceive(res.Text, in)
		s.capture(capture.Record{Purpose: capture.Conceive, WorldID: worldID, MsgIdx: lastIdx(sc.msgs),
			Messages: llm.WithoutImages(msgs), Grammar: grammar}, in, res.Text, con, err)
		if err != nil {
			return apperr.New(apperr.CodeLLMBadResponse, "%v", err)
		}
		out = conceivedOf(con, c.LocationID)
		out.Fields.Name = c.Name
		// The bonds they had stay; the review shows them with the new ones.
		out.Fields.Bonds = mergeBonds(c.Bonds, out.Fields.Bonds)
		return nil
	})
	return out, err
}

// ApplyFleshOut writes a fleshed-out card onto the character. The text it replaces is kept
// (unless an import's original is already kept, which stays the one RestoreCard returns to);
// what they wear and carry is seeded only when nothing tracks it, and their past is added as
// memory only they hold. Their place on the map is left as it is.
func (s *ChatService) ApplyFleshOut(ctx context.Context, worldID, characterID string, c Conceived) (store.Character, error) {
	if blank(c.Fields.Name) {
		return store.Character{}, apperr.New(apperr.CodeInvalidInput, "character name is empty")
	}
	var out store.Character
	err := s.queue.run(ctx, worldID, func(ctx context.Context) error {
		ch, err := s.st.Character(ctx, characterID)
		if err != nil || ch.WorldID != worldID {
			return apperr.New(apperr.CodeNotFound, "character not in world")
		}
		if err := s.keepOriginal(ctx, ch); err != nil {
			return err
		}
		f := fieldsOf(ch)
		n := c.Fields
		f.Name = strings.TrimSpace(n.Name)
		f.Description, f.Personality, f.Core, f.MesExample = n.Description, n.Personality, n.Core, n.MesExample
		f.Strengths, f.Weaknesses = n.Strengths, n.Weaknesses
		f.Bonds = store.CleanBonds(n.Bonds)
		next, err := s.st.UpdateCharacter(ctx, ch.ID, f)
		if err != nil {
			return codedStorageErr(err)
		}
		var inv []string
		for _, x := range c.Inventory {
			if x = strings.TrimSpace(x); x != "" {
				inv = append(inv, x)
			}
		}
		if err := s.seedCardState(ctx, next, strings.TrimSpace(c.Outfit), inv); err != nil {
			return err
		}
		var past []prompt.Past
		for _, p := range c.Backstory {
			if p.Text = strings.TrimSpace(p.Text); p.Text != "" {
				p.Importance = min(max(p.Importance, 1), 10)
				past = append(past, p)
			}
		}
		if err := s.addBackstory(ctx, next, next.Name, past); err != nil {
			return err
		}
		out, _ = s.st.Character(ctx, ch.ID)
		return nil
	})
	return out, err
}

// withPicture attaches a character's picture to the last user message, telling the model it
// is theirs. No picture leaves the messages as they are.
func withPicture(msgs []llm.Message, picture string) {
	if picture == "" {
		return
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == llm.RoleUser {
			msgs[i].Content += "\n\nTheir portrait is attached: their look follows it, and let it colour how they come across."
			msgs[i].Images = []string{picture}
			return
		}
	}
}

// keepOriginal keeps a character's card text as the original RestoreCard returns to, unless
// one is kept already (an import's, which stays the one).
func (s *ChatService) keepOriginal(ctx context.Context, ch store.Character) error {
	if ch.HasOriginal {
		return nil
	}
	o := originalCard{
		Description: ch.Description, Personality: ch.Personality, Core: ch.Core, MesExample: ch.MesExample,
		Strengths: ch.Strengths, Weaknesses: ch.Weaknesses, Scenario: ch.Scenario, Name: ch.Name, Bonds: ch.Bonds,
	}
	if o.Bonds == nil {
		o.Bonds = []store.Bond{}
	}
	raw, _ := json.Marshal(o)
	return codedStorageErr(s.st.SetOriginal(ctx, ch.ID, string(raw)))
}

// mergeBonds keeps every bond they had and adds the new ones with somebody else.
func mergeBonds(had, added []store.Bond) []store.Bond {
	out := append([]store.Bond{}, had...)
	for _, b := range added {
		dup := false
		for _, h := range had {
			dup = dup || prompt.SameName(b.With, h.With) || (prompt.BondIsPlayer(b.With) && prompt.BondIsPlayer(h.With))
		}
		if !dup {
			out = append(out, b)
		}
	}
	return store.CleanBonds(out)
}
