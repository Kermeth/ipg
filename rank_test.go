package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/store"
)

// A rank belongs to the MEMBERSHIP, not to the faction, so FactionsOf could never carry it —
// it selects faction ids alone. The result was silent data loss: CastMember.Rank was declared
// and read by the editor but never assigned, so a rank saved on an NPC came back empty when
// the editor was reopened, and the next save wrote that empty value back over it.
func TestAMembershipRankSurvivesASaveAndReachesTheDigest(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cast := NewCastService(st)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	faction, err := st.CreateFaction(ctx, store.Faction{
		CampaignID: c.ID, Name: "Warriors of Winda",
		Ideology: "Winda is a legendary sorceress who deserves worship.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddTenet(ctx, faction.ID, "Follow a strong code of camaraderie.", 5); err != nil {
		t.Fatal(err)
	}

	view, err := cast.Save(ctx, NPCInput{
		CampaignID: c.ID, Name: "Torvin", Persona: "A greying smith.",
		GoalStatus: store.GoalActive,
		FactionID:  faction.ID, Rank: "captain",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Members) != 1 {
		t.Fatalf("members = %d", len(view.Members))
	}

	// What the editor is handed when it reopens. Empty here is what wiped the rank on the
	// next save.
	m := view.Members[0]
	if m.Rank != "captain" {
		t.Errorf("Rank = %q, want captain", m.Rank)
	}
	if m.FactionID != faction.ID {
		t.Errorf("FactionID = %q", m.FactionID)
	}

	// And the same read feeds the digest, so the NPC knows what they are rather than only
	// where they belong.
	if !strings.Contains(m.Digest, "You are captain of Warriors of Winda") {
		t.Errorf("the digest does not name the rank:\n%s", m.Digest)
	}

	// Re-saving what the editor was given must not lose it — the loop that caused the bug.
	again, err := cast.Save(ctx, NPCInput{
		CampaignID: c.ID, ID: m.Character.ID, Name: m.Character.Name,
		Persona: m.Character.Persona, GoalStatus: store.GoalActive,
		FactionID: m.FactionID, Rank: m.Rank,
	})
	if err != nil {
		t.Fatal(err)
	}
	if again.Members[0].Rank != "captain" {
		t.Errorf("a round trip through the editor lost the rank: %q", again.Members[0].Rank)
	}

	// A member with no rank stays a plain member rather than acquiring an empty one.
	if rank, err := st.RankIn(ctx, "chr_nobody", faction.ID); err != nil || rank != "" {
		t.Errorf("RankIn for a non-member = %q, %v", rank, err)
	}
}
