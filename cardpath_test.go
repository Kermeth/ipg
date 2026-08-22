package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/store"
)

// The card is only worth storing if it reaches the model. This walks the real path — store,
// service, prompt — for both audiences, and pins what each is and is not given.
func TestCardReachesBothPrompts(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Trancos",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}
	npc, err := st.CreateNPC(ctx, c.ID, "Torvin", "A greying smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}

	playerCard := store.Card{
		Appearance: "A weathered ranger, grey at the temples.",
		Manner:     "Watches the door, never the room.",
		Background: "Stripped of his name after the siege at Vaen.",
		Beliefs:    "A debt sworn is a debt owed.",
		Fears:      "That the charge against him was true.",
		Secrets:    "He let the gate fall on purpose.",
		Speech:     `"I have nothing left to lose, and neither do you."`,
	}
	if err := st.SetCard(ctx, pc.ID, playerCard); err != nil {
		t.Fatal(err)
	}
	if err := st.SetNPCState(ctx, store.NPCState{
		EntityID: pc.ID, LongTermGoal: "Clear his name", GoalStatus: store.GoalActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetCard(ctx, npc.ID, store.Card{
		Manner:  "Keeps working while you talk.",
		Beliefs: "A debt is a debt. Steel does not lie.",
		Secrets: "He forged the blade that killed the old duke.",
	}); err != nil {
		t.Fatal(err)
	}

	session := NewSessionService(st, NewSettingsService(st), newModelQueues())

	// --- the Narrator's view of the player ---
	tc, err := session.buildInput(ctx, c.ID, "I push through the crowd.")
	if err != nil {
		t.Fatal(err)
	}
	in, campaign, loadedPC := tc.In, tc.Campaign, tc.PC
	for _, want := range []string{
		"A weathered ranger", "Watches the door", "siege at Vaen",
		"A debt sworn", "the charge against him",
	} {
		if !strings.Contains(in.CardBlock, want) {
			t.Errorf("the Narrator was not given %q:\n%s", want, in.CardBlock)
		}
	}
	if in.LongTermGoal != "Clear his name" {
		t.Errorf("LongTermGoal = %q", in.LongTermGoal)
	}
	// The two things it must never have. A secret in the Narrator's window reaches its prose
	// within a few turns, and speech samples are the tool for breaking "never speak for the
	// player" — the most repeated instruction in that prompt.
	if strings.Contains(in.CardBlock, "let the gate fall") {
		t.Error("the Narrator was given the player's secret")
	}
	if strings.Contains(in.CardBlock, "nothing left to lose") {
		t.Error("the Narrator was given the player's speech samples")
	}

	// --- the NPC's view of themselves ---
	npcIn, err := session.npcInput(ctx, c.ID, campaign, loadedPC, npc, in, "Will you make me a blade?")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Keeps working while you talk", "A debt is a debt", "killed the old duke"} {
		if !strings.Contains(npcIn.Digest, want) {
			t.Errorf("Torvin was not given %q:\n%s", want, npcIn.Digest)
		}
	}
	// An NPC keeping their own secret is the feature; the player's is none of their business.
	if strings.Contains(npcIn.Digest, "let the gate fall") {
		t.Error("an NPC was handed the player's secret")
	}
}
