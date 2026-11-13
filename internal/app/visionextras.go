package app

import (
	"context"

	"ipg/internal/apperr"
	"ipg/internal/capture"
	"ipg/internal/llm"
	"ipg/internal/portrait"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// Smaller features of a model that can see (M16). Each is gated by SettingsService.vision,
// reads a picture once and suggests: nothing a picture suggests is stored until the user keeps
// it.

// SuggestExpression looks at a face image (a data URL) the Expressions panel could not label
// and suggests one of the character's labels. Nothing is stored: the panel offers it.
func (s *ChatService) SuggestExpression(ctx context.Context, characterID, dataURL string) (string, error) {
	c, err := s.st.Character(ctx, characterID)
	if err != nil {
		return "", codedStorageErr(err)
	}
	if s.settings.llmClient() == nil {
		return "", apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	if !s.settings.vision(ctx) {
		return "", apperr.New(apperr.CodeNoVision, "the server reads no images")
	}
	if len(dataURL) > maxDataURL {
		return "", apperr.New(apperr.CodeImageUnreadable, "data url is %d bytes", len(dataURL))
	}
	raw, err := decodeDataURL(dataURL)
	if err != nil {
		return "", apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	// The head of a tall sprite, small: the face is what is judged.
	face, mime, err := portrait.NormalizeExpression(raw)
	if err != nil {
		return "", apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	in := prompt.ExpressionPickInput{Name: c.Name, Labels: expressionLabels(c)}
	var label string
	err = s.queue.run(ctx, c.WorldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		msgs, grammar := prompt.BuildExpressionPick(in, imageDataURL(mime, face))
		t := 0.1
		res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Expression, Messages: msgs, MaxTokens: prompt.ExpressionPickMaxTokens,
			Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar})
		if ctx.Err() != nil {
			return apperr.New(apperr.CodeLLMAborted, "stopped")
		}
		if err != nil {
			return err
		}
		got, perr := prompt.ParseExpressionPick(res.Text, in)
		s.capture(capture.Record{Purpose: capture.Expression, WorldID: c.WorldID, MsgIdx: -1,
			Messages: llm.WithoutImages(msgs), Grammar: grammar}, in, res.Text, got, perr)
		if perr != nil {
			return apperr.New(apperr.CodeLLMBadResponse, "%v", perr)
		}
		label = got
		return nil
	})
	return label, err
}

// ReadBackdrop looks at a place's backdrop and suggests a description, whether it is indoors,
// and named parts it lacks. Nothing is stored: the Map panel offers each to keep.
func (s *ChatService) ReadBackdrop(ctx context.Context, locationID string) (prompt.BackdropReading, error) {
	l, err := s.st.Location(ctx, locationID)
	if err != nil {
		return prompt.BackdropReading{}, codedStorageErr(err)
	}
	if s.settings.llmClient() == nil {
		return prompt.BackdropReading{}, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	if !s.settings.vision(ctx) {
		return prompt.BackdropReading{}, apperr.New(apperr.CodeNoVision, "the server reads no images")
	}
	mime, data, err := s.st.Backdrop(ctx, locationID)
	if err != nil || len(data) == 0 {
		return prompt.BackdropReading{}, apperr.New(apperr.CodeInvalidInput, "the place has no backdrop")
	}
	in := prompt.BackdropReadInput{Place: l.Name, Description: l.Description, Spots: l.Spots}
	var out prompt.BackdropReading
	err = s.queue.run(ctx, l.WorldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		msgs, grammar := prompt.BuildBackdropRead(in, imageDataURL(mime, data))
		t := 0.3
		res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.Backdrop, Messages: msgs, MaxTokens: prompt.BackdropReadMaxTokens,
			Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar})
		if ctx.Err() != nil {
			return apperr.New(apperr.CodeLLMAborted, "stopped")
		}
		if err != nil {
			return err
		}
		got, perr := prompt.ParseBackdropRead(res.Text, in)
		s.capture(capture.Record{Purpose: capture.Backdrop, WorldID: l.WorldID, MsgIdx: -1,
			Messages: llm.WithoutImages(msgs), Grammar: grammar}, in, res.Text, got, perr)
		if perr != nil {
			return apperr.New(apperr.CodeLLMBadResponse, "%v", perr)
		}
		out = got
		return nil
	})
	return out, err
}

// ReadPortraitOutfit looks at a character's picture for what they wear: the detailed outfit
// tags (image prompts only) are stored for the outfit the tracker has, and the short phrase
// becomes the tracker's outfit only when nothing tracks it yet (as the card tidy seeds it).
// Like "Read the portrait", it stores what it reads; the tags are overwritten, the tracker
// never is.
func (s *ChatService) ReadPortraitOutfit(ctx context.Context, characterID string) (store.Character, error) {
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
	in := prompt.PortraitOutfitInput{Name: c.Name}
	err = s.queue.run(ctx, c.WorldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		msgs, grammar := prompt.BuildPortraitOutfit(in, image)
		t := 0.2
		res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.PortraitOutfit, Messages: msgs, MaxTokens: prompt.PortraitOutfitMaxTokens,
			Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar})
		if ctx.Err() != nil {
			return apperr.New(apperr.CodeLLMAborted, "stopped")
		}
		if err != nil {
			return err
		}
		got, perr := prompt.ParsePortraitOutfit(res.Text, in)
		s.capture(capture.Record{Purpose: capture.PortraitOutfit, WorldID: c.WorldID, MsgIdx: -1,
			Messages: llm.WithoutImages(msgs), Grammar: grammar}, in, res.Text, got, perr)
		if perr != nil {
			return apperr.New(apperr.CodeLLMBadResponse, "%v", perr)
		}
		ch, err := s.st.Character(ctx, c.ID)
		if err != nil {
			return codedStorageErr(err)
		}
		if err := s.seedCardState(ctx, ch, got.Outfit, nil); err != nil {
			return err
		}
		if got.Tags != "" {
			wearing, err := trackedOutfit(ctx, s.st, ch)
			if err != nil {
				return err
			}
			return codedStorageErr(s.st.SetCharacterOutfit(ctx, ch.ID, got.Tags, wearing))
		}
		return nil
	})
	if err != nil {
		return store.Character{}, err
	}
	return s.st.Character(ctx, characterID)
}

// ExpressionCheck is the verdict on one of a character's expression images.
type ExpressionCheck struct {
	Label string `json:"label"`
	prompt.ImageCheck
}

// EventImageCheckProgress reports progress while a character's pictures are checked.
const EventImageCheckProgress = "imagecheck.progress"

// ImageCheckProgress is the payload of EventImageCheckProgress.
type ImageCheckProgress struct {
	CharacterID string `json:"characterId"`
	Done        int    `json:"done"`
	Total       int    `json:"total"`
}

// CheckExpressions looks at each of a character's expression images and says whether it keeps
// their look (the appearance tags) and shows the expression it is filed under. It only warns:
// nothing is changed. Stop keeps the verdicts so far.
func (s *ChatService) CheckExpressions(ctx context.Context, characterID string) ([]ExpressionCheck, error) {
	c, err := s.st.Character(ctx, characterID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	if s.settings.llmClient() == nil {
		return nil, apperr.New(apperr.CodeNoModel, "no endpoint configured")
	}
	if !s.settings.vision(ctx) {
		return nil, apperr.New(apperr.CodeNoVision, "the server reads no images")
	}
	out := []ExpressionCheck{}
	labels := make([]string, 0, len(c.Expressions))
	for _, e := range c.Expressions {
		labels = append(labels, e.Label)
	}
	err = s.queue.run(ctx, c.WorldID, func(ctx context.Context) error {
		client := s.settings.llmClient()
		if client == nil {
			return apperr.New(apperr.CodeNoModel, "no endpoint configured")
		}
		for i, label := range labels {
			s.queue.report(EventImageCheckProgress, ImageCheckProgress{CharacterID: c.ID, Done: i, Total: len(labels)})
			mime, data, err := s.st.ExpressionImage(ctx, c.ID, label)
			if err != nil || len(data) == 0 {
				continue
			}
			in := prompt.ImageCheckInput{Name: c.Name, Appearance: c.Appearance, Expression: label}
			msgs, grammar := prompt.BuildImageCheck(in, imageDataURL(mime, data))
			t := 0.1
			res, err := client.Chat(ctx, llm.ChatRequest{Purpose: capture.ImageCheck, Messages: msgs, MaxTokens: prompt.ImageCheckMaxTokens,
				Samplers: llm.Samplers{Temperature: &t}, Grammar: grammar})
			if ctx.Err() != nil {
				return apperr.New(apperr.CodeLLMAborted, "stopped")
			}
			if err != nil {
				return err
			}
			got, perr := prompt.ParseImageCheck(res.Text, in)
			s.capture(capture.Record{Purpose: capture.ImageCheck, WorldID: c.WorldID, MsgIdx: -1,
				Messages: llm.WithoutImages(msgs), Grammar: grammar}, in, res.Text, got, perr)
			if perr != nil {
				continue // no verdict on this one
			}
			out = append(out, ExpressionCheck{Label: label, ImageCheck: got})
		}
		s.queue.report(EventImageCheckProgress, ImageCheckProgress{CharacterID: c.ID, Done: len(labels), Total: len(labels)})
		return nil
	})
	if err != nil && apperr.CodeOf(err) != apperr.CodeLLMAborted {
		return nil, err
	}
	return out, nil
}
