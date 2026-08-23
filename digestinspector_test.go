package main

import (
	"strings"
	"testing"

	"ipg/internal/rules"
	"ipg/internal/store"
)

// The digest inspector is the only window onto what an NPC actually knows, and for a long
// time it showed the static half of it: CastService.member built the digest from ActiveTags
// with no episodes and no facts, while npcInput built it from EffectiveTags with both. So an
// author looking for a memory that was there saw a digest without it and concluded memory was
// broken — in the one screen whose whole promise is that it does not lie about that.
//
// The remaining difference is retrieval: on a turn, facts are narrowed by FTS against the line
// the player just typed. There is no such line in a roster, so the inspector passes an empty
// query and shows the unfiltered witnessed pool. That is what cast.digestHint now says.
func TestTheInspectorShowsTheSameDigestTheTurnBuilds(t *testing.T) {
	_, st, ctx := newSessionService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	torvin, err := st.CreateNPC(ctx, c.ID, "Torvin", "A greying smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}

	// A tag somebody wrote, and a tag his gear grants him. Only the second one was missing.
	if _, err := st.AddTag(ctx, c.ID, rules.Tag{
		OwnerID: torvin.ID, Slug: "wounded", Label: "wounded",
		Polarity: -1, Scope: rules.ScopeUntilHealed,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateItem(ctx, c.ID, store.NewItem{
		OwnerID: torvin.ID, Name: "a smith's hammer", Kind: "gear", Qty: 1,
		Equipped: true, GrantsSlug: "armed", NeedsEquipped: true,
	}); err != nil {
		t.Fatal(err)
	}

	// Something he did, and something he saw. Witness scoping is the whole point of the
	// second one, so the fact is also witnessed by somebody else who must not be affected.
	if _, err := st.AddEpisode(ctx, store.Episode{
		CampaignID: c.ID, EntityID: torvin.ID, Salience: 4, CreatedTurn: 1,
		Text: "He turned Kess away from the forge with empty pockets.",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddFact(ctx, store.Fact{
		CampaignID: c.ID, Salience: 5, CreatedTurn: 2,
		Text:      "The bandits burned the levy road bridge.",
		Witnesses: []string{torvin.ID},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddFact(ctx, store.Fact{
		CampaignID: c.ID, Salience: 5, CreatedTurn: 2,
		Text:      "Kess paid the harbour clerk in silver.",
		Witnesses: []string{pc.ID},
	}); err != nil {
		t.Fatal(err)
	}

	view, err := NewCastService(st).View(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Members) != 1 {
		t.Fatalf("cast has %d members, want 1", len(view.Members))
	}
	m := view.Members[0]

	for _, want := range []string{
		"wounded",
		"armed",                           // granted by the hammer, and absent for twelve milestones
		"turned Kess away from the forge", // his own episode
		"The bandits burned the levy road bridge.", // a fact he witnessed
	} {
		if !strings.Contains(m.Digest, want) {
			t.Errorf("the digest does not mention %q:\n%s", want, m.Digest)
		}
	}
	// Retrieval is witness-scoped, and an inspector that ignored that would show every NPC
	// everything the campaign knows.
	if strings.Contains(m.Digest, "harbour clerk") {
		t.Errorf("Torvin was shown a fact he did not witness:\n%s", m.Digest)
	}

	// The sheet is a different question from the digest. A granted tag has no row to clear,
	// so listing one beside a "clear this condition" button offers an action that cannot
	// work — CastMember.Tags stays the WRITTEN set on purpose.
	for _, tag := range m.Tags {
		if tag.Slug == "armed" {
			t.Error("a granted tag reached the sheet, where it cannot be cleared")
		}
	}
	if len(m.Tags) != 1 || m.Tags[0].Slug != "wounded" {
		t.Errorf("sheet tags = %+v, want just the written wounded", m.Tags)
	}
}
