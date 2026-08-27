package store

import (
	"context"
	"errors"
	"testing"

	"ipg/internal/rules"
)

// Two passes naming the same tavern must produce one tavern. The slug is what does it, which
// is why it is derived from the name rather than stored beside it.
func TestOneTavernHoweverItIsSpelled(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	first, err := s.CreatePlace(ctx, c.ID, NewPlace{Name: "The Drowned Crow", Description: "Low beams."})
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.CreatePlace(ctx, c.ID, NewPlace{Name: "the drowned crow"})
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != first.ID {
		t.Errorf("two rows for one tavern: %q and %q", first.ID, again.ID)
	}
	// And the first one's description was not clobbered by a later bare mention of it.
	if again.Description != "Low beams." {
		t.Errorf("description = %q", again.Description)
	}

	places, err := s.Places(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(places) != 1 {
		t.Errorf("places = %+v", places)
	}
}

// A rename onto another place's slug is refused rather than merged. Merging means deciding
// what happens to two sets of tags, links and scenes, and none of those answers should be a
// side effect of fixing a typo.
func TestRenamingOntoAnotherPlaceIsRefused(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	crow, _ := s.CreatePlace(ctx, c.ID, NewPlace{Name: "The Drowned Crow"})
	kettle, _ := s.CreatePlace(ctx, c.ID, NewPlace{Name: "The Copper Kettle"})

	kettle.Name = "the drowned crow"
	if err := s.UpdatePlace(ctx, c.ID, kettle); err == nil {
		t.Error("two places were allowed to share a slug")
	}
	// The rename that is only a rename still works, and the slug follows the name — a stale
	// slug would stop deduplicating the thing it was derived from.
	crow.Name = "The Drowned Crow Inn"
	if err := s.UpdatePlace(ctx, c.ID, crow); err != nil {
		t.Fatal(err)
	}
	got, err := s.Place(ctx, c.ID, crow.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Slug != "the-drowned-crow-inn" {
		t.Errorf("slug = %q, did not follow the name", got.Slug)
	}
}

// The hazard the third catalog exists to prevent, exercised end to end against the real
// expiry paths. A tag on a room must not be retired by an event the room had nothing to do
// with — and both of these are campaign-wide, so "the scene it belongs to" is not a thing
// either of them can consult.
func TestEndingASceneElsewhereDoesNotEmptyTheTavern(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	tavern, err := s.CreatePlace(ctx, c.ID, NewPlace{Name: "The Drowned Crow"})
	if err != nil {
		t.Fatal(err)
	}
	crowded, ok := rules.NormalizePlaceCondition(rules.Tag{Slug: "crowded", OwnerID: tavern.ID}, "en")
	if !ok {
		t.Fatal("crowded was refused")
	}
	if _, err := s.AddTag(ctx, c.ID, crowded); err != nil {
		t.Fatal(err)
	}

	// A conversation ends two miles away, and a die is rolled somewhere else again.
	if _, err := s.ExpireBoundary(ctx, c.ID, rules.BoundaryScene, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ExpireExchange(ctx, c.ID, 6); err != nil {
		t.Fatal(err)
	}

	still, err := s.ActiveTags(ctx, c.ID, tavern.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(still) != 1 || still[0].Slug != "crowded" {
		t.Errorf("the tavern emptied because something happened elsewhere: %+v", still)
	}
}

// A place's conditions reach the dice as riders, and WHAT IS BEING ATTEMPTED decides which of
// them fire. Read from the store here, so the wiring between the tag rows and
// rules.PlaceRiders is covered and not just the pure function.
func TestAPlacesConditionsBecomeRiders(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	cellar, _ := s.CreatePlace(ctx, c.ID, NewPlace{Name: "The Cellar"})
	for _, slug := range []string{"pitch-dark", "cramped"} {
		tag, ok := rules.NormalizePlaceCondition(rules.Tag{Slug: slug, OwnerID: cellar.ID}, "en")
		if !ok {
			t.Fatalf("%q was refused", slug)
		}
		if _, err := s.AddTag(ctx, c.ID, tag); err != nil {
			t.Fatal(err)
		}
	}

	riders, err := s.PlaceRiders(ctx, c.ID, cellar.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Three: the dark hinders four kinds and helps one, and cramped hinders three.
	if len(riders) != 3 {
		t.Fatalf("riders = %+v", riders)
	}

	net := func(kind string) int {
		return rules.Resolve(rules.Request{
			Kind: kind, Seed: 1, Turn: 1,
			Actor: rules.Participant{ID: "chr_1"}, Rules: riders,
		}).Outcome.Net
	}

	// THE SAME ROOM, TWO ATTEMPTS, TWO ANSWERS — read out of the tag rows rather than off a
	// hand-built slice, so the wiring between what the store holds and what the dice see is
	// covered and not just the pure function.
	//
	// Crossing a dark cramped cellar is worth -2: the dark hinders moving and so does the
	// cramp. Hiding in the same cellar is worth +1, because the dark is the best thing that
	// could happen to somebody hiding and the cramp has no opinion about it. Before this, both
	// were -2 — the room taxed the attempt whatever the attempt was.
	if got := net(rules.KindMove); got != -2 {
		t.Errorf("crossing the cellar: net %d, want -2", got)
	}
	if got := net(rules.KindSneak); got != 1 {
		t.Errorf("hiding in the cellar: net %d, want +1", got)
	}
	// And a conversation in it is untouched by either, which is what stops a room being a tax.
	if got := net(rules.KindPersuade); got != 0 {
		t.Errorf("talking in the cellar: net %d, want 0", got)
	}

	// Nowhere named is not an error, it is the ordinary state of every campaign that does not
	// use places and of every scene recorded before migration 012.
	none, err := s.PlaceRiders(ctx, c.ID, "")
	if err != nil || len(none) != 0 {
		t.Errorf("PlaceRiders(nowhere) = %+v, %v", none, err)
	}
}

// Ending a scene is a transition, not a journey: the player is still in the tavern unless
// they walk out of it. Losing that at the boundary would take the Narrator's only statement
// of place away at exactly the moment the transcript is cleared.
func TestANewSceneOpensWhereTheLastOneEnded(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	tavern, _ := s.CreatePlace(ctx, c.ID, NewPlace{Name: "The Drowned Crow"})
	first, err := s.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetScenePlace(ctx, c.ID, first.ID, tavern.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.EndScene(ctx, c.ID); err != nil {
		t.Fatal(err)
	}

	next, err := s.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if next.ID == first.ID {
		t.Fatal("the scene did not actually close")
	}
	here, ok, err := s.ScenePlace(ctx, c.ID, next.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || here.ID != tavern.ID {
		t.Errorf("the new scene opened at %+v (found: %v), want the tavern", here, ok)
	}
}

// A scene must survive the deletion of the room it happened in: the transcript of it is still
// the transcript of it.
func TestDeletingAPlaceLeavesItsScenesAlone(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	tavern, _ := s.CreatePlace(ctx, c.ID, NewPlace{Name: "The Drowned Crow"})
	scene, _ := s.CurrentScene(ctx, c.ID)
	if err := s.SetScenePlace(ctx, c.ID, scene.ID, tavern.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePlace(ctx, c.ID, tavern.ID); err != nil {
		t.Fatal(err)
	}

	if _, ok, err := s.ScenePlace(ctx, c.ID, scene.ID); err != nil || ok {
		t.Errorf("scene place after deletion: found=%v err=%v", ok, err)
	}
	if _, err := s.CurrentScene(ctx, c.ID); err != nil {
		t.Errorf("the scene did not survive its room: %v", err)
	}
	if err := s.DeletePlace(ctx, c.ID, tavern.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting twice returned %v", err)
	}
}

// Travel prose is one-directional. "Down the cellar stairs" is not "up the cellar stairs",
// and generating the reverse would put words in the world's mouth nobody wrote.
func TestALinkGoesOneWayAndIsProse(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	tavern, _ := s.CreatePlace(ctx, c.ID, NewPlace{Name: "The Drowned Crow"})
	cellar, _ := s.CreatePlace(ctx, c.ID, NewPlace{Name: "The Cellar"})

	if err := s.SetPlaceLink(ctx, tavern.ID, cellar.ID, "down the hatch behind the bar"); err != nil {
		t.Fatal(err)
	}
	out, err := s.PlaceLinksFrom(ctx, tavern.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Travel != "down the hatch behind the bar" {
		t.Errorf("links = %+v", out)
	}
	back, err := s.PlaceLinksFrom(ctx, cellar.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(back) != 0 {
		t.Errorf("the reverse was invented: %+v", back)
	}

	// Re-linking replaces the prose rather than adding a second row.
	if err := s.SetPlaceLink(ctx, tavern.ID, cellar.ID, "through the hatch"); err != nil {
		t.Fatal(err)
	}
	out, _ = s.PlaceLinksFrom(ctx, tavern.ID)
	if len(out) != 1 || out[0].Travel != "through the hatch" {
		t.Errorf("links = %+v", out)
	}
	if err := s.SetPlaceLink(ctx, tavern.ID, tavern.ID, "in circles"); err == nil {
		t.Error("a place was linked to itself")
	}
}
