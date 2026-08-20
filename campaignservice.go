package main

import (
	"context"
	"errors"
	"strings"

	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// NarrativeLanguages are the languages a campaign may be narrated in.
//
// Separate from the UI languages: the interface can be switched at any time, but this is
// fixed when a campaign is created because its memory is written in it.
func NarrativeLanguages() []string { return []string{"en", "es"} }

// Sheet is everything the character screen renders: the campaign, its player character, and
// that character's live tags.
//
// Since stats are permanent tags, the sheet IS the tag list — there is no second system.
type Sheet struct {
	Campaign  store.Campaign  `json:"campaign"`
	Character store.Character `json:"character"`
	Tags      []rules.Tag     `json:"tags"`
}

// TraitInput adds a trait — a permanent tag — to the player character.
type TraitInput struct {
	CampaignID string `json:"campaignId"`
	Slug       string `json:"slug"`
	Label      string `json:"label"`
	Polarity   int    `json:"polarity"`
}

// CampaignService is campaign and character CRUD.
type CampaignService struct {
	st *store.Store
}

// NewCampaignService builds the service over an open store.
func NewCampaignService(st *store.Store) *CampaignService {
	return &CampaignService{st: st}
}

// Languages returns the narrative languages a campaign may be created in, so the UI does
// not keep its own copy of the list.
func (s *CampaignService) Languages() []string { return NarrativeLanguages() }

// List returns all campaigns, newest first.
func (s *CampaignService) List(ctx context.Context) ([]store.Campaign, error) {
	out, err := s.st.Campaigns(ctx)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeStorage, err)
	}
	return out, nil
}

// Create makes a campaign and its player character.
func (s *CampaignService) Create(ctx context.Context, in store.NewCampaign) (Sheet, error) {
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.CharacterName) == "" {
		return Sheet{}, apperr.New(apperr.CodeInvalidInput, "campaign and character both need a name")
	}
	if in.NarrativeLang != "" && !validNarrativeLang(in.NarrativeLang) {
		return Sheet{}, apperr.New(apperr.CodeInvalidInput, "unsupported language %q", in.NarrativeLang)
	}

	c, pc, err := s.st.CreateCampaign(ctx, in)
	if err != nil {
		return Sheet{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	return Sheet{Campaign: c, Character: pc, Tags: []rules.Tag{}}, nil
}

// Delete removes a campaign and everything belonging to it.
func (s *CampaignService) Delete(ctx context.Context, campaignID string) error {
	if err := s.st.DeleteCampaign(ctx, campaignID); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// Sheet loads a campaign, its player character, and that character's live tags.
func (s *CampaignService) Sheet(ctx context.Context, campaignID string) (Sheet, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return Sheet{}, codedStorageErr(err)
	}
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return Sheet{}, codedStorageErr(err)
	}
	tags, err := s.st.ActiveTags(ctx, campaignID, pc.ID)
	if err != nil {
		return Sheet{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	return Sheet{Campaign: c, Character: pc, Tags: tags}, nil
}

// SaveCampaign updates a campaign's name, brief and narrative language.
//
// The language is allowed to change, with a warning shown by the UI: everything already
// recorded stays in the language it was written in, because machine-translating a campaign's
// memory would silently rewrite canon nobody asked to have rewritten.
func (s *CampaignService) SaveCampaign(ctx context.Context, c store.Campaign) error {
	if strings.TrimSpace(c.Name) == "" {
		return apperr.New(apperr.CodeInvalidInput, "campaign name is empty")
	}
	if !validNarrativeLang(c.NarrativeLang) {
		return apperr.New(apperr.CodeInvalidInput, "unsupported language %q", c.NarrativeLang)
	}
	if err := s.st.UpdateCampaign(ctx, c.ID, c.Name, c.Brief, c.NarrativeLang); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// SaveCharacter updates the player character's editable fields.
func (s *CampaignService) SaveCharacter(ctx context.Context, ch store.Character) error {
	if strings.TrimSpace(ch.Name) == "" {
		return apperr.New(apperr.CodeInvalidInput, "character name is empty")
	}
	if err := s.st.UpdateCharacter(ctx, ch); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// AddTrait attaches a permanent tag to the player character. Traits are what a character
// is made of: there are no separate stats.
func (s *CampaignService) AddTrait(ctx context.Context, in TraitInput) ([]rules.Tag, error) {
	if in.Polarity != 1 && in.Polarity != -1 {
		return nil, apperr.New(apperr.CodeInvalidInput, "polarity must be +1 or -1")
	}
	slug := rules.NormalizeSlug(in.Slug)
	if slug == "" {
		return nil, apperr.New(apperr.CodeInvalidInput, "trait name is empty")
	}

	pc, err := s.st.PlayerCharacter(ctx, in.CampaignID)
	if err != nil {
		return nil, codedStorageErr(err)
	}

	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = strings.TrimSpace(in.Slug)
	}
	if _, err := s.st.AddTag(ctx, in.CampaignID, rules.Tag{
		Slug: slug, Label: label, Polarity: in.Polarity,
		Scope: rules.ScopePermanent, OwnerID: pc.ID,
	}); err != nil {
		return nil, apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	return s.tagsFor(ctx, in.CampaignID, pc.ID)
}

// RemoveTrait retires a tag from the player character — a trait or a condition alike.
//
// Dated with the live turn counter rather than turn 0. During character creation the counter
// IS 0, so creation-time edits are unchanged; mid-campaign it means a condition cleared by
// hand is recorded as ending when it actually ended, instead of before the campaign began.
func (s *CampaignService) RemoveTrait(ctx context.Context, campaignID, slug string) ([]rules.Tag, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	pc, err := s.st.PlayerCharacter(ctx, campaignID)
	if err != nil {
		return nil, codedStorageErr(err)
	}
	if err := s.st.RemoveTag(ctx, campaignID, pc.ID, slug, c.TurnCounter); err != nil {
		return nil, codedStorageErr(err)
	}
	return s.tagsFor(ctx, campaignID, pc.ID)
}

func (s *CampaignService) tagsFor(ctx context.Context, campaignID, ownerID string) ([]rules.Tag, error) {
	tags, err := s.st.ActiveTags(ctx, campaignID, ownerID)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeStorage, err)
	}
	return tags, nil
}

func validNarrativeLang(lang string) bool {
	for _, l := range NarrativeLanguages() {
		if l == lang {
			return true
		}
	}
	return false
}

// codedStorageErr maps a missing row to ERR_NOT_FOUND and everything else to ERR_STORAGE,
// so the frontend can tell "you deleted this in another window" from a real failure.
func codedStorageErr(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return apperr.Wrap(apperr.CodeNotFound, err)
	}
	return apperr.Wrap(apperr.CodeStorage, err)
}
