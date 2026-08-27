package main

import (
	"context"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// Composing places from a gazetteer.
//
// The third of these, and the least dangerous, because a place's whole mechanical surface is
// the place catalog: nine slugs, campaign-scoped by catalog rule, polarity fixed in the JSON.
// Enumerated into the grammar they are the only things a room can be, so the risk the
// loremaster had to be guarded against — a model inventing arithmetic — does not exist here.
// What it can get wrong is which places there are and how they connect, and both are legible
// in the review.

// ComposePlacesInput is a gazetteer on its way to becoming places.
type ComposePlacesInput struct {
	CampaignID string `json:"campaignId"`
	Notes      string `json:"notes"`
}

// PlaceProposal is one place, as the review panel renders it.
type PlaceProposal struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Parent is the place this one sits inside, by name. Resolved against the proposal and the
	// existing map together; a reference matching nothing resolves to none, never to a ghost.
	Parent     string              `json:"parent"`
	Conditions []PlaceConditionRow `json:"conditions"`
	Links      []PlaceLinkRow      `json:"links"`
	// Existing marks a place already on the map, greyed rather than hidden so a second pass
	// does not look like it changed its mind.
	Existing bool `json:"existing"`
}

// PlaceConditionRow is one condition with its label and polarity resolved from the catalog, so
// the panel can show what it will do to rolls made here rather than only its slug.
type PlaceConditionRow struct {
	Slug     string `json:"slug"`
	Label    string `json:"label"`
	Polarity int    `json:"polarity"`
}

// PlaceLinkRow is one way out, in prose.
type PlaceLinkRow struct {
	To     string `json:"to"`
	Travel string `json:"travel"`
}

// PlaceComposition is a reading of the notes, ready to review.
type PlaceComposition struct {
	Places []PlaceProposal `json:"places"`
	// Dropped is what validation threw away, in the author's face rather than in a log.
	Dropped   []string `json:"dropped"`
	ErrorCode string   `json:"errorCode"`
}

// AcceptPlacesInput is what the author ticked.
type AcceptPlacesInput struct {
	CampaignID string          `json:"campaignId"`
	Places     []PlaceProposal `json:"places"`
}

// ComposePlaces files a gazetteer into places. It writes nothing.
func (p *PlaceService) ComposePlaces(ctx context.Context, in ComposePlacesInput) (PlaceComposition, error) {
	notes := store.TrimPlaceNotes(in.Notes)
	if notes == "" {
		return PlaceComposition{}, apperr.New(apperr.CodeInvalidInput, "nothing has been written yet")
	}
	c, err := p.st.Campaign(ctx, in.CampaignID)
	if err != nil {
		return PlaceComposition{}, codedStorageErr(err)
	}
	client := p.settings.koboldClient()
	if client == nil {
		return PlaceComposition{ErrorCode: apperr.CodeNoModel}, nil
	}

	existing, err := p.st.Places(ctx, in.CampaignID)
	if err != nil {
		return PlaceComposition{}, codedStorageErr(err)
	}
	held := make([]string, 0, len(existing))
	onMap := map[string]bool{}
	for _, e := range existing {
		held = append(held, e.Name)
		onMap[agents.PlaceKey(e.Name)] = true
	}

	var gaz agents.Gazetteer
	if err := p.queues.For(in.CampaignID).Run(ctx, func(runCtx context.Context) error {
		var err error
		gaz, err = agents.NewCartographer(client).Read(runCtx, agents.CartographerInput{
			NarrativeLang: c.NarrativeLang,
			Name:          c.Name,
			Brief:         c.Brief,
			Notes:         notes,
			Existing:      held,
			// The PLACE catalog and nothing else. A `wounded` tavern would carry an
			// until-healed tag no healing path can ever reach.
			Conditions: rules.PlaceConditionSlugs(),
		})
		return err
	}); err != nil {
		return PlaceComposition{ErrorCode: apperr.CodeOf(err)}, nil
	}

	out := PlaceComposition{Places: []PlaceProposal{}, Dropped: gaz.Rejected}
	if out.Dropped == nil {
		out.Dropped = []string{}
	}
	for _, pl := range gaz.Places {
		row := PlaceProposal{
			Name: pl.Name, Description: pl.Description, Parent: pl.Parent,
			Conditions: []PlaceConditionRow{},
			Links:      []PlaceLinkRow{},
			Existing:   onMap[agents.PlaceKey(pl.Name)],
		}
		for _, slug := range pl.Conditions {
			// Resolved through the catalog for display, exactly as the store will resolve it on
			// the way in. The panel shows "pitch dark −1", not "pitch-dark".
			tag, ok := rules.NormalizePlaceCondition(rules.Tag{Slug: slug}, c.NarrativeLang)
			if !ok {
				continue
			}
			row.Conditions = append(row.Conditions, PlaceConditionRow{
				Slug: tag.Slug, Label: tag.Label, Polarity: tag.Polarity,
			})
		}
		for _, l := range pl.Links {
			row.Links = append(row.Links, PlaceLinkRow{To: l.To, Travel: l.Travel})
		}
		out.Places = append(out.Places, row)
	}
	return out, nil
}

// AcceptPlaces creates what the author ticked.
//
// Places are created FIRST and their links second, in two sweeps, because a link may point at
// somewhere later in the same batch — and because a link to a place the author did not tick
// has nowhere to land and is simply skipped.
//
// Everything is re-validated here rather than trusted from the panel: the frontend is ours,
// but a place condition is a rider on every roll made in that place whose KIND it speaks to —
// see rules.PlaceRiders, which stopped emitting always-true riders when a room became something
// that could be good for one thing and bad for another.
func (p *PlaceService) AcceptPlaces(ctx context.Context, in AcceptPlacesInput) (PlaceView, error) {
	c, err := p.st.Campaign(ctx, in.CampaignID)
	if err != nil {
		return PlaceView{}, codedStorageErr(err)
	}

	// Everything already on the map, so a link can point at somewhere written last week.
	byPlace := map[string]string{}
	existing, err := p.st.Places(ctx, in.CampaignID)
	if err != nil {
		return PlaceView{}, codedStorageErr(err)
	}
	for _, e := range existing {
		byPlace[agents.PlaceKey(e.Name)] = e.ID
	}

	for _, row := range in.Places {
		name := agents.ProposedPlaceName(row.Name)
		if name == "" || byPlace[agents.PlaceKey(name)] != "" {
			continue
		}
		// Created EPHEMERAL, exactly as a proposal-table place is: the campaign commits to it
		// by editing it, which is the same rule that promotes a walk-on. Accepting a batch of
		// ten is not the same act as writing one by hand.
		place, err := p.st.CreatePlace(ctx, in.CampaignID, store.NewPlace{
			Name:        name,
			Description: strings.TrimSpace(row.Description),
			Ephemeral:   true,
			CreatedTurn: c.TurnCounter,
		})
		if err != nil {
			return PlaceView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
		}
		byPlace[agents.PlaceKey(name)] = place.ID

		for _, cond := range row.Conditions {
			tag, ok := rules.NormalizePlaceCondition(rules.Tag{
				Slug: cond.Slug, OwnerID: place.ID,
			}, c.NarrativeLang)
			if !ok {
				continue
			}
			tag.CreatedTurn = c.TurnCounter
			if _, err := p.st.AddTag(ctx, in.CampaignID, tag); err != nil {
				return PlaceView{}, apperr.Wrap(apperr.CodeStorage, err)
			}
		}
	}

	// Second sweep: parents and links, now that every accepted place has an id.
	for _, row := range in.Places {
		fromID := byPlace[agents.PlaceKey(agents.ProposedPlaceName(row.Name))]
		if fromID == "" {
			continue
		}
		if parentID := byPlace[agents.PlaceKey(row.Parent)]; parentID != "" && parentID != fromID {
			place, err := p.st.Place(ctx, in.CampaignID, fromID)
			if err == nil && place.ParentID == "" {
				place.ParentID = parentID
				// Deliberately not clearing Ephemeral: this is still the batch landing, not a
				// person editing the place.
				if err := p.st.UpdatePlace(ctx, in.CampaignID, place); err != nil {
					return PlaceView{}, codedStorageErr(err)
				}
			}
		}
		for _, l := range row.Links {
			toID := byPlace[agents.PlaceKey(l.To)]
			travel := strings.TrimSpace(l.Travel)
			if toID == "" || toID == fromID || travel == "" {
				continue
			}
			if err := p.st.SetPlaceLink(ctx, fromID, toID, travel); err != nil {
				return PlaceView{}, apperr.Wrap(apperr.CodeInvalidInput, err)
			}
		}
	}
	return p.View(ctx, in.CampaignID)
}

// PlaceNotes returns the freeform description the map was composed from.
func (p *PlaceService) PlaceNotes(ctx context.Context, campaignID string) (string, error) {
	notes, err := p.st.PlaceNotes(ctx, campaignID)
	if err != nil {
		return "", codedStorageErr(err)
	}
	return notes, nil
}

// SavePlaceNotes writes them, trimmed by the store rather than refused.
func (p *PlaceService) SavePlaceNotes(ctx context.Context, campaignID, notes string) error {
	if err := p.st.SetPlaceNotes(ctx, campaignID, notes); err != nil {
		return codedStorageErr(err)
	}
	return nil
}
