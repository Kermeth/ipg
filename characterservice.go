package main

import (
	"context"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// the service itself, and the plain reads and writes behind a character
// sheet: their goals, their card, and the two lookups everything else here starts from.
//
// Split out of characterservice.go, which had grown to 769 lines holding four
// unrelated jobs. CharacterService is one type across these files, the shape
// canoncompose.go established and sessionservice.go's fourteen files follow.

// CharacterService owns everything about one character that is neither the campaign around
// them nor the roster they appear in: their card, the traits they are made of, and the reading
// that proposes both.
type CharacterService struct {
	st       *store.Store
	settings *SettingsService
	queues   *modelQueues
}

// NewCharacterService builds the service over an open store.
func NewCharacterService(st *store.Store, settings *SettingsService, queues *modelQueues) *CharacterService {
	return &CharacterService{st: st, settings: settings, queues: queues}
}

// Goal returns the character's stored goals, so the sheet can show and edit the player's
// long-term drive without loading the whole cast roster.
func (s *CharacterService) Goal(ctx context.Context, campaignID, characterID string) (store.NPCState, error) {
	if _, err := s.owned(ctx, campaignID, characterID); err != nil {
		return store.NPCState{}, err
	}
	state, err := s.st.NPCState(ctx, characterID)
	if err != nil {
		return store.NPCState{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	return state, nil
}

// SetLongTermGoal writes the drive by hand, so inference is a convenience rather than the
// only way in.
func (s *CharacterService) SetLongTermGoal(ctx context.Context, campaignID, characterID, goal string) error {
	if _, err := s.owned(ctx, campaignID, characterID); err != nil {
		return err
	}
	state, err := s.st.NPCState(ctx, characterID)
	if err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	state.EntityID = characterID
	state.LongTermGoal = strings.TrimSpace(goal)
	if err := s.st.SetNPCState(ctx, state); err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	return nil
}

// Card returns one character's authored description.
func (s *CharacterService) Card(ctx context.Context, campaignID, characterID string) (store.Card, error) {
	if _, err := s.owned(ctx, campaignID, characterID); err != nil {
		return store.Card{}, err
	}
	card, err := s.st.Card(ctx, characterID)
	if err != nil {
		return store.Card{}, codedStorageErr(err)
	}
	return card, nil
}

// SaveCard writes one character's card. Fields over the length cap are trimmed by the store
// rather than refused: an author who pasted too much should lose the tail, not the edit.
func (s *CharacterService) SaveCard(ctx context.Context, campaignID, characterID string, card store.Card) error {
	if _, err := s.owned(ctx, campaignID, characterID); err != nil {
		return err
	}
	if err := s.st.SetCard(ctx, characterID, card); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// owned resolves a character and refuses one belonging to another campaign.
//
// The store's character writes are keyed on id alone, so without this a request naming any id
// would be honoured. Nothing in the app sends one, which is exactly why it is worth checking
// once here rather than trusting every future caller.
func (s *CharacterService) owned(ctx context.Context, campaignID, characterID string) (store.Character, error) {
	if strings.TrimSpace(characterID) == "" {
		return store.Character{}, apperr.New(apperr.CodeInvalidInput, "no character given")
	}
	ch, err := s.st.Character(ctx, characterID)
	if err != nil {
		return store.Character{}, codedStorageErr(err)
	}
	if ch.CampaignID != campaignID {
		return store.Character{}, apperr.New(apperr.CodeNotFound, "character is not in this campaign")
	}
	return ch, nil
}

// tagsFor is what the SHEET shows in its tag lists: written tags only.
//
// Deliberately not EffectiveTags, which is what the engine reads. A granted tag is derived
// from an item and cannot be cleared on its own, so putting one in a list beside a "clear this
// condition" button would offer an action that cannot work. The sheet shows what an item
// grants against the item instead, where the way to remove it is to drop the thing.
func (s *CharacterService) tagsFor(ctx context.Context, campaignID, ownerID string) ([]rules.Tag, error) {
	tags, err := s.st.ActiveTags(ctx, campaignID, ownerID)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeStorage, err)
	}
	return tags, nil
}
