package main

import (
	"context"
	"strings"
	"testing"

	"ipg/internal/agents"
	"ipg/internal/apperr"
	"ipg/internal/rules"
	"ipg/internal/store"
)

func newPlaceService(t *testing.T) (*PlaceService, *SessionService, *store.Store, context.Context) {
	t.Helper()
	play, st, ctx := newSessionService(t)
	return NewPlaceService(st, play.queues, NewSettingsService(st)), play, st, ctx
}

// The Narrator was told what everyone wants and never where anybody is. This is the whole
// point of the milestone: one section, name and description and what is true of the room.
func TestTheNarratorIsToldWhereItIs(t *testing.T) {
	dark, _ := rules.NormalizePlaceCondition(rules.Tag{Slug: "pitch-dark"}, "en")
	block := agents.PlaceBlock("The Cellar", "Low, and colder than the room above.", []rules.Tag{dark})

	for _, want := range []string{"The Cellar", "colder than the room above", "pitch dark"} {
		if !strings.Contains(block, want) {
			t.Errorf("the place block does not mention %q:\n%s", want, block)
		}
	}
	// Nowhere named renders as nothing at all, so a campaign that never uses places reads
	// exactly as it did before migration 012.
	if got := agents.PlaceBlock("", "", nil); got != "" {
		t.Errorf("nowhere rendered as %q", got)
	}
}

// A place name typed by a person goes through the same validator a proposal will, so there is
// one answer to what a place may be called.
func TestSavingAPlaceValidatesTheNameTheSameWayAProposalWould(t *testing.T) {
	places, _, st, ctx := newPlaceService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}

	good, err := places.Save(ctx, PlaceInput{CampaignID: c.ID, Name: "the drowned crow"})
	if err != nil {
		t.Fatal(err)
	}
	if good.Name != "The Drowned Crow" {
		t.Errorf("name = %q", good.Name)
	}
	for _, bad := range []string{"", "none", "The Drowned Crow, a tavern", "  "} {
		if _, err := places.Save(ctx, PlaceInput{CampaignID: c.ID, Name: bad}); apperr.CodeOf(err) != apperr.CodeInvalidInput {
			t.Errorf("Save(%q) returned %v", bad, err)
		}
	}
}

// The catalog is an authority, not a vocabulary — here as everywhere else. And a condition
// meant for a person is refused outright, because an until-healed tag on a building is a tag
// no healing path will ever reach.
func TestAPlaceOnlyTakesPlaceConditions(t *testing.T) {
	places, _, st, ctx := newPlaceService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	cellar, err := places.Save(ctx, PlaceInput{CampaignID: c.ID, Name: "The Cellar"})
	if err != nil {
		t.Fatal(err)
	}

	if err := places.SetCondition(ctx, PlaceConditionInput{
		CampaignID: c.ID, PlaceID: cellar.ID, Slug: "pitch-dark", Polarity: 1,
	}); err != nil {
		t.Fatal(err)
	}
	held, err := st.ActiveTags(ctx, c.ID, cellar.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(held) != 1 {
		t.Fatalf("held = %+v", held)
	}
	if held[0].Polarity != -1 {
		t.Errorf("polarity %d — the catalog did not overrule the +1 that was asked for", held[0].Polarity)
	}
	if held[0].Scope != rules.ScopeCampaign {
		t.Errorf("scope %q — the cellar will go light again when someone ends a scene", held[0].Scope)
	}

	if err := places.SetCondition(ctx, PlaceConditionInput{
		CampaignID: c.ID, PlaceID: cellar.ID, Slug: "wounded", Polarity: -1,
	}); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("the cellar was wounded: %v", err)
	}
}

// Travel is a player action with no model call in it: the scene moves, and a system turn says
// so, which the Narrator then reads as history like anything else that happened.
func TestTravelMovesTheSceneAndSaysSo(t *testing.T) {
	places, _, st, ctx := newPlaceService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	tavern, _ := places.Save(ctx, PlaceInput{CampaignID: c.ID, Name: "The Drowned Crow"})
	cellar, _ := places.Save(ctx, PlaceInput{CampaignID: c.ID, Name: "The Cellar"})
	if err := places.Link(ctx, PlaceLinkInput{
		CampaignID: c.ID, FromID: tavern.ID, ToID: cellar.ID, Travel: "Down the hatch behind the bar, into",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := places.Travel(ctx, c.ID, tavern.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := places.Travel(ctx, c.ID, cellar.ID); err != nil {
		t.Fatal(err)
	}

	scene, _ := st.CurrentScene(ctx, c.ID)
	here, ok, err := st.ScenePlace(ctx, c.ID, scene.ID)
	if err != nil || !ok || here.ID != cellar.ID {
		t.Fatalf("scene is at %+v (found %v)", here, ok)
	}

	turns, err := st.SceneTurns(ctx, c.ID, scene.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 {
		t.Fatalf("turns = %+v", turns)
	}
	last := turns[len(turns)-1]
	// A system turn, not a narrator one: it is a fact about the world, and attributing it to
	// the Narrator would put words in an agent's mouth no model generated.
	if last.Role != store.RoleSystem {
		t.Errorf("role = %q, want %q", last.Role, store.RoleSystem)
	}
	// The link's prose is used when there is some, so the journey reads as somebody wrote it.
	if !strings.Contains(last.Content, "Down the hatch") || !strings.Contains(last.Content, "The Cellar") {
		t.Errorf("travel line = %q", last.Content)
	}

	// Going where you already are writes nothing: a no-op must not fill the transcript.
	if _, err := places.Travel(ctx, c.ID, cellar.ID); err != nil {
		t.Fatal(err)
	}
	turns, _ = st.SceneTurns(ctx, c.ID, scene.ID, 10)
	if len(turns) != 2 {
		t.Errorf("a no-op journey wrote a turn: %+v", turns)
	}
}

// There is no reachability check, and that is deliberate: a missing link means "tell me how",
// not "you cannot". Turning links into a graph the player must satisfy would make authoring
// one mandatory before anybody could walk anywhere.
func TestTravelToAnUnlinkedPlaceIsAllowed(t *testing.T) {
	places, _, st, ctx := newPlaceService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	tavern, _ := places.Save(ctx, PlaceInput{CampaignID: c.ID, Name: "The Drowned Crow"})
	road, _ := places.Save(ctx, PlaceInput{CampaignID: c.ID, Name: "The Coast Road"})

	if _, err := places.Travel(ctx, c.ID, tavern.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := places.Travel(ctx, c.ID, road.ID); err != nil {
		t.Fatalf("an unlinked place was treated as unreachable: %v", err)
	}
}

// Travel writes into the transcript a turn in flight is reading to build its prompt.
func TestTravelIsRefusedDuringATurn(t *testing.T) {
	places, play, st, ctx := newPlaceService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	tavern, _ := places.Save(ctx, PlaceInput{CampaignID: c.ID, Name: "The Drowned Crow"})

	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = play.queueFor(c.ID).Run(ctx, func(context.Context) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started

	if _, err := places.Travel(ctx, c.ID, tavern.ID); apperr.CodeOf(err) != apperr.CodeBusy {
		t.Errorf("Travel during a turn returned %v, want %s", err, apperr.CodeBusy)
	}
	close(release)
	<-done
}
