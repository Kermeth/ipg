package app

import (
	"context"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/rules"
)

// traits: the permanent half of a character, written only from the catalog.
//
// Split out of characterservice.go, which had grown to 769 lines holding four
// unrelated jobs. CharacterService is one type across these files, the shape
// canoncompose.go established and sessionservice.go's fourteen files follow.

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
// TraitVocabulary is the sheet's picker, and it deliberately offers EVERY trait — the
// adversary-flagged ones included, where the reader is handed only PersonTraitSlugs.
//
// The split narrows what a MODEL is offered, never what is legal: NormalizeTrait accepts any
// well-formed slug from anywhere. This is a person choosing by hand, and it has to reach the
// monsters' half or an NPC given a body could not be edited on its own sheet.
func (s *CharacterService) TraitVocabulary() []string { return rules.TraitSlugs() }
