package app

import (
	"context"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/imgprompt"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// ImageService writes image prompts the user copies into an image tool (InvokeAI), where
// their own style preset adds quality, artist and safety tags and the negative. Nothing
// here calls a model: prompts are assembled from app state, so they can be copied while the
// story model is unloaded and the GPU is free for the image model. The story prompts never
// see any of it.
type ImageService struct {
	st *store.Store
}

// NewImageService builds the service over an open store.
func NewImageService(st *store.Store) *ImageService { return &ImageService{st: st} }

// CharacterImage is a character's prompt and what it dressed them in.
type CharacterImage struct {
	Prompt imgprompt.Prompt `json:"prompt"`
	// Wearing is the tracker's outfit now.
	Wearing string `json:"wearing"`
	// Detailed: the prompt used the detailed outfit. Stale: there is one, but it was written
	// for another tracked outfit, so the prompt used Wearing.
	Detailed bool `json:"detailed"`
	Stale    bool `json:"stale"`
}

// CharacterPrompt writes a prompt of a character: kind is portrait, sprite or expressions;
// expression is the label a portrait or sprite shows ("" for none), labels the set an
// expressions prompt makes. They wear their detailed outfit while it was written for the
// tracked one, else the tracked one.
func (s *ImageService) CharacterPrompt(ctx context.Context, characterID, kind, expression string, labels []string) (CharacterImage, error) {
	k := imgprompt.Kind(kind)
	if k != imgprompt.Portrait && k != imgprompt.Sprite && k != imgprompt.Expressions {
		return CharacterImage{}, apperr.New(apperr.CodeInvalidInput, "kind %q", kind)
	}
	c, err := s.st.Character(ctx, characterID)
	if err != nil {
		return CharacterImage{}, codedStorageErr(err)
	}
	wearing, err := trackedOutfit(ctx, s.st, c)
	if err != nil {
		return CharacterImage{}, err
	}
	out := CharacterImage{Wearing: wearing}
	outfit := wearing
	if c.OutfitTags != "" {
		if c.OutfitFrom == wearing {
			outfit, out.Detailed = c.OutfitTags, true
		} else {
			out.Stale = true
		}
	}
	out.Prompt = imgprompt.Build(imgprompt.Input{
		Kind: k, Appearance: c.Appearance, Outfit: outfit,
		Expression: expression, Labels: labels,
	})
	return out, nil
}

// SaveOutfit stores a detailed outfit written by hand, for what the tracker says they wear
// now; "" forgets it.
func (s *ImageService) SaveOutfit(ctx context.Context, characterID, tags string) (store.Character, error) {
	c, err := s.st.Character(ctx, characterID)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	wearing, err := trackedOutfit(ctx, s.st, c)
	if err != nil {
		return store.Character{}, err
	}
	if strings.TrimSpace(tags) == "" {
		wearing = ""
	}
	if err := s.st.SetCharacterOutfit(ctx, c.ID, imgprompt.Clip(tags, maxOutfitText), wearing); err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	return s.st.Character(ctx, characterID)
}

// maxOutfitText caps a detailed outfit written by hand.
const maxOutfitText = 1000

// trackedOutfit is what the tracker says a character wears in the open scene, whitespace
// collapsed as stored.
func trackedOutfit(ctx context.Context, st *store.Store, c store.Character) (string, error) {
	states, err := st.States(ctx, c.WorldID)
	if err != nil {
		return "", codedStorageErr(err)
	}
	sc, err := st.OpenScene(ctx, c.WorldID)
	if err != nil {
		return "", codedStorageErr(err)
	}
	return strings.Join(strings.Fields(visibleOutfit(states[c.ID], sc.ID)), " "), nil
}

// BackdropPrompt writes a prompt of a place with nobody in it, lit for the world's clock.
func (s *ImageService) BackdropPrompt(ctx context.Context, locationID string) (imgprompt.Prompt, error) {
	l, err := s.st.Location(ctx, locationID)
	if err != nil {
		return imgprompt.Prompt{}, codedStorageErr(err)
	}
	w, err := s.st.World(ctx, l.WorldID)
	if err != nil {
		return imgprompt.Prompt{}, codedStorageErr(err)
	}
	return imgprompt.Build(imgprompt.Input{
		Kind: imgprompt.Backdrop, Place: l.Name, Description: l.Description, Indoors: l.Indoors,
		Minute: ((w.Clock % (24 * 60)) + 24*60) % (24 * 60),
	}), nil
}

// DraftAppearance asks the model for how a character looks, as image tags, and stores it over
// whatever was there. A character with no description is ERR_INVALID_INPUT.
func (s *ChatService) DraftAppearance(ctx context.Context, characterID string) (store.Character, error) {
	c, err := s.st.Character(ctx, characterID)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	if strings.TrimSpace(c.Description) == "" {
		return store.Character{}, apperr.New(apperr.CodeInvalidInput, "no description to read")
	}
	err = s.queue.run(ctx, c.WorldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		look, err := s.appearanceCall(ctx, client, c)
		if err != nil {
			return err
		}
		return codedStorageErr(s.st.SetCharacterAppearance(ctx, c.ID, look))
	})
	if err != nil {
		return store.Character{}, err
	}
	return s.st.Character(ctx, characterID)
}

// appearanceCall runs one appearance call and reads its answer.
func (s *ChatService) appearanceCall(ctx context.Context, client *llm.Client, c store.Character) (string, error) {
	in := prompt.AppearanceInput{Name: c.Name, Description: c.Description}
	msgs, grammar := prompt.BuildAppearance(in)
	t := 0.2
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Appearance,
		Messages:  msgs,
		MaxTokens: prompt.AppearanceMaxTokens,
		Samplers:  llm.Samplers{Temperature: &t},
		Grammar:   grammar,
	})
	if err != nil {
		return "", err
	}
	look, err := prompt.ParseAppearance(res.Text, in)
	s.capture(capture.Record{Purpose: capture.Appearance, WorldID: c.WorldID, MsgIdx: -1, Messages: msgs, Grammar: grammar},
		in, res.Text, look, err)
	if err != nil {
		return "", apperr.New(apperr.CodeLLMBadResponse, "%v", err)
	}
	return look, nil
}

// seedAppearance drafts an appearance and a detailed outfit for a freshly tidied character
// who has none. A failure costs that field, never the import.
func (s *ChatService) seedAppearance(ctx context.Context, client *llm.Client, characterID string) {
	c, err := s.st.Character(ctx, characterID)
	if err != nil || strings.TrimSpace(c.Description) == "" {
		return
	}
	if c.Appearance == "" {
		if look, err := s.appearanceCall(ctx, client, c); err == nil {
			_ = s.st.SetCharacterAppearance(ctx, c.ID, look)
		}
	}
	if c.OutfitTags == "" {
		wearing, err := trackedOutfit(ctx, s.st, c)
		if err != nil {
			return
		}
		if tags, err := s.outfitCall(ctx, client, c, wearing); err == nil {
			_ = s.st.SetCharacterOutfit(ctx, c.ID, tags, wearing)
		}
	}
}

// DraftOutfit asks the model for what a character wears now, in detail, as image tags, and
// stores it for the tracked outfit.
func (s *ChatService) DraftOutfit(ctx context.Context, characterID string) (store.Character, error) {
	c, err := s.st.Character(ctx, characterID)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	wearing, err := trackedOutfit(ctx, s.st, c)
	if err != nil {
		return store.Character{}, err
	}
	if wearing == "" && strings.TrimSpace(c.Description) == "" {
		return store.Character{}, apperr.New(apperr.CodeInvalidInput, "nothing to read an outfit from")
	}
	err = s.queue.run(ctx, c.WorldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		tags, err := s.outfitCall(ctx, client, c, wearing)
		if err != nil {
			return err
		}
		return codedStorageErr(s.st.SetCharacterOutfit(ctx, c.ID, tags, wearing))
	})
	if err != nil {
		return store.Character{}, err
	}
	return s.st.Character(ctx, characterID)
}

// outfitCall runs one outfit call and reads its answer.
func (s *ChatService) outfitCall(ctx context.Context, client *llm.Client, c store.Character, wearing string) (string, error) {
	in := prompt.OutfitInput{Name: c.Name, Outfit: wearing, Description: c.Description}
	msgs, grammar := prompt.BuildOutfit(in)
	t := 0.2
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Outfit,
		Messages:  msgs,
		MaxTokens: prompt.OutfitMaxTokens,
		Samplers:  llm.Samplers{Temperature: &t},
		Grammar:   grammar,
	})
	if err != nil {
		return "", err
	}
	tags, err := prompt.ParseOutfit(res.Text, in)
	s.capture(capture.Record{Purpose: capture.Outfit, WorldID: c.WorldID, MsgIdx: -1, Messages: msgs, Grammar: grammar},
		in, res.Text, tags, err)
	if err != nil {
		return "", apperr.New(apperr.CodeLLMBadResponse, "%v", err)
	}
	return tags, nil
}
