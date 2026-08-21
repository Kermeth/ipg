package main

import (
	"context"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// TraitInput adds a trait — a permanent tag — to any character.
//
// Keyed on a character id rather than implying the player, because a trait is the same thing
// for both kinds and there is no reason the cast should not have them. Before this the only
// add-trait path in the app hardcoded the player character, which is why NPCs could acquire
// tags from play and never from an author.
type TraitInput struct {
	CampaignID  string `json:"campaignId"`
	CharacterID string `json:"characterId"`
	Slug        string `json:"slug"`
	Label       string `json:"label"`
	Polarity    int    `json:"polarity"`
}

// CharacterService owns everything about one character that is neither the campaign around
// them nor the roster they appear in: their card, and the traits they are made of.
type CharacterService struct {
	st *store.Store
}

// NewCharacterService builds the service over an open store.
func NewCharacterService(st *store.Store) *CharacterService {
	return &CharacterService{st: st}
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

// Traits returns the character's live tags.
func (s *CharacterService) Traits(ctx context.Context, campaignID, characterID string) ([]rules.Tag, error) {
	if _, err := s.owned(ctx, campaignID, characterID); err != nil {
		return nil, err
	}
	return s.tagsFor(ctx, campaignID, characterID)
}

// AddTrait attaches one permanent tag. Traits are what a character is made of: there are no
// separate stats.
func (s *CharacterService) AddTrait(ctx context.Context, in TraitInput) ([]rules.Tag, error) {
	return s.AddTraits(ctx, []TraitInput{in})
}

// AddTraits attaches several at once.
//
// Plural because accepting a batch of proposals is one decision and should be one call.
// Every trait in the batch must name the same character.
func (s *CharacterService) AddTraits(ctx context.Context, in []TraitInput) ([]rules.Tag, error) {
	if len(in) == 0 {
		return nil, apperr.New(apperr.CodeInvalidInput, "no traits given")
	}
	campaignID, characterID := in[0].CampaignID, in[0].CharacterID
	if _, err := s.owned(ctx, campaignID, characterID); err != nil {
		return nil, err
	}
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return nil, codedStorageErr(err)
	}

	for _, t := range in {
		if t.CharacterID != characterID || t.CampaignID != campaignID {
			return nil, apperr.New(apperr.CodeInvalidInput, "one batch, one character")
		}
		tag, err := s.validTrait(t, c.NarrativeLang, c.TurnCounter)
		if err != nil {
			return nil, err
		}
		// AddTag is a no-op for a slug already active on this owner, which is what makes
		// re-running a batch of proposals harmless.
		if _, err := s.st.AddTag(ctx, campaignID, tag); err != nil {
			return nil, apperr.Wrap(apperr.CodeInvalidInput, err)
		}
	}
	return s.tagsFor(ctx, campaignID, characterID)
}

// validTrait normalises one proposal and reports why it cannot be a trait.
//
// The catalog decides, not the caller: a known trait takes its canonical polarity and its
// label in the campaign's language, and a slug the CONDITION catalog knows is refused — being
// wounded is something that happened to you an hour ago, and a permanent wound could never be
// healed. See rules.NormalizeTrait.
func (s *CharacterService) validTrait(in TraitInput, lang string, turn int) (rules.Tag, error) {
	if rules.NormalizeSlug(in.Slug) == "" {
		return rules.Tag{}, apperr.New(apperr.CodeInvalidInput, "trait name is empty")
	}
	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = strings.TrimSpace(in.Slug)
	}
	tag, ok := rules.NormalizeTrait(rules.Tag{
		Slug: in.Slug, Label: label, Polarity: in.Polarity, OwnerID: in.CharacterID,
	}, lang)
	if !ok {
		if _, isCondition := rules.Canonical(in.Slug); isCondition {
			return rules.Tag{}, apperr.New(apperr.CodeNotATrait,
				"%q is a condition, not a trait", in.Slug)
		}
		return rules.Tag{}, apperr.New(apperr.CodeInvalidInput, "polarity must be +1 or -1")
	}
	// Dated when it was actually added. Every trait used to be dated turn 0, which made one
	// acquired mid-campaign indistinguishable from one written at creation.
	tag.CreatedTurn = turn
	return tag, nil
}

// RemoveTrait retires a tag from a character — a trait or a condition alike.
//
// Dated with the live turn counter rather than turn 0. During character creation the counter
// IS 0, so creation-time edits are unchanged; mid-campaign it means a condition cleared by
// hand is recorded as ending when it actually ended, instead of before the campaign began.
func (s *CharacterService) RemoveTrait(ctx context.Context, campaignID, characterID, slug string) ([]rules.Tag, error) {
	if _, err := s.owned(ctx, campaignID, characterID); err != nil {
		return nil, err
	}
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	if err := s.st.RemoveTag(ctx, campaignID, characterID, slug, c.TurnCounter); err != nil {
		return nil, codedStorageErr(err)
	}
	return s.tagsFor(ctx, campaignID, characterID)
}

// TraitVocabulary is the trait slugs an author can reuse, so the UI can suggest rather than
// leave them guessing at what the rules already know a meaning for.
func (s *CharacterService) TraitVocabulary() []string { return rules.TraitSlugs() }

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

func (s *CharacterService) tagsFor(ctx context.Context, campaignID, ownerID string) ([]rules.Tag, error) {
	tags, err := s.st.ActiveTags(ctx, campaignID, ownerID)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeStorage, err)
	}
	return tags, nil
}
