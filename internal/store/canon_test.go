package store

import (
	"context"
	"errors"
	"testing"

	"ipg/internal/rules"
)

func chaoticMagicRider() *rules.Rider {
	return &rules.Rider{
		When:  rules.Predicate{AnyTag: []string{"magic"}},
		Apply: []rules.Tag{{Slug: "chaotic-magic", Label: "chaotic magic", Polarity: -1}},
		OnMiss: []rules.TagOp{{
			Op: rules.OpAdd, Owner: rules.OwnerActor, Slug: "wild-surge",
			Label: "wild surge", Polarity: -1, Scope: rules.ScopeScene,
		}},
	}
}

func TestWorldRuleRoundTripWithRider(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	created, err := s.CreateWorldRule(ctx, WorldRule{
		CampaignID: c.ID, Kind: KindLaw, Text: "Magic is chaotic",
		Weight: 5, Active: true, Rider: chaoticMagicRider(),
	})
	if err != nil {
		t.Fatalf("CreateWorldRule: %v", err)
	}
	if created.ID == "" {
		t.Fatal("no id generated")
	}

	got, err := s.WorldRules(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d rules", len(got))
	}
	r := got[0]
	if r.Text != "Magic is chaotic" || r.Kind != KindLaw || r.Weight != 5 || !r.Active {
		t.Errorf("rule changed: %+v", r)
	}
	if r.Rider == nil {
		t.Fatal("rider lost in the round trip")
	}
	if len(r.Rider.When.AnyTag) != 1 || r.Rider.When.AnyTag[0] != "magic" {
		t.Errorf("predicate changed: %+v", r.Rider.When)
	}
	if len(r.Rider.Apply) != 1 || r.Rider.Apply[0].Polarity != -1 {
		t.Errorf("apply changed: %+v", r.Rider.Apply)
	}
	if len(r.Rider.OnMiss) != 1 || r.Rider.OnMiss[0].Slug != "wild-surge" {
		t.Errorf("consequence changed: %+v", r.Rider.OnMiss)
	}
}

func TestRuleWithoutRiderStaysNil(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	if _, err := s.CreateWorldRule(ctx, WorldRule{
		CampaignID: c.ID, Kind: KindPremise,
		Text: "The world is on the verge of apocalypse", Weight: 5, Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.WorldRules(ctx, c.ID)
	if got[0].Rider != nil {
		t.Errorf("a rider appeared from nowhere: %+v", got[0].Rider)
	}
}

func TestWorldRulesOrderedByWeight(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	for _, spec := range []struct {
		text   string
		weight int
	}{{"light", 1}, {"heavy", 5}, {"medium", 3}} {
		if _, err := s.CreateWorldRule(ctx, WorldRule{
			CampaignID: c.ID, Kind: KindTone, Text: spec.text, Weight: spec.weight, Active: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := s.WorldRules(ctx, c.ID)
	if got[0].Text != "heavy" || got[2].Text != "light" {
		t.Fatalf("wrong order: %s, %s, %s", got[0].Text, got[1].Text, got[2].Text)
	}
}

func TestWorldRuleValidation(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	bad := map[string]WorldRule{
		"empty text":   {CampaignID: c.ID, Kind: KindLaw, Weight: 3, Text: "   "},
		"unknown kind": {CampaignID: c.ID, Kind: "vibe", Weight: 3, Text: "x"},
		"weight 0":     {CampaignID: c.ID, Kind: KindLaw, Weight: 0, Text: "x"},
		"weight 6":     {CampaignID: c.ID, Kind: KindLaw, Weight: 6, Text: "x"},
	}
	for name, r := range bad {
		if _, err := s.CreateWorldRule(ctx, r); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}
}

// A rider that can never fire, or that does nothing when it does, is an authoring mistake.
// Refusing it at the door beats silently doing nothing for the rest of the campaign.
func TestInertRidersAreRejected(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	base := WorldRule{CampaignID: c.ID, Kind: KindLaw, Text: "Magic is chaotic", Weight: 5, Active: true}

	noConditions := base
	noConditions.Rider = &rules.Rider{
		Apply: []rules.Tag{{Slug: "x", Polarity: -1}},
	}
	if _, err := s.CreateWorldRule(ctx, noConditions); err == nil {
		t.Error("a rider with no conditions would never fire; expected rejection")
	}

	noEffects := base
	noEffects.Rider = &rules.Rider{When: rules.Predicate{Always: true}}
	if _, err := s.CreateWorldRule(ctx, noEffects); err == nil {
		t.Error("a rider with no effects does nothing; expected rejection")
	}

	badPolarity := base
	badPolarity.Rider = &rules.Rider{
		When:  rules.Predicate{Always: true},
		Apply: []rules.Tag{{Slug: "x", Polarity: 3}},
	}
	if _, err := s.CreateWorldRule(ctx, badPolarity); err == nil {
		t.Error("polarity outside ±1 should be rejected")
	}

	badConsequence := base
	badConsequence.Rider = &rules.Rider{
		When:   rules.Predicate{Always: true},
		OnMiss: []rules.TagOp{{Op: "explode", Owner: rules.OwnerActor, Slug: "x"}},
	}
	if _, err := s.CreateWorldRule(ctx, badConsequence); err == nil {
		t.Error("an invalid consequence should be rejected")
	}
}

func TestRiderModifierSlugIsNormalised(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	rider := chaoticMagicRider()
	rider.Apply[0].Slug = "  Chaotic Magic!  "
	rider.Apply[0].Label = ""

	if _, err := s.CreateWorldRule(ctx, WorldRule{
		CampaignID: c.ID, Kind: KindLaw, Text: "Magic is chaotic",
		Weight: 5, Active: true, Rider: rider,
	}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.WorldRules(ctx, c.ID)
	if got[0].Rider.Apply[0].Slug != "chaotic-magic" {
		t.Errorf("slug %q not normalised", got[0].Rider.Apply[0].Slug)
	}
	if got[0].Rider.Apply[0].Label != "chaotic-magic" {
		t.Errorf("label %q should fall back to the slug", got[0].Rider.Apply[0].Label)
	}
}

// ActiveRiders is the bridge into the engine, so it must exclude both inactive rules and
// flavour-only ones.
func TestActiveRidersFiltersCorrectly(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	mk := func(text string, active bool, rider *rules.Rider) {
		if _, err := s.CreateWorldRule(ctx, WorldRule{
			CampaignID: c.ID, Kind: KindLaw, Text: text, Weight: 3,
			Active: active, Rider: rider,
		}); err != nil {
			t.Fatal(err)
		}
	}
	mk("active with rider", true, chaoticMagicRider())
	mk("inactive with rider", false, chaoticMagicRider())
	mk("active flavour only", true, nil)

	got, err := s.ActiveRiders(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d riders, want only the active one with a rider", len(got))
	}
	if !got[0].Active || got[0].Rider == nil {
		t.Errorf("%+v", got[0])
	}
}

// The whole point of riders: canon authored in the UI must reach the engine and bite.
func TestAuthoredCanonAffectsARoll(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, pc := newCampaign(t, s)

	if _, err := s.AddTag(ctx, c.ID, rules.Tag{
		Slug: "magic", Label: "magia", Polarity: 1,
		Scope: rules.ScopePermanent, OwnerID: pc.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateWorldRule(ctx, WorldRule{
		CampaignID: c.ID, Kind: KindLaw, Text: "Magic is chaotic",
		Weight: 5, Active: true, Rider: chaoticMagicRider(),
	}); err != nil {
		t.Fatal(err)
	}

	tags, _ := s.ActiveTags(ctx, c.ID, pc.ID)
	riders, _ := s.ActiveRiders(ctx, c.ID)

	res := rules.Resolve(rules.Request{
		Kind: "cast", Seed: c.Seed, Turn: 1,
		Actor:      rules.Participant{ID: pc.ID, Tags: tags},
		ActorSlugs: []string{"magic"},
		Rules:      riders,
	})
	// magic(+1) from the character, chaotic-magic(-1) from canon.
	if res.Outcome.Net != 0 {
		t.Fatalf("net %d, want 0: %s", res.Outcome.Net, rules.Readout(res))
	}
	if len(res.FiredRules) != 1 {
		t.Fatalf("canon did not fire: %v", res.FiredRules)
	}

	// Switching the rule off must remove its bite without deleting the rule.
	all, _ := s.WorldRules(ctx, c.ID)
	all[0].Active = false
	if err := s.UpdateWorldRule(ctx, all[0]); err != nil {
		t.Fatal(err)
	}
	riders, _ = s.ActiveRiders(ctx, c.ID)
	res = rules.Resolve(rules.Request{
		Kind: "cast", Seed: c.Seed, Turn: 1,
		Actor:      rules.Participant{ID: pc.ID, Tags: tags},
		ActorSlugs: []string{"magic"},
		Rules:      riders,
	})
	if res.Outcome.Net != 1 {
		t.Fatalf("deactivated rule still fired: net %d", res.Outcome.Net)
	}
}

func TestDeleteWorldRule(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	r, err := s.CreateWorldRule(ctx, WorldRule{
		CampaignID: c.ID, Kind: KindTone, Text: "Grim", Weight: 2, Active: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWorldRule(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWorldRule(ctx, r.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
	if err := s.UpdateWorldRule(ctx, r); !errors.Is(err, ErrNotFound) {
		t.Errorf("updating a deleted rule: %v", err)
	}
}
