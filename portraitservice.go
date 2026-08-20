package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"ipg/internal/apperr"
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
}

// NewPortraitService builds the service over an open store.
func NewPortraitService(st *store.Store) *PortraitService {
	return &PortraitService{st: st}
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
	if len(data) == 0 {
		return "", nil
	}
	if mime == "" {
		mime = portrait.MIME
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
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
