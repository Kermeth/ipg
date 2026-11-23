package app

import (
	"context"
	"errors"
	"strings"
	"sync"

	"ipg/internal/apperr"
	"ipg/internal/cards"
	"ipg/internal/portrait"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// defaultPlayerName is who a world's player is until somebody renames them.
const defaultPlayerName = "You"

// CharacterService owns a world's cast: cards, the player, imports.
type CharacterService struct {
	st *store.Store
}

// NewCharacterService builds the service over an open store.
func NewCharacterService(st *store.Store) *CharacterService { return &CharacterService{st: st} }

// List returns a world's cast, the player first.
func (s *CharacterService) List(ctx context.Context, worldID string) ([]store.Character, error) {
	cs, err := s.st.Characters(ctx, worldID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	return cs, nil
}

// Get returns one character.
func (s *CharacterService) Get(ctx context.Context, id string) (store.Character, error) {
	c, err := s.st.Character(ctx, id)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	return c, nil
}

// Create adds a character to a world.
func (s *CharacterService) Create(ctx context.Context, worldID string, f store.CharacterFields) (store.Character, error) {
	if blank(f.Name) {
		return store.Character{}, apperr.New(apperr.CodeInvalidInput, "character name is empty")
	}
	c, err := s.st.CreateCharacter(ctx, worldID, f, "")
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	return c, nil
}

// Update rewrites a character's card.
func (s *CharacterService) Update(ctx context.Context, id string, f store.CharacterFields) (store.Character, error) {
	if blank(f.Name) {
		return store.Character{}, apperr.New(apperr.CodeInvalidInput, "character name is empty")
	}
	// The player is never known by a role: the narrator calls them "you".
	if cur, err := s.st.Character(ctx, id); err == nil && cur.IsPlayer {
		f.Role = ""
	}
	c, err := s.st.UpdateCharacter(ctx, id, f)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	return c, nil
}

// NamePlayer names the world's player and, when description is not blank, describes them,
// leaving the rest of their card as it is. The Begin panel asks for it while the player is
// still defaultPlayerName: every prompt names the player, and "Write its opening for You"
// read as second person, so an unnamed player pulled the story into "you" and memory kept
// "You llegó".
func (s *CharacterService) NamePlayer(ctx context.Context, worldID, name, description string) (store.Character, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return store.Character{}, apperr.New(apperr.CodeInvalidInput, "player name is empty")
	}
	player, err := ensurePlayer(ctx, s.st, worldID)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	chars, err := s.st.Characters(ctx, worldID)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	for _, c := range chars {
		if c.ID != player.ID && prompt.SameName(c.Name, name) {
			return store.Character{}, apperr.New(apperr.CodeInvalidInput, "player name is a character's")
		}
	}
	f := fieldsOf(player)
	f.Name = name
	if !blank(description) {
		f.Description = strings.TrimSpace(description)
	}
	c, err := s.st.UpdateCharacter(ctx, player.ID, f)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	return c, nil
}

// Delete removes a character. Their lines stay in the transcript under their name, and the
// memories nobody else witnessed go with them. withLore also deletes the lorebook their
// card's import tidy made, when it still exists.
func (s *CharacterService) Delete(ctx context.Context, id string, withLore bool) error {
	var book store.Lorebook
	if withLore {
		c, err := s.st.Character(ctx, id)
		if err != nil {
			return codedStorageErr(err)
		}
		book, _ = cardBook(ctx, s.st, c)
	}
	if err := s.st.DeleteCharacter(ctx, id); err != nil {
		return codedStorageErr(err)
	}
	if book.ID != "" {
		if err := s.st.DeleteLorebook(ctx, book.ID); err != nil {
			return codedStorageErr(err)
		}
	}
	return nil
}

// CardLore names the lorebook a character's card added to the world on import, or "" when
// there is none (never tidied, restored, or the book deleted by hand).
func (s *CharacterService) CardLore(ctx context.Context, id string) (string, error) {
	c, err := s.st.Character(ctx, id)
	if err != nil {
		return "", codedStorageErr(err)
	}
	b, _ := cardBook(ctx, s.st, c)
	return b.Name, nil
}

// SetColour sets the colour a character is shown in (#rgb or #rrggbb); "" goes back to the one
// the screen takes from their portrait. Anything else is ERR_INVALID_INPUT.
func (s *CharacterService) SetColour(ctx context.Context, id, colour string) error {
	err := s.st.SetCharacterColour(ctx, id, colour)
	if errors.Is(err, store.ErrNotAColour) {
		return apperr.New(apperr.CodeInvalidInput, "%q is not a hex colour", colour)
	}
	if err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// SetPlayer makes a character the one the user plays.
func (s *CharacterService) SetPlayer(ctx context.Context, worldID, id string) error {
	if err := s.st.SetPlayer(ctx, worldID, id); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// Import reads a SillyTavern card (PNG, JSON or .charx, as a data URL) and adds it to the world, with
// the card's picture as the portrait. A file that is not a card is ERR_NOT_A_CARD.
//
// The card's override prompts arrive quarantined: stored and exported with the card, never
// sent to the model (instructions come from the preset alone; see internal/cards).
func (s *CharacterService) Import(ctx context.Context, worldID, dataURL string) (store.Character, error) {
	if len(dataURL) > maxCardDataURL {
		return store.Character{}, apperr.New(apperr.CodeNotACard, "file too large")
	}
	raw, err := decodeDataURL(dataURL)
	if err != nil {
		return store.Character{}, apperr.New(apperr.CodeNotACard, "%v", err)
	}
	card, err := cards.Parse(raw)
	if err != nil {
		return store.Character{}, apperr.New(apperr.CodeNotACard, "%v", err)
	}
	c, err := s.st.CreateCharacter(ctx, worldID, store.CharacterFields{
		Name:               card.Name,
		Description:        card.Description,
		Personality:        card.Personality,
		Scenario:           card.Scenario,
		FirstMes:           card.FirstMes,
		AlternateGreetings: card.AlternateGreetings,
		MesExample:         card.MesExample,
		SystemPrompt:       card.SystemPrompt,
		PostHistory:        card.PostHistoryInstructions,
	}, string(card.CharacterBook))
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	// Linked images are downloaded only when the user asks, from the Expressions panel; the
	// ones the card carries (a V3 PNG, a .charx) are stored now. Neither costs the import.
	if len(card.ExpressionLinks) > 0 {
		_ = s.st.SetExpressionLinks(ctx, c.ID, card.ExpressionLinks)
	}
	if len(card.ExpressionImages) > 0 {
		_, _, _ = storeExpressions(ctx, s.st, c.ID, card.ExpressionImages)
	}
	if len(card.ExpressionLinks) > 0 || len(card.ExpressionImages) > 0 {
		c, _ = s.st.Character(ctx, c.ID)
	}
	// An unusable picture costs the portrait and nothing else.
	if len(card.Image) > 0 {
		if jpeg, err := portrait.Normalize(card.Image); err == nil {
			_ = keepStageImage(ctx, s.st, c.ID, card.Image)
			if _, err := s.st.SetPortrait(ctx, c.ID, portrait.MIME, jpeg); err == nil {
				c, _ = s.st.Character(ctx, c.ID)
			}
		}
	}
	return c, nil
}

// playerMu makes ensurePlayer's look-then-create one step. The chat screen opens a new world
// with several calls at once, and each used to create a player: SetPlayer kept the last, and
// the rest stayed behind as ordinary characters named "You".
var playerMu sync.Mutex

// ensurePlayer returns the world's player, creating a plain one if none is set: nothing can be
// said in a world without somebody to say it.
func ensurePlayer(ctx context.Context, st *store.Store, worldID string) (store.Character, error) {
	playerMu.Lock()
	defer playerMu.Unlock()
	p, err := st.Player(ctx, worldID)
	if err == nil {
		return p, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return store.Character{}, err
	}
	c, err := st.CreateCharacter(ctx, worldID, store.CharacterFields{Name: defaultPlayerName}, "")
	if err != nil {
		return store.Character{}, err
	}
	if err := st.SetPlayer(ctx, worldID, c.ID); err != nil {
		return store.Character{}, err
	}
	return st.Character(ctx, c.ID)
}
