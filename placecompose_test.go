package main

import (
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

func TestComposePlacesRefusesEmptyNotes(t *testing.T) {
	p, _, st, ctx := newPlaceService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	for _, notes := range []string{"", "  \n "} {
		_, err := p.ComposePlaces(ctx, ComposePlacesInput{CampaignID: c.ID, Notes: notes})
		if apperr.CodeOf(err) != apperr.CodeInvalidInput {
			t.Errorf("ComposePlaces(%q) = %v, want ERR_INVALID_INPUT", notes, err)
		}
	}
}

func TestComposePlacesReportsNoModelAsData(t *testing.T) {
	p, _, st, ctx := newPlaceService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.ComposePlaces(ctx, ComposePlacesInput{
		CampaignID: c.ID, Notes: "Ardsmoor is a walled town.",
	})
	if err != nil {
		t.Fatalf("ComposePlaces threw for a missing model: %v", err)
	}
	if got.ErrorCode != apperr.CodeNoModel {
		t.Errorf("errorCode = %q, want %q", got.ErrorCode, apperr.CodeNoModel)
	}
}

func TestPlaceNotesRoundTrip(t *testing.T) {
	p, _, st, ctx := newPlaceService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "C", CharacterName: "Trancos", Brief: "A kingdom rots.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SavePlaceNotes(ctx, c.ID, "  Ardsmoor is a walled town.  "); err != nil {
		t.Fatal(err)
	}
	got, err := p.PlaceNotes(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != "Ardsmoor is a walled town." {
		t.Errorf("notes = %q", got)
	}

	// Three notes columns now, and they must not be the same column. The world's and the
	// campaign's brief are both untouched by writing the map's.
	world, err := st.WorldNotes(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if world != "" {
		t.Errorf("world notes = %q, want untouched", world)
	}
	reloaded, err := st.Campaign(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Brief != "A kingdom rots." {
		t.Errorf("brief = %q, want left alone", reloaded.Brief)
	}
}

// The two sweeps are the point: a link may name somewhere later in the same batch, so places
// are created first and joined up second.
func TestAcceptPlacesCreatesAMapWithItsRoads(t *testing.T) {
	p, _, st, ctx := newPlaceService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}

	view, err := p.AcceptPlaces(ctx, AcceptPlacesInput{
		CampaignID: c.ID,
		Places: []PlaceProposal{
			{
				Name: "Ardsmoor", Description: "A walled town.",
				Conditions: []PlaceConditionRow{{Slug: "crowded"}},
				// Points forward at a place created later in this same batch.
				Links: []PlaceLinkRow{{To: "The Drowned Crow", Travel: "Down Harbour Row."}},
			},
			{Name: "The Drowned Crow", Description: "A low tavern.", Parent: "Ardsmoor"},
			// Refused: a description is not a place name.
			{Name: "a low room somewhere under the sea wall where people drink"},
		},
	})
	if err != nil {
		t.Fatalf("AcceptPlaces: %v", err)
	}

	if len(view.Places) != 2 {
		t.Fatalf("places = %d, want the description refused", len(view.Places))
	}
	byName := map[string]PlaceEntry{}
	for _, e := range view.Places {
		byName[e.Name] = e
	}
	town, ok := byName["Ardsmoor"]
	if !ok {
		t.Fatalf("Ardsmoor was not created: %+v", view.Places)
	}
	// Created ephemeral, exactly as a proposal-table place is: the campaign commits to one by
	// editing it, which is the same rule that promotes a walk-on.
	if !town.Ephemeral {
		t.Error("an accepted place was created as though it had been authored by hand")
	}
	if len(town.Links) != 1 || town.Links[0].ToName != "The Drowned Crow" {
		t.Errorf("links = %+v — the forward reference did not resolve", town.Links)
	}
	if len(town.Conditions) != 1 || town.Conditions[0].Slug != "crowded" {
		t.Fatalf("conditions = %+v", town.Conditions)
	}
	// The catalog decides what a condition means and how long it lasts. Campaign scope
	// especially: any scene ending anywhere retires a scene-scoped tag, so a `crowded` tavern
	// would empty because somebody finished an argument in a cellar two miles away.
	if town.Conditions[0].Scope != rules.ScopeCampaign {
		t.Errorf("scope = %q, want campaign", town.Conditions[0].Scope)
	}
	if town.Conditions[0].Label == "" {
		t.Error("the condition reached the rail with no label")
	}

	tavern := byName["The Drowned Crow"]
	if tavern.ParentID != town.ID {
		t.Errorf("parent = %q, want %q", tavern.ParentID, town.ID)
	}
}

// A place condition is an always-true rider on every roll made there, so the catalog is the
// whole vocabulary — and a room must never be able to be wounded.
func TestAcceptPlacesRefusesAConditionOutsideThePlaceCatalog(t *testing.T) {
	p, _, st, ctx := newPlaceService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	view, err := p.AcceptPlaces(ctx, AcceptPlacesInput{
		CampaignID: c.ID,
		Places: []PlaceProposal{{
			Name: "The Drowned Crow", Description: "A tavern.",
			Conditions: []PlaceConditionRow{
				{Slug: "wounded"}, {Slug: "invented-nonsense"}, {Slug: "crowded"},
			},
		}},
	})
	if err != nil {
		t.Fatalf("AcceptPlaces: %v", err)
	}
	if len(view.Places) != 1 {
		t.Fatalf("places = %+v", view.Places)
	}
	got := view.Places[0].Conditions
	if len(got) != 1 || got[0].Slug != "crowded" {
		t.Errorf("conditions = %+v, want only the catalog entry", got)
	}
}

// A road pointing at a place the author did not tick has nowhere to land. Skipping it is what
// makes accepting a subset of a map produce a map rather than a set of dangling roads.
func TestAcceptPlacesSkipsLinksToPlacesNobodyTicked(t *testing.T) {
	p, _, st, ctx := newPlaceService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	view, err := p.AcceptPlaces(ctx, AcceptPlacesInput{
		CampaignID: c.ID,
		Places: []PlaceProposal{{
			Name: "Ardsmoor", Description: "A walled town.",
			Parent: "Somewhere Untucked",
			Links: []PlaceLinkRow{
				{To: "Somewhere Untucked", Travel: "Along a road that does not exist."},
				{To: "Ardsmoor", Travel: "A road to itself."},
			},
		}},
	})
	if err != nil {
		t.Fatalf("AcceptPlaces: %v", err)
	}
	if len(view.Places) != 1 {
		t.Fatalf("places = %+v", view.Places)
	}
	if len(view.Places[0].Links) != 0 {
		t.Errorf("links = %+v, want both skipped", view.Places[0].Links)
	}
	if view.Places[0].ParentID != "" {
		t.Errorf("parent = %q, want none", view.Places[0].ParentID)
	}
}

// Re-running a pass must not create the town twice, matched on slug so the article cannot
// smuggle a duplicate through.
func TestAcceptPlacesDoesNotDuplicateWhatIsAlreadyOnTheMap(t *testing.T) {
	p, _, st, ctx := newPlaceService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	batch := AcceptPlacesInput{
		CampaignID: c.ID,
		Places:     []PlaceProposal{{Name: "The Drowned Crow", Description: "A tavern."}},
	}
	if _, err := p.AcceptPlaces(ctx, batch); err != nil {
		t.Fatal(err)
	}
	// Once more, and once more without the article.
	batch.Places = append(batch.Places, PlaceProposal{Name: "drowned crow", Description: "Again."})
	view, err := p.AcceptPlaces(ctx, batch)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Places) != 1 {
		t.Errorf("places = %d, want 1", len(view.Places))
		for _, e := range view.Places {
			t.Logf("   %s", e.Name)
		}
	}
}

func TestPlaceNotesTrimmedToTheCap(t *testing.T) {
	long := strings.Repeat("ñ", store.MaxPlaceNotes+200)
	got := store.TrimPlaceNotes(long)
	if n := len([]rune(got)); n != store.MaxPlaceNotes {
		t.Errorf("kept %d runes, want %d", n, store.MaxPlaceNotes)
	}
	if strings.ContainsRune(got, '�') {
		t.Error("notes were cut mid-rune on the way to the model")
	}
}
