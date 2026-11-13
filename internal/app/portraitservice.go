package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"sort"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/cards"
	"ipg/internal/imgprompt"
	"ipg/internal/portrait"
	"ipg/internal/store"
)

// maxDataURL caps what the frontend may send.
//
// Base64 inflates by a third, so this is portrait.MaxInput with room for the expansion and
// the header. The real limit is enforced after decoding, on the actual bytes; this one exists
// so a nonsense string is refused before it is decoded.
const maxDataURL = (portrait.MaxInput * 4 / 3) + 1024

// PortraitService stores the faces of the cast.
//
// Portraits cross to the frontend as data URIs rather than being served from a URL: under
// `wails3 dev` the webview is served by Vite, not by the Go asset server, so a Go route would
// exist in a packaged build and not in development — the one place it would be worked on.
// They are also deliberately absent from PlayView, which reloads after every turn: the
// frontend fetches each portrait once and caches it by id and version.
type PortraitService struct {
	st *store.Store
	// fetch downloads a linked image; tests replace it.
	fetch func(ctx context.Context, link string) ([]byte, error)
}

// NewPortraitService builds the service over an open store.
func NewPortraitService(st *store.Store) *PortraitService {
	return &PortraitService{st: st, fetch: fetchImage}
}

// Set normalises an image and stores it against a character, returning the new version.
//
// The input is a data URL exactly as FileReader.readAsDataURL produces it, which is what lets
// the frontend use a plain file input with no Wails dialog API involved.
func (s *PortraitService) Set(ctx context.Context, characterID, dataURL string) (int, error) {
	if strings.TrimSpace(characterID) == "" {
		return 0, apperr.New(apperr.CodeInvalidInput, "no character")
	}
	if len(dataURL) > maxDataURL {
		return 0, apperr.New(apperr.CodeImageUnreadable, "data url is %d bytes", len(dataURL))
	}

	raw, err := decodeDataURL(dataURL)
	if err != nil {
		return 0, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}

	// Whatever arrives becomes a 256px JPEG, so the store only ever holds a portrait already
	// known to decode and already the size it will be drawn at.
	normalized, err := portrait.Normalize(raw)
	if err != nil {
		return 0, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}

	if err := keepStageImage(ctx, s.st, characterID, raw); err != nil {
		return 0, codedStorageErr(err)
	}
	version, err := s.st.SetPortrait(ctx, characterID, portrait.MIME, normalized)
	if err != nil {
		return 0, codedStorageErr(err)
	}
	return version, nil
}

// Clear removes a character's portrait.
func (s *PortraitService) Clear(ctx context.Context, characterID string) error {
	if err := s.st.ClearPortrait(ctx, characterID); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// Get returns a character's portrait as a data URI, or the empty string when they have none.
//
// Having no portrait is a state, not a failure: the UI draws initials instead, so this must
// not be an error the caller has to handle.
func (s *PortraitService) Get(ctx context.Context, characterID string) (string, error) {
	mime, data, err := s.st.Portrait(ctx, characterID)
	if err != nil {
		return "", codedStorageErr(err)
	}
	return imageDataURL(mime, data), nil
}

// decodeDataURL pulls the bytes out of `data:<mime>;base64,<payload>`.
//
// Bare base64 with no header is accepted too, so a caller that already stripped the prefix
// still works; the declared MIME type is ignored entirely, since Normalize decides what the
// image really is by decoding it.
func decodeDataURL(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("no image data")
	}
	if strings.HasPrefix(s, "data:") {
		i := strings.Index(s, ",")
		if i < 0 {
			return nil, fmt.Errorf("malformed data url")
		}
		if !strings.Contains(strings.ToLower(s[:i]), ";base64") {
			return nil, fmt.Errorf("data url is not base64")
		}
		s = s[i+1:]
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("decoding base64: %w", err)
	}
	return raw, nil
}

// MaxExpressions caps how many expression portraits one character keeps; SillyTavern's set
// is 28.
const MaxExpressions = 40

// expressionLabel is a label as stored: lower case, letters, digits, '_' and '-', at most 24
// characters. A file name works ("Joy.png" is "joy"); anything else is "".
func expressionLabel(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.LastIndexAny(s, `/\`); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.LastIndex(s, "."); i > 0 {
		s = s[:i]
	}
	if s == "" || len(s) > 24 {
		return ""
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return ""
		}
	}
	return s
}

// SetExpression stores the portrait for one of a character's expressions (a label such as
// "joy", or a file name such as "joy.png"), returning its new version. A sprite keeps its
// face and its transparency (portrait.NormalizeExpression).
func (s *PortraitService) SetExpression(ctx context.Context, characterID, label, dataURL string) (int, error) {
	label = expressionLabel(label)
	if strings.TrimSpace(characterID) == "" || label == "" {
		return 0, apperr.New(apperr.CodeInvalidInput, "no character or label")
	}
	if len(dataURL) > maxDataURL {
		return 0, apperr.New(apperr.CodeImageUnreadable, "data url is %d bytes", len(dataURL))
	}
	c, err := s.st.Character(ctx, characterID)
	if err != nil {
		return 0, codedStorageErr(err)
	}
	known := false
	for _, e := range c.Expressions {
		known = known || e.Label == label
	}
	if !known && len(c.Expressions) >= MaxExpressions {
		return 0, apperr.New(apperr.CodeInvalidInput, "too many expressions")
	}
	raw, err := decodeDataURL(dataURL)
	if err != nil {
		return 0, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	img, err := expressionImages(raw)
	if err != nil {
		return 0, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	version, err := s.st.SetExpression(ctx, characterID, label, img)
	if err != nil {
		return 0, codedStorageErr(err)
	}
	return version, nil
}

// FetchExpression downloads the image a character's card links to for one expression and
// stores it, returning its version. The frontend calls it once per label, after the user
// asked, so it can show progress.
func (s *PortraitService) FetchExpression(ctx context.Context, characterID, label string) (int, error) {
	c, err := s.st.Character(ctx, characterID)
	if err != nil {
		return 0, codedStorageErr(err)
	}
	label = cards.ExpressionLabel(label)
	link, ok := c.ExpressionLinks[label]
	if !ok {
		return 0, apperr.New(apperr.CodeNotFound, "no link for %q", label)
	}
	raw, err := s.fetch(ctx, link)
	if err != nil {
		return 0, apperr.New(apperr.CodeDownloadFailed, "%v", err)
	}
	img, err := expressionImages(raw)
	if err != nil {
		return 0, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	version, err := s.st.SetExpression(ctx, characterID, label, img)
	if err != nil {
		return 0, codedStorageErr(err)
	}
	return version, nil
}

// maxCardDataURL caps a card, .charx or expression pack sent as a data URL: they may carry
// many images, each bounded again inside (cards.MaxAsset).
const maxCardDataURL = (cards.MaxInput * 4 / 3) + 1024

// CardExpressions is what a card file brought for a character's expressions.
type CardExpressions struct {
	// Links are the images the card links to, for the panel to offer a download.
	Links int `json:"links"`
	// Added are the labels of the images it carried, now stored; Skipped those it could not
	// store (not an image, or past MaxExpressions).
	Added   []string `json:"added"`
	Skipped []string `json:"skipped"`
}

// FromCard reads a card file's expressions for a character already in the world (imported
// before they were kept): it keeps the card's links, and stores the images the card carries
// (a V3 PNG or a .charx), and its picture uncropped for the stage when the character has
// none. Nothing is downloaded.
func (s *PortraitService) FromCard(ctx context.Context, characterID, dataURL string) (CardExpressions, error) {
	out := CardExpressions{Added: []string{}, Skipped: []string{}}
	if len(dataURL) > maxCardDataURL {
		return out, apperr.New(apperr.CodeNotACard, "file too large")
	}
	raw, err := decodeDataURL(dataURL)
	if err != nil {
		return out, apperr.New(apperr.CodeNotACard, "%v", err)
	}
	card, err := cards.Parse(raw)
	if err != nil {
		return out, apperr.New(apperr.CodeNotACard, "%v", err)
	}
	if err := s.st.SetExpressionLinks(ctx, characterID, card.ExpressionLinks); err != nil {
		return out, codedStorageErr(err)
	}
	out.Links = len(card.ExpressionLinks)
	// A character imported before the stage has no uncropped picture: the card's own is it.
	// The portrait itself is left alone.
	if len(card.Image) > 0 {
		c, err := s.st.Character(ctx, characterID)
		if err != nil {
			return out, codedStorageErr(err)
		}
		if !c.HasStageImage {
			if err := keepStageImage(ctx, s.st, characterID, card.Image); err != nil {
				return out, codedStorageErr(err)
			}
		}
	}
	out.Added, out.Skipped, err = storeExpressions(ctx, s.st, characterID, card.ExpressionImages)
	return out, err
}

// SetExpressionsFromZip stores an expression pack: a ZIP of images named after their
// expressions, as SillyTavern shares them. Added lists the labels stored; Skipped the files
// that are no usable label, not an image, or past MaxExpressions.
func (s *PortraitService) SetExpressionsFromZip(ctx context.Context, characterID, dataURL string) (CardExpressions, error) {
	out := CardExpressions{Added: []string{}, Skipped: []string{}}
	if len(dataURL) > maxCardDataURL {
		return out, apperr.New(apperr.CodeImageUnreadable, "file too large")
	}
	raw, err := decodeDataURL(dataURL)
	if err != nil {
		return out, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	pack, bad, err := cards.ExpressionPack(raw)
	if err != nil {
		return out, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	out.Added, out.Skipped, err = storeExpressions(ctx, s.st, characterID, pack)
	out.Skipped = append(bad, out.Skipped...)
	return out, err
}

// storeExpressions normalises and stores images by label, in label order, while the
// character has room (MaxExpressions; replacing one they have always fits).
func storeExpressions(ctx context.Context, st *store.Store, characterID string, images map[string][]byte) ([]string, []string, error) {
	added, skipped := []string{}, []string{}
	if len(images) == 0 {
		return added, skipped, nil
	}
	c, err := st.Character(ctx, characterID)
	if err != nil {
		return added, skipped, codedStorageErr(err)
	}
	have := map[string]bool{}
	for _, e := range c.Expressions {
		have[e.Label] = true
	}
	labels := make([]string, 0, len(images))
	for l := range images {
		labels = append(labels, l)
	}
	sort.Strings(labels)
	for _, l := range labels {
		img, err := expressionImages(images[l])
		if err != nil || (!have[l] && len(have) >= MaxExpressions) {
			skipped = append(skipped, l)
			continue
		}
		if _, err := st.SetExpression(ctx, characterID, l, img); err != nil {
			return added, skipped, codedStorageErr(err)
		}
		have[l] = true
		added = append(added, l)
	}
	return added, skipped, nil
}

// expressionLabels is every label a character's expression may have: SillyTavern's, then
// their own.
func expressionLabels(c store.Character) []string {
	labels := slices.Clone(imgprompt.ExpressionLabels)
	for _, e := range c.Expressions {
		if !slices.Contains(labels, e.Label) {
			labels = append(labels, e.Label)
		}
	}
	return labels
}

// FaceImport is where an image added to a character's expressions went.
type FaceImport struct {
	// Label is the expression it was stored under, or "" when it could not be told: then
	// nothing was stored, and the panel asks the user.
	Label string `json:"label"`
	// Version is the stored expression's new version.
	Version int `json:"version"`
}

// AddExpressionImage stores an image made for one of a character's expressions, telling which
// from its file name when that is an expression ("joy.png"), else from the prompt an image
// tool wrote into it (InvokeAI names its files by id, but keeps the prompt), matched against
// the expression tags the image prompts use. Only SillyTavern's labels and those the
// character has are candidates, so an id is never taken for a label.
func (s *PortraitService) AddExpressionImage(ctx context.Context, characterID, fileName, dataURL string) (FaceImport, error) {
	if len(dataURL) > maxDataURL {
		return FaceImport{}, apperr.New(apperr.CodeImageUnreadable, "data url is %d bytes", len(dataURL))
	}
	c, err := s.st.Character(ctx, characterID)
	if err != nil {
		return FaceImport{}, codedStorageErr(err)
	}
	labels := expressionLabels(c)
	label := expressionLabel(fileName)
	if !slices.Contains(labels, label) {
		raw, err := decodeDataURL(dataURL)
		if err != nil {
			return FaceImport{}, apperr.New(apperr.CodeImageUnreadable, "%v", err)
		}
		label = expressionLabel(imgprompt.LabelOf(cards.ImagePrompt(raw), labels))
	}
	if label == "" {
		return FaceImport{}, nil
	}
	v, err := s.SetExpression(ctx, characterID, label, dataURL)
	if err != nil {
		return FaceImport{}, err
	}
	return FaceImport{Label: label, Version: v}, nil
}

// ClearExpression removes one of a character's expression portraits.
func (s *PortraitService) ClearExpression(ctx context.Context, characterID, label string) error {
	if err := s.st.DeleteExpression(ctx, characterID, expressionLabel(label)); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// GetExpression returns one expression portrait as a data URI, or "" when there is none.
func (s *PortraitService) GetExpression(ctx context.Context, characterID, label string) (string, error) {
	mime, data, err := s.st.ExpressionImage(ctx, characterID, expressionLabel(label))
	if err == store.ErrNotFound {
		return "", nil
	}
	if err != nil {
		return "", codedStorageErr(err)
	}
	return imageDataURL(mime, data), nil
}

// expressionImages makes both pictures of an expression from what arrived: the avatar crop
// (the face) and the whole sprite for the stage.
func expressionImages(raw []byte) (store.ExpressionImages, error) {
	avatar, mime, err := portrait.NormalizeExpression(raw)
	if err != nil {
		return store.ExpressionImages{}, err
	}
	sprite, spriteMime, err := portrait.NormalizeSprite(raw)
	if err != nil {
		return store.ExpressionImages{}, err
	}
	return store.ExpressionImages{Mime: mime, Avatar: avatar, SpriteMime: spriteMime, Sprite: sprite}, nil
}

// keepStageImage keeps a main picture whole for the stage. One that will not scale is simply
// not kept: the stage then frames the avatar portrait instead.
func keepStageImage(ctx context.Context, st *store.Store, characterID string, raw []byte) error {
	img, mime, err := portrait.NormalizeSprite(raw)
	if err != nil {
		return st.SetStageImage(ctx, characterID, "", nil)
	}
	return st.SetStageImage(ctx, characterID, mime, img)
}

// GetSprite returns one expression's whole sprite as a data URI, or "" when none is kept.
func (s *PortraitService) GetSprite(ctx context.Context, characterID, label string) (string, error) {
	mime, data, err := s.st.ExpressionSprite(ctx, characterID, expressionLabel(label))
	if err == store.ErrNotFound {
		return "", nil
	}
	if err != nil {
		return "", codedStorageErr(err)
	}
	return imageDataURL(mime, data), nil
}

// GetStage returns a character's whole main picture as a data URI, or "" when none is kept.
func (s *PortraitService) GetStage(ctx context.Context, characterID string) (string, error) {
	mime, data, err := s.st.StageImage(ctx, characterID)
	if err == store.ErrNotFound {
		return "", nil
	}
	if err != nil {
		return "", codedStorageErr(err)
	}
	return imageDataURL(mime, data), nil
}
