package main

import (
	"strings"
	"testing"

	"ipg/internal/store"
)

// An NPC describing themselves is only worth the prompt space if what they are wearing
// actually arrives, so this walks the real path — store, service, prompt — the way
// TestGearReachesTheDiceWithoutBeingWrittenDown does for the dice.
//
// The two halves are independent and each has its own failure. Name is what ProseFormatNPC and
// personReminder are built from, and without it both fall back to the nameless directive and
// this whole change is silently inert. Gear is the outfit, and its states are the reason it
// exists: a suppressed grant simply DISAPPEARS from the tag list rather than showing up as a
// negative, so a character told nothing about it goes on wearing armour that stopped counting.
func TestAnNPCIsToldWhoTheyAreAndWhatTheyAreWearing(t *testing.T) {
	play, st, ctx := newSessionService(t)
	items := NewItemService(st)

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	npc, err := st.CreateNPC(ctx, c.ID, "Torvin", "A greying smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}

	mail, err := items.Save(ctx, ItemInput{
		CampaignID: c.ID, OwnerID: npc.ID, Name: "a mail shirt", Kind: store.ItemGear,
		Qty: 1, Equipped: true, GrantsSlug: "armoured", NeedsEquipped: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := items.SetState(ctx, c.ID, mail.ID, "broken", true); err != nil {
		t.Fatal(err)
	}

	tc, err := play.buildInput(ctx, c.ID, "Torvin, are you fit to fight?")
	if err != nil {
		t.Fatal(err)
	}
	npcIn, err := play.npcInput(ctx, c.ID, tc.Campaign, tc.PC, npc, tc.In, "Torvin, are you fit to fight?")
	if err != nil {
		t.Fatal(err)
	}

	if npcIn.Name != "Torvin" {
		t.Fatalf("the NPC was not named, so the third-person directive has nobody to be "+
			"about and falls back to the shared one: Name = %q", npcIn.Name)
	}
	if !strings.Contains(npcIn.Gear, "a mail shirt") {
		t.Errorf("Torvin was not told what he is wearing:\n%s", npcIn.Gear)
	}
	if !strings.Contains(npcIn.Gear, "broken") {
		t.Errorf("Torvin was not told the mail is broken, which is the one thing he cannot "+
			"read off his own tag list:\n%s", npcIn.Gear)
	}

	// The state suppresses the grant, so `armoured` is gone from his tags — which is exactly
	// why the block above has to carry it. Pinned here because the two facts only make sense
	// together: something absent from one list is present in the other.
	tags, err := st.EffectiveTags(ctx, c.ID, npc.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range tags {
		if tag.Slug == "armoured" {
			t.Error("broken mail is still granting armoured; the gear block is then redundant " +
				"and this test is not testing what it says it is")
		}
	}
}

// The player's gear and an NPC's are two reads against two owners, and mixing them up would
// hand a character somebody else's coat to describe.
func TestAnNPCIsNotToldWhatThePlayerIsCarrying(t *testing.T) {
	play, st, ctx := newSessionService(t)
	items := NewItemService(st)

	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kess"})
	if err != nil {
		t.Fatal(err)
	}
	npc, err := st.CreateNPC(ctx, c.ID, "Torvin", "A greying smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := items.Save(ctx, ItemInput{
		CampaignID: c.ID, OwnerID: pc.ID, Name: "a rain-dark travelling cloak",
		Kind: store.ItemGear, Qty: 1, Equipped: true,
	}); err != nil {
		t.Fatal(err)
	}

	tc, err := play.buildInput(ctx, c.ID, "Well?")
	if err != nil {
		t.Fatal(err)
	}
	npcIn, err := play.npcInput(ctx, c.ID, tc.Campaign, tc.PC, npc, tc.In, "Well?")
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(npcIn.Gear, "travelling cloak") {
		t.Errorf("Torvin was handed the player's cloak as his own:\n%s", npcIn.Gear)
	}
	// The Narrator still gets it, so this is a boundary rather than a dropped read.
	if !strings.Contains(tc.In.Gear, "travelling cloak") {
		t.Errorf("the Narrator lost the player's cloak:\n%s", tc.In.Gear)
	}
}
