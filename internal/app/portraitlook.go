package app

import (
	"context"
	"errors"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Reading a character's look from their portrait, only when the server has a vision model
// (SettingsService.vision). One call (prompt.BuildPortraitLook) rewrites the description's
// "Look:" paragraph and the appearance tags from the picture. The description it replaces is
// kept as the card's original, so RestoreCard puts it back; the tags replace the old ones as
// "Draft" does.

// ReadPortrait looks at a character's picture and writes their look from it. The whole
// picture (the stage image) is read when there is one, else the portrait. A server without
// vision is ERR_NO_VISION and a character with no picture ERR_INVALID_INPUT; nothing is sent
// either way.
func (s *ChatService) ReadPortrait(ctx context.Context, characterID string) (store.Character, error) {
	c, err := s.st.Character(ctx, characterID)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	if s.settings.llmClient() == nil {
		return store.Character{}, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	if !s.settings.vision(ctx) {
		return store.Character{}, apperr.New(apperr.CodeNoVision, "the server reads no images")
	}
	image, err := s.pictureOf(ctx, c.ID)
	if err != nil {
		return store.Character{}, err
	}
	if image == "" {
		return store.Character{}, apperr.New(apperr.CodeInvalidInput, "no picture to read")
	}
	err = s.queue.run(ctx, c.WorldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		// Reread inside the queue: an edit saved while the call waited is what gets spliced.
		ch, err := s.st.Character(ctx, c.ID)
		if err != nil {
			return codedStorageErr(err)
		}
		look, err := s.portraitLookCall(ctx, client, ch, image)
		if err != nil {
			return err
		}
		if look.Look != "" {
			if err := s.keepOriginal(ctx, ch); err != nil {
				return err
			}
			f := fieldsOf(ch)
			f.Description = prompt.SpliceLook(ch.Description, look.Look)
			if _, err := s.st.UpdateCharacter(ctx, ch.ID, f); err != nil {
				return codedStorageErr(err)
			}
		}
		if look.Appearance != "" {
			return codedStorageErr(s.st.SetCharacterAppearance(ctx, ch.ID, look.Appearance))
		}
		return nil
	})
	if err != nil {
		return store.Character{}, err
	}
	return s.st.Character(ctx, characterID)
}

// pictureOf is a character's whole picture as a data URL, else their portrait, else "".
func (s *ChatService) pictureOf(ctx context.Context, characterID string) (string, error) {
	mime, data, err := s.st.StageImage(ctx, characterID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", codedStorageErr(err)
	}
	if len(data) == 0 {
		if mime, data, err = s.st.Portrait(ctx, characterID); err != nil {
			return "", codedStorageErr(err)
		}
	}
	return imageDataURL(mime, data), nil
}

// portraitLookCall runs one portrait call and reads its answer. The record keeps the
// messages without the picture: the character is in the store, and a capture stays small.
func (s *ChatService) portraitLookCall(ctx context.Context, client *llm.Client, c store.Character, image string) (prompt.PortraitLook, error) {
	in := prompt.PortraitLookInput{Name: c.Name, Look: prompt.LookOf(c.Description), Description: c.Description,
		Appearance: c.Appearance}
	msgs, grammar := prompt.BuildPortraitLook(in, image)
	t := 0.2
	res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.PortraitLook,
		Messages:  msgs,
		MaxTokens: prompt.PortraitLookMaxTokens,
		Samplers:  llm.Samplers{Temperature: &t},
		Grammar:   grammar,
	})
	if ctx.Err() != nil {
		return prompt.PortraitLook{}, apperr.New(apperr.CodeLLMAborted, "stopped")
	}
	if err != nil {
		return prompt.PortraitLook{}, err
	}
	look, err := prompt.ParsePortraitLook(res.Text, in)
	s.capture(capture.Record{Purpose: capture.PortraitLook, WorldID: c.WorldID, MsgIdx: -1,
		Messages: llm.WithoutImages(msgs), Grammar: grammar}, in, res.Text, look, err)
	if err != nil {
		return prompt.PortraitLook{}, apperr.New(apperr.CodeLLMBadResponse, "%v", err)
	}
	return look, nil
}
