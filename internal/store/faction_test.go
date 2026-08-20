package store

import (
	"context"
	"errors"
	"testing"
)

func windaFaction(campaignID string) Faction {
	return Faction{
		CampaignID:    campaignID,
		Name:          "Warriors of Winda",
		Summary:       "A martial order sworn to a legendary sorceress.",
		Ideology:      "Winda deserves worship; her warriors owe each other everything.",
		LongTermGoal:  "Restore Winda's name to the histories",
		ShortTermGoal: "Recover the stolen reliquary",
		GoalStatus:    GoalActive,
		NextStep:      "Question the caravan master",
	}
}

func TestFactionRoundTrip(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	created, err := s.CreateFaction(ctx, windaFaction(c.ID))
	if err != nil {
		t.Fatalf("CreateFaction: %v", err)
	}
	if created.ID == "" {
		t.Fatal("no id generated")
	}

	got, err := s.Factions(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d factions", len(got))
	}
	f := got[0]
	if f.Name != "Warriors of Winda" || f.ShortTermGoal != "Recover the stolen reliquary" {
		t.Errorf("faction changed: %+v", f)
	}
	if f.GoalStatus != GoalActive {
		t.Errorf("goal status %q", f.GoalStatus)
	}
	if f.Tenets == nil {
		t.Error("tenets should be an empty slice, not nil, so JSON gives [] not null")
	}
}

func TestGoalStatusDefaultsAndValidates(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	f := windaFaction(c.ID)
	f.GoalStatus = ""
	created, err := s.CreateFaction(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	if created.GoalStatus != GoalActive {
		t.Errorf("status %q, want active by default", created.GoalStatus)
	}

	f = windaFaction(c.ID)
	f.GoalStatus = "vibing"
	if _, err := s.CreateFaction(ctx, f); err == nil {
		t.Error("an unknown goal status should be rejected")
	}

	f = windaFaction(c.ID)
	f.Name = "   "
	if _, err := s.CreateFaction(ctx, f); err == nil {
		t.Error("a nameless faction should be rejected")
	}
}

// Tenets are what shape every member, so they must survive with their weighting order.
func TestTenetsOrderedByWeight(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)
	f, _ := s.CreateFaction(ctx, windaFaction(c.ID))

	if _, err := s.AddTenet(ctx, f.ID, "Never leave a comrade behind", 5); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTenet(ctx, f.ID, "Speak Winda's name before battle", 2); err != nil {
		t.Fatal(err)
	}

	got, _ := s.Factions(ctx, c.ID)
	if len(got[0].Tenets) != 2 {
		t.Fatalf("got %d tenets", len(got[0].Tenets))
	}
	if got[0].Tenets[0].Weight != 5 {
		t.Errorf("heaviest tenet should lead, got %+v", got[0].Tenets[0])
	}

	if _, err := s.AddTenet(ctx, f.ID, "  ", 3); err == nil {
		t.Error("an empty tenet should be rejected")
	}
	if _, err := s.AddTenet(ctx, f.ID, "x", 9); err == nil {
		t.Error("weight outside 1..5 should be rejected")
	}

	if err := s.DeleteTenet(ctx, got[0].Tenets[0].ID); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Factions(ctx, c.ID)
	if len(got[0].Tenets) != 1 {
		t.Errorf("tenet not deleted")
	}
}

// The chronicler will later move standing unattended, so a runaway value must be
// impossible rather than merely unlikely.
func TestStandingIsClamped(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)
	f, _ := s.CreateFaction(ctx, windaFaction(c.ID))

	for _, spec := range []struct{ set, want int }{
		{2, 2}, {99, StandingMax}, {-99, StandingMin}, {0, 0},
	} {
		if err := s.SetStanding(ctx, c.ID, f.ID, spec.set, "because"); err != nil {
			t.Fatal(err)
		}
		got, err := s.StandingWith(ctx, c.ID, f.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got != spec.want {
			t.Errorf("set %d, stored %d, want %d", spec.set, got, spec.want)
		}
	}

	// Unset standing reads as neutral rather than failing.
	if v, err := s.StandingWith(ctx, c.ID, "fac_missing"); err != nil || v != 0 {
		t.Errorf("missing standing: %d %v", v, err)
	}
}

func TestStandingSurfacesOnTheFaction(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)
	f, _ := s.CreateFaction(ctx, windaFaction(c.ID))

	if err := s.SetStanding(ctx, c.ID, f.ID, -2, "stole their reliquary"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Factions(ctx, c.ID)
	if got[0].Standing != -2 || got[0].StandingReason != "stole their reliquary" {
		t.Errorf("standing not joined onto the faction: %+v", got[0])
	}
}

// Membership is the leverage: it is what pulls a faction's tenets and standing into a
// member's digest, so authoring the code once shapes every member.
func TestMembershipDrivesFactionLookup(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)
	f, _ := s.CreateFaction(ctx, windaFaction(c.ID))
	if _, err := s.AddTenet(ctx, f.ID, "Never leave a comrade behind", 5); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStanding(ctx, c.ID, f.ID, 2, "avenged their captain"); err != nil {
		t.Fatal(err)
	}

	// A stranger belongs to nothing.
	if got, err := s.FactionsOf(ctx, c.ID, "npc_stranger"); err != nil || len(got) != 0 {
		t.Fatalf("stranger: %+v %v", got, err)
	}

	if err := s.SetMembership(ctx, "npc_torvin", f.ID, "captain"); err != nil {
		t.Fatal(err)
	}
	got, err := s.FactionsOf(ctx, c.ID, "npc_torvin")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d factions", len(got))
	}
	// The member's digest needs the code AND the standing, both arriving here.
	if len(got[0].Tenets) != 1 {
		t.Error("tenets did not come with the membership")
	}
	if got[0].Standing != 2 {
		t.Errorf("standing %d did not come with the membership", got[0].Standing)
	}

	// Re-setting a membership updates the rank rather than duplicating.
	if err := s.SetMembership(ctx, "npc_torvin", f.ID, "warlord"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.FactionsOf(ctx, c.ID, "npc_torvin"); len(got) != 1 {
		t.Errorf("membership duplicated: %d", len(got))
	}

	if err := s.RemoveMembership(ctx, "npc_torvin", f.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.FactionsOf(ctx, c.ID, "npc_torvin"); len(got) != 0 {
		t.Error("membership survived removal")
	}
	if err := s.RemoveMembership(ctx, "npc_torvin", f.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second removal: %v", err)
	}
	if err := s.SetMembership(ctx, "", f.ID, ""); err == nil {
		t.Error("a membership with no entity should be rejected")
	}
}

func TestDeleteFactionCascades(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)
	f, _ := s.CreateFaction(ctx, windaFaction(c.ID))

	if _, err := s.AddTenet(ctx, f.ID, "Never leave a comrade behind", 5); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMembership(ctx, "npc_torvin", f.ID, "captain"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStanding(ctx, c.ID, f.ID, 2, "x"); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteFaction(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`SELECT COUNT(*) FROM factions`,
		`SELECT COUNT(*) FROM faction_tenets`,
		`SELECT COUNT(*) FROM memberships`,
		`SELECT COUNT(*) FROM faction_standing`,
	} {
		var n int
		if err := s.db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s left %d rows", q, n)
		}
	}
}

func TestUpdateFaction(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)
	f, _ := s.CreateFaction(ctx, windaFaction(c.ID))

	f.ShortTermGoal = "Find leverage over the guild"
	f.GoalStatus = GoalBlocked
	if err := s.UpdateFaction(ctx, f); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Factions(ctx, c.ID)
	if got[0].GoalStatus != GoalBlocked || got[0].ShortTermGoal != "Find leverage over the guild" {
		t.Errorf("update lost fields: %+v", got[0])
	}

	f.ID = "fac_missing"
	if err := s.UpdateFaction(ctx, f); !errors.Is(err, ErrNotFound) {
		t.Errorf("updating a missing faction: %v", err)
	}
}
