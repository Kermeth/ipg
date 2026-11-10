package app

import (
	"context"
	"encoding/base64"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/portrait"
)

// Backdrops: a picture per place, drawn behind the stage while a scene is there. They live on
// PortraitService with the other pictures; every one goes through portrait.NormalizeBackdrop,
// so the store only holds a JPEG already known to decode, at most BackdropBox wide.

// SetBackdrop stores a place's backdrop from an image file (as a data URL) and returns its new
// version.
func (s *PortraitService) SetBackdrop(ctx context.Context, locationID, dataURL string) (int, error) {
	if len(dataURL) > maxDataURL {
		return 0, apperr.New(apperr.CodeImageUnreadable, "data url is %d bytes", len(dataURL))
	}
	raw, err := decodeDataURL(dataURL)
	if err != nil {
		return 0, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	return s.storeBackdrop(ctx, locationID, raw)
}

// FetchBackdrop downloads a place's backdrop from an https link (through the same guarded
// client as expression packs: nothing on this machine or its network) and returns its new
// version.
func (s *PortraitService) FetchBackdrop(ctx context.Context, locationID, link string) (int, error) {
	raw, err := s.fetch(ctx, strings.TrimSpace(link))
	if err != nil {
		return 0, apperr.New(apperr.CodeDownloadFailed, "%v", err)
	}
	return s.storeBackdrop(ctx, locationID, raw)
}

func (s *PortraitService) storeBackdrop(ctx context.Context, locationID string, raw []byte) (int, error) {
	img, err := portrait.NormalizeBackdrop(raw)
	if err != nil {
		return 0, apperr.New(apperr.CodeImageUnreadable, "%v", err)
	}
	version, err := s.st.SetBackdrop(ctx, locationID, portrait.MIME, img)
	if err != nil {
		return 0, codedStorageErr(err)
	}
	return version, nil
}

// ClearBackdrop removes a place's backdrop.
func (s *PortraitService) ClearBackdrop(ctx context.Context, locationID string) error {
	return codedStorageErr(s.st.ClearBackdrop(ctx, locationID))
}

// GetBackdrop returns a place's backdrop as a data URL, or "" when it has none.
func (s *PortraitService) GetBackdrop(ctx context.Context, locationID string) (string, error) {
	mime, data, err := s.st.Backdrop(ctx, locationID)
	if err != nil {
		return "", codedStorageErr(err)
	}
	return imageDataURL(mime, data), nil
}

// imageDataURL writes stored image bytes as a data URL, or "" for none. The stored type is
// trusted only if it is an image type this app writes: an imported archive could carry any
// text there, and it lands in the page.
func imageDataURL(mime string, data []byte) string {
	if len(data) == 0 {
		return ""
	}
	switch mime {
	case portrait.MIME, portrait.MIMEPNG:
	default:
		mime = portrait.MIME
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}
