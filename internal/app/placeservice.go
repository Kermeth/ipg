package app

import (
	"context"
	"strings"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// PlaceView is everything the places screen renders.
type PlaceView struct {
	Places []PlaceEntry `json:"places"`
	// Here is the id of the place the open scene is set in, empty for nowhere named.
	Here string `json:"here"`
	// ConditionSlugs is the place-condition vocabulary, from Go so the UI keeps no copy.
	//
	// Offered as a picker for the reason the action-kind field became one: a free-text slug
	// that matches nothing in the catalog is accepted, saved, shown, and inert.
	ConditionSlugs []string `json:"conditionSlugs"`
}

// PlaceEntry is one place with everything the screen shows about it.
type PlaceEntry struct {
	store.Place
	// Conditions are the tags on this place, all of them campaign-scoped by catalog rule.
	Conditions []rules.Tag `json:"conditions"`
	// Links are the ways out, in prose. A place with none is not cut off — travel is a
	// player action and a missing link means "reachable, tell me how".
	Links []PlaceLinkEntry `json:"links"`
	// ParentName is what ParentID points at, resolved here rather than on the screen.
	//
	// The play rail shows a room inside its region ("Cellar Nook, in Ashfall Keep"), and the
	// only other way to get that is to ship every place to the play screen so it can look one
	// id up in a list it otherwise has no use for.
	ParentName string `json:"parentName"`
}

// placeEntry assembles one place: its conditions, its ways out, and what contains it.
//
// Shared with the play screen's rail, which needs exactly this for the one place the scene is
// set in. names maps place id to name and may be nil, in which case the parent and every link
// destination go unnamed rather than costing a query each.
//
// Best-effort throughout, like every other read behind the rail: a place whose conditions or
// links fail to load is still a place, and losing the name of the room is not worth losing the
// screen over.
func placeEntry(ctx context.Context, st *store.Store, campaignID string, pl store.Place, names map[string]string) PlaceEntry {
	entry := PlaceEntry{Place: pl, Conditions: []rules.Tag{}, Links: []PlaceLinkEntry{}}
	// The zero value, which is what a scene set nowhere named carries. Two queries against an
	// empty owner id on every play-screen load, to learn what is already known.
	if pl.ID == "" {
		return entry
	}
	if conditions, err := st.ActiveTags(ctx, campaignID, pl.ID); err == nil {
		entry.Conditions = conditions
	}
	if links, err := st.PlaceLinksFrom(ctx, pl.ID); err == nil {
		for _, l := range links {
			entry.Links = append(entry.Links, PlaceLinkEntry{
				ToID: l.ToID, ToName: names[l.ToID], Travel: l.Travel,
			})
		}
	}
	entry.ParentName = names[pl.ParentID]
	return entry
}

// PlaceLinkEntry is one way out, with the destination's name resolved for display.
type PlaceLinkEntry struct {
	ToID   string `json:"toId"`
	ToName string `json:"toName"`
	Travel string `json:"travel"`
}

// PlaceInput creates or edits a place.
type PlaceInput struct {
	CampaignID  string `json:"campaignId"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	ParentID    string `json:"parentId"`
}

// PlaceLinkInput records how to get from one place to another.
type PlaceLinkInput struct {
	CampaignID string `json:"campaignId"`
	FromID     string `json:"fromId"`
	ToID       string `json:"toId"`
	Travel     string `json:"travel"`
}

// PlaceConditionInput puts a condition on a place, or takes one off.
type PlaceConditionInput struct {
	CampaignID string `json:"campaignId"`
	PlaceID    string `json:"placeId"`
	Slug       string `json:"slug"`
	// Polarity is used only for a slug the catalog does not know. For a known one the catalog
	// overrules it, exactly as it overrules a model.
	Polarity int `json:"polarity"`
}

// PlaceService owns the places of a campaign and the scene's position among them.
//
// Thin, like every bound service: the vocabulary and its scope rule live in internal/rules,
// the rows live in internal/store, and travel is a store write plus a transcript line.
type PlaceService struct {
	st     *store.Store
	queues *modelQueues
	// settings supplies the KoboldCpp client for composing places from notes. Travel and every
	// other method here call no model at all.
	settings *SettingsService
}

// NewPlaceService builds the service.
//
// It borrows the shared queue set for two reasons now: travel writes a turn into the
// transcript, and a turn in flight is reading that transcript to build its prompt; and
// composing places from notes is a model call, which must not overlap a turn either.
func NewPlaceService(st *store.Store, queues *modelQueues, settings *SettingsService) *PlaceService {
	return &PlaceService{st: st, queues: queues, settings: settings}
}

// View loads the places screen.
func (p *PlaceService) View(ctx context.Context, campaignID string) (PlaceView, error) {
	places, err := p.st.Places(ctx, campaignID)
	if err != nil {
		return PlaceView{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	names := make(map[string]string, len(places))
	for _, pl := range places {
		names[pl.ID] = pl.Name
	}

	entries := make([]PlaceEntry, 0, len(places))
	for _, pl := range places {
		entries = append(entries, placeEntry(ctx, p.st, campaignID, pl, names))
	}

	view := PlaceView{Places: entries, ConditionSlugs: rules.PlaceConditionSlugs()}
	if scene, err := p.st.CurrentScene(ctx, campaignID); err == nil {
		if here, ok, _ := p.st.ScenePlace(ctx, campaignID, scene.ID); ok {
			view.Here = here.ID
		}
	}
	return view, nil
}

// Save creates a place or edits an existing one.
//
// The name goes through agents.ProposedPlaceName even though a person typed it. A player
// pasting "The Drowned Crow, a tavern" out of the transcript is the same input the chronicler
// will one day propose, and one validator means one answer about what a place may be called.
func (p *PlaceService) Save(ctx context.Context, in PlaceInput) (store.Place, error) {
	name := agents.ProposedPlaceName(in.Name)
	if name == "" {
		return store.Place{}, apperr.New(apperr.CodeInvalidInput, "that is not a place name")
	}
	if in.ID == "" {
		place, err := p.st.CreatePlace(ctx, in.CampaignID, store.NewPlace{
			Name: name, Description: in.Description, ParentID: in.ParentID,
		})
		if err != nil {
			return store.Place{}, apperr.Wrap(apperr.CodeStorage, err)
		}
		return place, nil
	}

	existing, err := p.st.Place(ctx, in.CampaignID, in.ID)
	if err != nil {
		return store.Place{}, codedStorageErr(err)
	}
	existing.Name = name
	existing.Description = in.Description
	existing.ParentID = in.ParentID
	// Editing a place by hand is the campaign committing to it, which is exactly what
	// promotes a walk-on. Same rule, same one-line implementation.
	existing.Ephemeral = false
	if err := p.st.UpdatePlace(ctx, in.CampaignID, existing); err != nil {
		return store.Place{}, codedStorageErr(err)
	}
	return existing, nil
}

// Delete removes a place. Scenes set there survive it and simply lose their setting: the
// transcript of a scene is still the transcript of it once the room is gone.
func (p *PlaceService) Delete(ctx context.Context, campaignID, placeID string) error {
	if err := p.st.DeletePlace(ctx, campaignID, placeID); err != nil {
		return codedStorageErr(err)
	}
	return nil
}

// Link records how to get from one place to another, or clears it when travel is empty.
func (p *PlaceService) Link(ctx context.Context, in PlaceLinkInput) error {
	if strings.TrimSpace(in.Travel) == "" {
		if err := p.st.RemovePlaceLink(ctx, in.FromID, in.ToID); err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}
		return nil
	}
	if err := p.st.SetPlaceLink(ctx, in.FromID, in.ToID, in.Travel); err != nil {
		return apperr.Wrap(apperr.CodeInvalidInput, err)
	}
	return nil
}

// SetCondition puts a condition on a place.
//
// rules.NormalizePlaceCondition forces campaign scope and refuses anything the condition or
// trait catalogs know. That is not tidiness: tag expiry is campaign-wide and scope-driven, so
// a scene-scoped tag on a tavern is retired when a conversation two miles away ends, and a
// `wounded` tavern would carry an until-healed tag no healing path can ever reach.
func (p *PlaceService) SetCondition(ctx context.Context, in PlaceConditionInput) error {
	c, err := p.st.Campaign(ctx, in.CampaignID)
	if err != nil {
		return codedStorageErr(err)
	}
	if _, err := p.st.Place(ctx, in.CampaignID, in.PlaceID); err != nil {
		return codedStorageErr(err)
	}
	tag, ok := rules.NormalizePlaceCondition(rules.Tag{
		Slug: in.Slug, Polarity: in.Polarity, OwnerID: in.PlaceID,
	}, c.NarrativeLang)
	if !ok {
		return apperr.New(apperr.CodeInvalidInput, "that is not a place condition")
	}
	tag.CreatedTurn = c.TurnCounter
	if _, err := p.st.AddTag(ctx, in.CampaignID, tag); err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	return nil
}

// ClearCondition takes a condition off a place.
func (p *PlaceService) ClearCondition(ctx context.Context, in PlaceConditionInput) error {
	c, err := p.st.Campaign(ctx, in.CampaignID)
	if err != nil {
		return codedStorageErr(err)
	}
	if err := p.st.RemoveTag(ctx, in.CampaignID, in.PlaceID,
		rules.NormalizeSlug(in.Slug), c.TurnCounter); err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	return nil
}

// Travel moves the open scene to another place and says so in the transcript.
//
// No model call at all. The player picks somewhere they know about, the scene is repointed,
// and a system turn records the move — which the Narrator then reads as history on the next
// turn, exactly as it reads everything else that has happened. Anything cleverer would be a
// second opening beat for a scene that has not ended.
//
// There is no reachability check. A missing link means "tell me how", not "you cannot": links
// exist to give the Narrator something true to say about a journey, and turning them into a
// graph the player must satisfy would make authoring one mandatory.
func (p *PlaceService) Travel(ctx context.Context, campaignID, placeID string) (store.Place, error) {
	if p.queues.For(campaignID).Busy() {
		return store.Place{}, apperr.New(apperr.CodeBusy, "a turn is in progress")
	}
	// Travel appends a turn, and appending a turn moves the campaign's counter. A pending
	// check has already written down the turn index its dice come from, so this could not
	// change the roll — but it would move the player somewhere else mid-check, leaving the
	// referee's plan aimed at a room they have left and the preview naming its conditions.
	if err := refuseWhilePending(ctx, p.st, campaignID); err != nil {
		return store.Place{}, err
	}
	place, err := p.st.Place(ctx, campaignID, placeID)
	if err != nil {
		return store.Place{}, codedStorageErr(err)
	}
	scene, err := p.st.CurrentScene(ctx, campaignID)
	if err != nil {
		return store.Place{}, apperr.Wrap(apperr.CodeStorage, err)
	}

	// The prose for the journey, when somebody wrote some. Read before the scene moves, since
	// it is a fact about leaving where they were.
	travel := ""
	if from, ok, _ := p.st.ScenePlace(ctx, campaignID, scene.ID); ok {
		if from.ID == place.ID {
			return place, nil // already there; a no-op should not write a turn
		}
		if links, err := p.st.PlaceLinksFrom(ctx, from.ID); err == nil {
			for _, l := range links {
				if l.ToID == place.ID {
					travel = l.Travel
					break
				}
			}
		}
	}

	if err := p.st.SetScenePlace(ctx, campaignID, scene.ID, place.ID); err != nil {
		return store.Place{}, codedStorageErr(err)
	}

	// A system turn, not a narrator one. It is a statement of fact about the world rather
	// than something the Narrator said, and attributing it to the Narrator would put words in
	// an agent's mouth that no model generated.
	line := place.Name + "."
	if travel != "" {
		line = travel + " " + place.Name + "."
	}
	if _, err := p.st.AppendTurn(ctx, store.TurnDraft{
		CampaignID: campaignID, SceneID: scene.ID,
		Role: store.RoleSystem, Content: line,
	}); err != nil {
		return store.Place{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	return place, nil
}
