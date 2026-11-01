package app

import (
	"context"
	"slices"
	"strings"

	"ipg/internal/agents"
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

// CampaignService is campaign and character CRUD, plus the one model call that happens before
// a campaign exists.
type CampaignService struct {
	st *store.Store
	// settings and queues are borrowed for Draft alone. Everything else here is storage.
	settings *SettingsService
	queues   *modelQueues
}

// NewCampaignService builds the service over an open store.
func NewCampaignService(st *store.Store, settings *SettingsService, queues *modelQueues) *CampaignService {
	return &CampaignService{st: st, settings: settings, queues: queues}
}

// DraftInput is the notes on the new-campaign form.
type DraftInput struct {
	NarrativeLang  string `json:"narrativeLang"`
	WorldNotes     string `json:"worldNotes"`
	CharacterNotes string `json:"characterNotes"`
}

// Draft is what the model proposes for the form's fields.
//
// ErrorCode rather than an error return, following ConnectionStatus and the reader's
// Proposals: an unreachable model and a turn already running are both states this screen
// renders, and neither is something the author cannot act on — every field here can be typed.
type Draft struct {
	Name          string `json:"name"`
	CharacterName string `json:"characterName"`
	Brief         string `json:"brief"`
	Persona       string `json:"persona"`
	ErrorCode     string `json:"errorCode"`
}

// Draft turns the form's notes into the fields beside them, without creating anything.
//
// The queue key is the empty string, and that is deliberate rather than a fallback. There is no
// campaign yet, so there is no campaign queue to join; "" is a real queue that serialises
// pre-creation drafting against itself and against nothing else. Its TurnState events carry an
// empty campaign id, which every play screen already drops — the payload is a struct precisely
// so that one campaign's work cannot put "Thinking…" on another's screen.
func (s *CampaignService) Draft(ctx context.Context, in DraftInput) (Draft, error) {
	world := store.TrimWorldNotes(in.WorldNotes)
	character := store.TrimNotes(in.CharacterNotes)
	if world == "" && character == "" {
		return Draft{}, apperr.New(apperr.CodeInvalidInput, "nothing has been written yet")
	}
	lang := in.NarrativeLang
	if lang == "" {
		lang = "en"
	}
	if !validNarrativeLang(lang) {
		return Draft{}, apperr.New(apperr.CodeInvalidInput, "unsupported language %q", lang)
	}

	client := s.settings.koboldClient()
	if client == nil {
		return Draft{ErrorCode: apperr.CodeNoModel}, nil
	}

	var premise agents.Premise
	if err := s.queues.For("").Run(ctx, func(runCtx context.Context) error {
		var err error
		premise, err = agents.NewPremiser(client).Draft(runCtx, agents.PremiseInput{
			NarrativeLang:  lang,
			WorldNotes:     world,
			CharacterNotes: character,
		})
		return err
	}); err != nil {
		if code := apperr.CodeOf(err); code != "" {
			return Draft{ErrorCode: code}, nil
		}
		return Draft{}, err
	}

	// A backstop, not a budget. ProposedCampaignName already bounds the title at six words and
	// the grammar bounds the rest by shape — but a grammar KoboldCpp cannot parse is DISCARDED
	// SILENTLY and generation then runs unconstrained, so every agent output in this app is
	// treated as untrusted text whatever grammar was sent. 600 runes is far above anything this
	// call produces and far below an essay. internal/agents does not import internal/store, so
	// the trimming is the caller's job here exactly as it is for Import and Compose.
	return Draft{
		Name:          store.TrimField(premise.Name),
		CharacterName: store.TrimField(premise.CharacterName),
		Brief:         store.TrimField(premise.Brief),
		Persona:       store.TrimField(premise.Persona),
	}, nil
}

// Languages returns the narrative languages a campaign may be created in, so the UI does
// not keep its own copy of the list.
func (s *CampaignService) Languages() []string { return NarrativeLanguages() }

// Registers returns the registers a campaign may be played in, for Languages' reason: the UI
// renders a picker and must not keep its own copy of a vocabulary Go owns.
func (s *CampaignService) Registers() []string { return rules.ValidRegisters() }

// Campaign loads one campaign's editable fields.
//
// Sheet exists for the character screen and reads the player character and their tags along
// the way; the World tab edits the name, the pitch and the narrative language and has no use
// for either, so it asks for the row it actually means.
func (s *CampaignService) Campaign(ctx context.Context, campaignID string) (store.Campaign, error) {
	c, err := s.st.Campaign(ctx, campaignID)
	if err != nil {
		return store.Campaign{}, codedStorageErr(err)
	}
	return c, nil
}

// List returns all campaigns, newest first.
func (s *CampaignService) List(ctx context.Context) ([]store.Campaign, error) {
	out, err := s.st.Campaigns(ctx)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeStorage, err)
	}
	return out, nil
}

// Create makes a campaign and its player character.
//
// The notes the form was drafted from are carried in and saved beside it, which is what stops
// this being a one-shot. `world_notes` is what the loremaster and the cartographer read, and the
// player character's `notes` is what the composer reads — so a campaign created from notes opens
// with "Compose canon from notes" and "Structure from notes" already loaded, rather than asking
// the author to type the same paragraphs a second time.
func (s *CampaignService) Create(ctx context.Context, in store.NewCampaign) (Sheet, error) {
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.CharacterName) == "" {
		return Sheet{}, apperr.New(apperr.CodeInvalidInput, "campaign and character both need a name")
	}
	if in.NarrativeLang != "" && !validNarrativeLang(in.NarrativeLang) {
		return Sheet{}, apperr.New(apperr.CodeInvalidInput, "unsupported language %q", in.NarrativeLang)
	}
	if in.Register != "" && !validRegister(in.Register) {
		return Sheet{}, apperr.New(apperr.CodeInvalidInput, "unknown register %q", in.Register)
	}

	c, pc, err := s.st.CreateCampaign(ctx, in)
	if err != nil {
		return Sheet{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// Best-effort, and after the campaign exists rather than inside its transaction. The notes
	// are a convenience for two buttons on other screens; a storage hiccup writing them must
	// not undo a campaign the author has just created and is about to be dropped into.
	if notes := store.TrimWorldNotes(in.WorldNotes); notes != "" {
		_ = s.st.SetWorldNotes(ctx, c.ID, notes)
	}
	if notes := store.TrimNotes(in.CharacterNotes); notes != "" {
		_ = s.st.SetNotes(ctx, pc.ID, notes)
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
	if !validRegister(c.Register) {
		return apperr.New(apperr.CodeInvalidInput, "unknown register %q", c.Register)
	}
	if err := s.st.UpdateCampaign(ctx, c.ID, c.Name, c.Brief, c.NarrativeLang, c.Register); err != nil {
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

// validRegister is stricter than rules.NormalizeRegister on purpose. Storage normalizes,
// because a value it cannot read must not stop a campaign loading; the service REFUSES, because
// a value the form did not offer is a bug in the form and silently narrowing it would hide one.
func validRegister(register string) bool {
	return slices.Contains(rules.ValidRegisters(), register)
}

func validNarrativeLang(lang string) bool {
	return slices.Contains(NarrativeLanguages(), lang)
}
