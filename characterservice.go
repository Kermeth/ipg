package main

import (
	"context"
	"encoding/base64"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/cards"
	"ipg/internal/memory"
	"ipg/internal/portrait"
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

// TraitProposal is one trait the reader suggests, as the review panel renders it.
type TraitProposal struct {
	Slug     string `json:"slug"`
	Label    string `json:"label"`
	Polarity int    `json:"polarity"`
	// Why is the part of the description that produced it. A proposal nobody can check is a
	// proposal nobody should accept.
	Why string `json:"why"`
	// Known marks a trait whose polarity the rules fix, so the panel can say so.
	Known bool `json:"known"`
	// Existing marks one the character already has, greyed rather than hidden: a second
	// reading that silently dropped them would look like it had changed its mind.
	Existing bool `json:"existing"`
}

// InferInput is a card to read. The card travels BY VALUE, not by id, so a brand-new NPC can
// be read before their row exists — which is when an author most wants it.
type InferInput struct {
	CampaignID  string     `json:"campaignId"`
	CharacterID string     `json:"characterId"`
	Name        string     `json:"name"`
	Kind        string     `json:"kind"`
	Card        store.Card `json:"card"`
}

// Proposals is a reading, ready to review.
type Proposals struct {
	Traits        []TraitProposal `json:"traits"`
	LongTermGoal  string          `json:"longTermGoal"`
	ShortTermGoal string          `json:"shortTermGoal"`
	// The goals already set, so the panel can show what would be replaced rather than
	// overwriting something the author wrote by hand without saying so.
	CurrentLongTermGoal  string `json:"currentLongTermGoal"`
	CurrentShortTermGoal string `json:"currentShortTermGoal"`
	// ErrorCode is returned as DATA, following ConnectionStatus: a turn in progress and an
	// unreachable model are states this screen renders inline, not exceptions it throws.
	ErrorCode string `json:"errorCode"`
}

// AcceptInput is what the author ticked.
type AcceptInput struct {
	CampaignID  string          `json:"campaignId"`
	CharacterID string          `json:"characterId"`
	Traits      []TraitProposal `json:"traits"`
	// The Set flags distinguish "leave this alone" from "set it to nothing", which an empty
	// string alone cannot.
	SetLongTerm   bool   `json:"setLongTerm"`
	LongTermGoal  string `json:"longTermGoal"`
	SetShortTerm  bool   `json:"setShortTerm"`
	ShortTermGoal string `json:"shortTermGoal"`
}

// Accepted is the character after the proposals landed.
type Accepted struct {
	Tags  []rules.Tag    `json:"tags"`
	State store.NPCState `json:"state"`
}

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

// Infer reads a card and proposes traits and goals. It writes nothing.
//
// Runs on the campaign's queue, so it can never overlap a turn — and is refused rather than
// queued if one is in progress, which is why the refusal comes back as a field the screen can
// render rather than as an exception.
func (s *CharacterService) Infer(ctx context.Context, in InferInput) (Proposals, error) {
	card := memoryCard(in.Card)
	if card.Empty() {
		return Proposals{}, apperr.New(apperr.CodeInvalidInput, "nothing has been written yet")
	}
	client := s.settings.koboldClient()
	if client == nil {
		return Proposals{ErrorCode: apperr.CodeNoModel}, nil
	}
	c, err := s.st.Campaign(ctx, in.CampaignID)
	if err != nil {
		return Proposals{}, codedStorageErr(err)
	}

	// An existing character contributes what they already have, so a reading adds rather than
	// restates. A new one contributes nothing, which is correct: they have nothing yet.
	var existing []rules.Tag
	out := Proposals{}
	if in.CharacterID != "" {
		if _, err := s.owned(ctx, in.CampaignID, in.CharacterID); err != nil {
			return Proposals{}, err
		}
		existing, _ = s.st.ActiveTags(ctx, in.CampaignID, in.CharacterID)
		if state, err := s.st.NPCState(ctx, in.CharacterID); err == nil {
			out.CurrentLongTermGoal, out.CurrentShortTermGoal = state.LongTermGoal, state.ShortTermGoal
		}
	}

	// Rendered through the same budgeted renderer the digest uses, so a monstrous imported
	// card is trimmed by machinery that is already tested rather than by an ad-hoc rule.
	block, err := memory.CardBlock(card, memory.ReaderBudget, nil)
	if err != nil {
		return Proposals{}, apperr.Wrap(apperr.CodeInternal, err)
	}

	var reading agents.Reading
	if err := s.queues.For(in.CampaignID).Run(ctx, func(runCtx context.Context) error {
		var err error
		reading, err = agents.NewReader(client).Read(runCtx, agents.ReaderInput{
			NarrativeLang: c.NarrativeLang,
			Name:          in.Name,
			Card:          block.Text,
			Existing:      existing,
			Vocabulary:    rules.TraitSlugs(),
			// The player has a long-term drive and nothing else: a short-term objective is
			// the current scene's business, and the player's is theirs to decide.
			WantShortTerm: in.Kind != store.KindPC,
		})
		return err
	}); err != nil {
		return Proposals{ErrorCode: apperr.CodeOf(err)}, nil
	}

	held := map[string]bool{}
	for _, t := range existing {
		held[t.Slug] = true
	}
	out.Traits = make([]TraitProposal, 0, len(reading.Traits))
	for _, p := range reading.Traits {
		out.Traits = append(out.Traits, TraitProposal{
			Slug: p.Slug, Label: p.Label, Polarity: p.Polarity,
			Why: p.Why, Known: p.Known, Existing: held[p.Slug],
		})
	}
	out.LongTermGoal, out.ShortTermGoal = reading.LongTermGoal, reading.ShortTermGoal
	return out, nil
}

// Accept applies what the author ticked.
//
// Everything is re-validated here rather than trusted from the review panel. The frontend is
// ours, but so is every agent, and their output is parsed as untrusted text every time; a
// proposal that made it to a checkbox is not thereby a proposal that may be written.
func (s *CharacterService) Accept(ctx context.Context, in AcceptInput) (Accepted, error) {
	ch, err := s.owned(ctx, in.CampaignID, in.CharacterID)
	if err != nil {
		return Accepted{}, err
	}

	if len(in.Traits) > 0 {
		batch := make([]TraitInput, 0, len(in.Traits))
		for _, p := range in.Traits {
			batch = append(batch, TraitInput{
				CampaignID: in.CampaignID, CharacterID: in.CharacterID,
				Slug: p.Slug, Label: p.Label, Polarity: p.Polarity,
			})
		}
		if _, err := s.AddTraits(ctx, batch); err != nil {
			return Accepted{}, err
		}
	}

	state, err := s.st.NPCState(ctx, in.CharacterID)
	if err != nil {
		return Accepted{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	changed := false
	if in.SetLongTerm {
		state.LongTermGoal = strings.TrimSpace(in.LongTermGoal)
		changed = true
	}
	// The player character has a long-term drive and nothing else. Storing a short-term goal
	// for them would create state nothing reads, since the world tick only ever targets NPCs.
	if in.SetShortTerm && ch.Kind != store.KindPC {
		state.ShortTermGoal = strings.TrimSpace(in.ShortTermGoal)
		changed = true
	}
	if changed {
		state.EntityID = in.CharacterID
		if err := s.st.SetNPCState(ctx, state); err != nil {
			return Accepted{}, apperr.Wrap(apperr.CodeStorage, err)
		}
	}

	tags, err := s.tagsFor(ctx, in.CampaignID, in.CharacterID)
	if err != nil {
		return Accepted{}, err
	}
	return Accepted{Tags: tags, State: state}, nil
}

// ImportedCard is a card read from a file, as a draft. Nothing is stored.
type ImportedCard struct {
	Name    string     `json:"name"`
	Persona string     `json:"persona"`
	Card    store.Card `json:"card"`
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
		Shortened: []string{},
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
