package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/rules"
	"ipg/internal/store"
)

// The whole map-building path against a live model.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveComposePlaces -v
//
// The agent's live test covers whether the map is any good. This covers what only the service
// can be wrong about: that the two accept sweeps join up a batch whose links point forward,
// that conditions land campaign-scoped through the catalog, and — the one that matters — that
// an accepted condition actually reaches the dice as a rider on rolls made there.
func TestLiveComposePlacesThenAccept(t *testing.T) {
	url := os.Getenv("IPG_KOBOLD_URL")
	if url == "" {
		t.Skip("IPG_KOBOLD_URL not set")
	}
	ctx := context.Background()

	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetSetting(ctx, "kobold.endpoint", url); err != nil {
		t.Fatal(err)
	}
	settings := NewSettingsService(st)
	if err := settings.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	places := NewPlaceService(st, newModelQueues(), settings)

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Trancos",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}

	const notes = "Ardsmoor is a walled town on the estuary, crowded and loud.\n\n" +
		"Down on Harbour Row is the Drowned Crow, a low tavern under the sea wall. It has a " +
		"cellar the landlord will not go into — no lamp stays lit down there.\n\n" +
		"The Hollow Forge stands an hour out of town along the levy road. The floor is all " +
		"broken slate and you cannot cross it quickly."

	start := time.Now()
	got, err := places.ComposePlaces(ctx, ComposePlacesInput{CampaignID: c.ID, Notes: notes})
	if err != nil {
		t.Fatalf("ComposePlaces: %v", err)
	}
	if got.ErrorCode != "" {
		t.Fatalf("errorCode = %q", got.ErrorCode)
	}
	t.Logf("composed in %v — %d places", time.Since(start).Round(time.Millisecond), len(got.Places))
	for _, pl := range got.Places {
		t.Logf("   %s%s", pl.Name, parentSuffix(pl.Parent))
		t.Logf("      %s", pl.Description)
		for _, cd := range pl.Conditions {
			t.Logf("      %+d %s (%s)", cd.Polarity, cd.Label, cd.Slug)
		}
		for _, l := range pl.Links {
			t.Logf("      -> %s: %s", l.To, l.Travel)
		}
	}
	for _, why := range got.Dropped {
		t.Logf("   dropped: %s", why)
	}

	if len(got.Places) < 3 {
		t.Fatalf("%d places from notes describing at least three", len(got.Places))
	}
	// Nothing is written until a tick.
	before, err := places.View(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Places) != 0 {
		t.Fatalf("ComposePlaces wrote %d places", len(before.Places))
	}

	view, err := places.AcceptPlaces(ctx, AcceptPlacesInput{CampaignID: c.ID, Places: got.Places})
	if err != nil {
		t.Fatalf("AcceptPlaces: %v", err)
	}
	if len(view.Places) != len(got.Places) {
		t.Errorf("accepted %d places, %d landed", len(got.Places), len(view.Places))
	}

	var links, conditions int
	for _, e := range view.Places {
		links += len(e.Links)
		conditions += len(e.Conditions)
		if !e.Ephemeral {
			t.Errorf("%q landed as though authored by hand", e.Name)
		}
		for _, cd := range e.Conditions {
			// Campaign scope, forced by the catalog. Any other scope and the tavern would
			// empty because someone finished an argument in a cellar two miles away.
			if cd.Scope != rules.ScopeCampaign {
				t.Errorf("%q carries %q at scope %q", e.Name, cd.Slug, cd.Scope)
			}
			if _, ok := rules.CanonicalPlaceCondition(cd.Slug); !ok {
				t.Errorf("%q carries %q, which is not a place condition", e.Name, cd.Slug)
			}
		}
	}
	if links == 0 {
		t.Error("the notes describe a town with a tavern down the road and no link landed")
	}
	if conditions == 0 {
		t.Fatal("no conditions landed, so the rider path cannot be checked")
	}

	// The whole point of a place condition: it reaches the dice as an always-true rider on
	// every roll made there. A condition that stores and never fires is decoration.
	for _, e := range view.Places {
		if len(e.Conditions) == 0 {
			continue
		}
		res := rules.Resolve(rules.Request{
			Seed: 1, Turn: 1, Kind: "move",
			Rules: rules.PlaceRiders(e.Conditions),
		})
		t.Logf("a roll in %s: fired=%v modifiers=%+v", e.Name, res.FiredRules, res.Modifiers)
		if len(res.FiredRules) != len(e.Conditions) {
			t.Errorf("%q has %d conditions and %d fired", e.Name, len(e.Conditions), len(res.FiredRules))
		}
		break
	}
}

func parentSuffix(parent string) string {
	if strings.TrimSpace(parent) == "" {
		return ""
	}
	return "  (inside " + parent + ")"
}
