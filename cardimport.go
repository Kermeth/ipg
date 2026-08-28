package main

import (
	"context"
	"encoding/base64"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/cards"
	"ipg/internal/portrait"
	"ipg/internal/store"
)

// reading a SillyTavern card, and dropping the parts of that format whose purpose
// is to override this app's own agent instructions.
//
// Split out of characterservice.go, which had grown to 769 lines holding four
// unrelated jobs. CharacterService is one type across these files, the shape
// canoncompose.go established and sessionservice.go's fourteen files follow.

// ImportedCard is a card read from a file, as a draft. Nothing is stored.
type ImportedCard struct {
	Name    string     `json:"name"`
	Persona string     `json:"persona"`
	Card    store.Card `json:"card"`
	// Notes is the card's own prose, ready for the composer.
	//
	// SillyTavern has three descriptive fields where this app has eight, so a direct mapping
	// necessarily leaves five empty and puts the whole description in Background. Returning
	// the source as notes means one click can do the filing properly — and because the direct
	// mapping still happens, an import with no model reachable is unchanged.
	Notes string `json:"notes"`
	// PortraitDataURL is the image the card travelled in, already normalised. Returned rather
	// than written, so the whole import stays a draft — committing the picture while the text
	// is still provisional is an inconsistency people notice.
	PortraitDataURL string `json:"portraitDataUrl"`
	// Shortened names the fields the length cap trimmed, because silently losing the end of
	// somebody's paragraph is worse than saying so.
	Shortened []string `json:"shortened"`
	ErrorCode string   `json:"errorCode"`
}

// Import reads a SillyTavern card and returns it as an unsaved draft.
//
// Everything hostile about the format is handled in internal/cards, which drops the fields
// whose purpose is to override this app's own agent instructions. Nothing here re-admits them.
func (s *CharacterService) Import(ctx context.Context, dataURL string) (ImportedCard, error) {
	if len(dataURL) > maxDataURL {
		return ImportedCard{ErrorCode: apperr.CodeNotACard}, nil
	}
	raw, err := decodeDataURL(dataURL)
	if err != nil {
		return ImportedCard{ErrorCode: apperr.CodeNotACard}, nil
	}

	imported, err := cards.Parse(raw)
	if err != nil {
		return ImportedCard{ErrorCode: apperr.CodeNotACard}, nil
	}

	card := store.Card{
		Appearance:    imported.Card.Appearance,
		Manner:        imported.Card.Manner,
		Background:    imported.Card.Background,
		Beliefs:       imported.Card.Beliefs,
		Fears:         imported.Card.Fears,
		Relationships: imported.Card.Relationships,
		Secrets:       imported.Card.Secrets,
		Speech:        imported.Card.Speech,
	}
	out := ImportedCard{
		Name:      store.TrimField(imported.Name),
		Persona:   store.TrimField(imported.Persona),
		Notes:     store.TrimNotes(imported.Notes),
		Shortened: []string{},
	}
	if out.Notes != strings.TrimSpace(imported.Notes) {
		out.Shortened = append(out.Shortened, "notes")
	}

	// Trimmed with the same rule the store applies, so what the editor shows is what would be
	// saved — and reported, field by field, rather than quietly cut.
	trimmed := store.Card{}
	for i, f := range (&card).Fields() {
		short := store.TrimField(*f)
		if short != strings.TrimSpace(*f) {
			out.Shortened = append(out.Shortened, cardFieldNames[i])
		}
		*(&trimmed).Fields()[i] = short
	}
	out.Card = trimmed

	// The card brings its own picture, normalised now so the editor previews exactly what
	// would be stored. An unusable image costs the portrait and nothing else.
	if len(imported.Image) > 0 {
		if jpeg, err := portrait.Normalize(imported.Image); err == nil {
			out.PortraitDataURL = "data:" + portrait.MIME + ";base64," +
				base64.StdEncoding.EncodeToString(jpeg)
		}
	}
	return out, nil
}

// cardFieldNames labels the fields for Shortened, in the same order as store.Card.Fields.
var cardFieldNames = []string{
	"appearance", "manner", "background", "beliefs",
	"fears", "relationships", "secrets", "speech",
}
