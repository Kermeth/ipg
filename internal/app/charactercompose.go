package app

import (
	"context"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/store"
)

// the composer: freeform notes into the eight card fields, plus the notes
// themselves, which live in their own column and reach no prompt during play.
//
// Split out of characterservice.go, which had grown to 769 lines holding four
// unrelated jobs. CharacterService is one type across these files, the shape
// canoncompose.go established and sessionservice.go's fourteen files follow.

// ComposeInput is freeform notes on their way to becoming a character.
//
// The notes travel BY VALUE, like InferInput's card and for the same reason: composing a
// brand-new NPC is the commonest use of this, and their row does not exist yet.
type ComposeInput struct {
	CampaignID  string `json:"campaignId"`
	CharacterID string `json:"characterId"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Notes       string `json:"notes"`
	// Card is what the editor currently holds, so every proposal can be shown against the
	// value it would replace. It is NOT sent to the model — see Compose.
	Card store.Card `json:"card"`
}

// FieldProposal is one field the composer filled, beside what the editor has now.
type FieldProposal struct {
	// Key is the draft key the review panel writes back into: "name", "persona", "voice", or
	// one of the eight card fields.
	Key      string `json:"key"`
	Current  string `json:"current"`
	Proposed string `json:"proposed"`
}

// Composition is a reading of somebody's notes, ready to review field by field.
type Composition struct {
	Fields []FieldProposal `json:"fields"`
	// Disposition is how the composer read their feeling toward the player, as a number the
	// UI renders in words. HasDisposition distinguishes "neutral" from "the notes did not say".
	Disposition       int    `json:"disposition"`
	DispositionReason string `json:"dispositionReason"`
	HasDisposition    bool   `json:"hasDisposition"`
	// Proposals is the reader pass over the composed card, in the shape the existing trait and
	// goal panel already renders. Its own ErrorCode is set when only that half failed.
	Proposals Proposals `json:"proposals"`
	// Shortened names the fields the length cap trimmed, as Import does.
	Shortened []string `json:"shortened"`
	ErrorCode string   `json:"errorCode"`
}

// composeFieldKeys labels the eight card fields for FieldProposal, in Card.Fields order.
var composeFieldKeys = []string{
	"appearance", "manner", "background", "beliefs",
	"fears", "relationships", "secrets", "speech",
}

// Compose files freeform notes into a character's fields, then reads the result for traits.
//
// Two model calls inside ONE queue slot. Two slots would let a player's turn land between the
// composition and the reading of it, so the traits would be read from a card while the world
// had moved on — and the author would watch the spinner stop and start again for one button.
//
// The composer is deliberately NOT shown the current card. Handed it, a model refines and
// echoes what is already there; handed only the notes, it files the notes. Reconciling the two
// is the review panel's job, which is why every proposal carries the value it would replace.
//
// A failed reading does not lose the composition. The reader runs second, and its failure sets
// Proposals.ErrorCode while Fields still returns: a minute of generation must not be thrown
// away because the cheap call after it timed out.
func (s *CharacterService) Compose(ctx context.Context, in ComposeInput) (Composition, error) {
	notes := store.TrimNotes(in.Notes)
	if notes == "" {
		return Composition{}, apperr.New(apperr.CodeInvalidInput, "nothing has been written yet")
	}
	// Ownership before the model check, as in Infer: an id from another campaign is refused
	// whether or not a model happens to be loaded.
	c, err := s.st.Campaign(ctx, in.CampaignID)
	if err != nil {
		return Composition{}, codedStorageErr(err)
	}
	// The row is kept rather than discarded: persona and voice are proposed as fields, and a
	// proposal with nothing on the left of the arrow cannot be reviewed as a replacement.
	var held store.Character
	if in.CharacterID != "" {
		held, err = s.owned(ctx, in.CampaignID, in.CharacterID)
		if err != nil {
			return Composition{}, err
		}
	}
	client := s.settings.koboldClient()
	if client == nil {
		return Composition{ErrorCode: apperr.CodeNoModel}, nil
	}

	var (
		composed  agents.Composition
		proposals Proposals
	)
	if err := s.queues.For(in.CampaignID).Run(ctx, func(runCtx context.Context) error {
		composed, err = agents.NewComposer(client).Compose(runCtx, agents.ComposerInput{
			NarrativeLang: c.NarrativeLang,
			Name:          in.Name,
			Notes:         notes,
			// The player character has no feelings toward themselves, and a disposition row on
			// the PC is state the pressure block and the world tick would both then read.
			WantDisposition: in.Kind != store.KindPC,
			WantShortTerm:   in.Kind != store.KindPC,
		})
		if err != nil {
			return err
		}

		// Read the card that was just composed, not the one on screen: the notes are what this
		// button is about, and the traits should follow from them.
		card := composedCard(composed)
		if card.Empty() {
			return nil
		}
		proposals, err = s.read(runCtx, readRequest{
			client:      client,
			lang:        c.NarrativeLang,
			register:    c.Register,
			campaignID:  in.CampaignID,
			characterID: in.CharacterID,
			name:        firstNonEmpty(composed.Name, in.Name),
			kind:        in.Kind,
			card:        memoryCard(card),
		})
		return err
	}); err != nil {
		// The composer half failed, so there is nothing to review. ERR_BUSY and an unreachable
		// model are states the editor renders inline, not exceptions it throws.
		return Composition{ErrorCode: apperr.CodeOf(err)}, nil
	}

	// Where both agents answered, the composer wins. The reader only ever sees the eight card
	// fields and none of them is a want, so a goal the notes stated plainly ("wants the forge
	// back") reaches it through no route at all — measured, and the reading came back with no
	// goal for a sketch that ends by naming one. The composer read what the author wrote.
	if composed.LongTermGoal != "" {
		proposals.LongTermGoal = composed.LongTermGoal
	}
	if composed.ShortTermGoal != "" {
		proposals.ShortTermGoal = composed.ShortTermGoal
	}

	out := Composition{
		Disposition:       composed.Disposition,
		DispositionReason: composed.DispositionReason,
		HasDisposition:    composed.Disposition != 0,
		Proposals:         proposals,
		Fields:            []FieldProposal{},
		Shortened:         []string{},
	}

	// Trimmed with the rule the store applies, so what the panel offers is what would be
	// saved — and reported field by field rather than quietly cut, as Import does.
	add := func(key, current, proposed string) {
		short := store.TrimField(proposed)
		if short == "" {
			return
		}
		if short != strings.TrimSpace(proposed) {
			out.Shortened = append(out.Shortened, key)
		}
		out.Fields = append(out.Fields, FieldProposal{
			Key: key, Current: strings.TrimSpace(current), Proposed: short,
		})
	}
	add("name", in.Name, composed.Name)
	add("persona", held.Persona, composed.Persona)
	add("voice", held.Voice, composed.Voice)
	current := (&in.Card).Fields()
	for i, f := range (&composed).CardFields() {
		add(composeFieldKeys[i], *current[i], *f)
	}
	return out, nil
}

// composedCard is the eight card fields out of a composition, trimmed as the store would.
func composedCard(c agents.Composition) store.Card {
	var card store.Card
	dest := (&card).Fields()
	for i, f := range (&c).CardFields() {
		*dest[i] = store.TrimField(*f)
	}
	return card
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Notes returns the freeform description a character was composed from.
//
// Kept apart from the card everywhere, because it must never reach a prompt during play: the
// card is what the agents read, and the notes are only the source it was filed from. See
// migration 017.
func (s *CharacterService) Notes(ctx context.Context, campaignID, characterID string) (string, error) {
	if _, err := s.owned(ctx, campaignID, characterID); err != nil {
		return "", err
	}
	notes, err := s.st.Notes(ctx, characterID)
	if err != nil {
		return "", codedStorageErr(err)
	}
	return notes, nil
}

// SaveNotes writes them, trimmed by the store rather than refused — an author who pasted too
// much should lose the tail, not the edit.
func (s *CharacterService) SaveNotes(ctx context.Context, campaignID, characterID, notes string) error {
	if _, err := s.owned(ctx, campaignID, characterID); err != nil {
		return err
	}
	if err := s.st.SetNotes(ctx, characterID, notes); err != nil {
		return codedStorageErr(err)
	}
	return nil
}
