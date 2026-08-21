package main

import (
	"context"
	"path/filepath"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

// Accepting is the only way a reading reaches a character, and it re-validates everything
// rather than trusting the panel it came from. The frontend is ours, but so is every agent,
// and agent output is parsed as untrusted text every time.
func TestAcceptWritesOnlyWhatSurvivesValidation(t *testing.T) {
	s, st, ctx := newCharacterService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	npc, err := st.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}

	got, err := s.Accept(ctx, AcceptInput{
		CampaignID: c.ID, CharacterID: npc.ID,
		Traits: []TraitProposal{
			{Slug: "hardy", Polarity: 1},
			{Slug: "forge-born", Polarity: 1},
		},
		SetLongTerm: true, LongTermGoal: "Reclaim the Hollow Forge",
		SetShortTerm: true, ShortTermGoal: "Find leverage over the guild",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tags) != 2 {
		t.Fatalf("tags = %+v", got.Tags)
	}
	if got.State.LongTermGoal != "Reclaim the Hollow Forge" ||
		got.State.ShortTermGoal != "Find leverage over the guild" {
		t.Errorf("goals = %+v", got.State)
	}

	// A condition that reached a checkbox is still a condition.
	if _, err := s.Accept(ctx, AcceptInput{
		CampaignID: c.ID, CharacterID: npc.ID,
		Traits: []TraitProposal{{Slug: "wounded", Polarity: -1}},
	}); apperr.CodeOf(err) != apperr.CodeNotATrait {
		t.Errorf("accepting a condition = %v, want ERR_NOT_A_TRAIT", err)
	}

	// The Set flags are what distinguish "leave this alone" from "set it to nothing".
	after, err := s.Accept(ctx, AcceptInput{CampaignID: c.ID, CharacterID: npc.ID})
	if err != nil {
		t.Fatal(err)
	}
	if after.State.LongTermGoal != "Reclaim the Hollow Forge" {
		t.Errorf("an accept with no flags cleared the goal: %+v", after.State)
	}
	cleared, err := s.Accept(ctx, AcceptInput{
		CampaignID: c.ID, CharacterID: npc.ID, SetLongTerm: true, LongTermGoal: "",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cleared.State.LongTermGoal != "" {
		t.Errorf("an explicit clear did not take: %+v", cleared.State)
	}
}

// The player has a long-term drive and nothing else. A short-term goal for them would be
// state nothing reads, since the world tick only ever targets NPCs.
func TestThePlayerGetsADriveAndNoShortTermGoal(t *testing.T) {
	s, st, ctx := newCharacterService(t)
	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}

	got, err := s.Accept(ctx, AcceptInput{
		CampaignID: c.ID, CharacterID: pc.ID,
		SetLongTerm: true, LongTermGoal: "Clear his name",
		SetShortTerm: true, ShortTermGoal: "Reach the capital before the thaw",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.State.LongTermGoal != "Clear his name" {
		t.Errorf("the player's drive was not stored: %+v", got.State)
	}
	if got.State.ShortTermGoal != "" {
		t.Errorf("the player was given a short-term goal: %q", got.State.ShortTermGoal)
	}

	// And it is editable by hand, so inference is a convenience rather than the only way in.
	if err := s.SetLongTermGoal(ctx, c.ID, pc.ID, "  Burn the ledger  "); err != nil {
		t.Fatal(err)
	}
	state, err := s.Goal(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if state.LongTermGoal != "Burn the ledger" {
		t.Errorf("goal = %q", state.LongTermGoal)
	}
}

// The player now has an npc_state row, which is a shape the world tick has never had to
// exclude by anything but the kind filter on NPCs(). Pinned so a future refactor to "every
// entity with goals" cannot start advancing the player's life off-screen.
func TestWorldTickNeverTargetsThePlayer(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	npc, err := st.CreateNPC(ctx, c.ID, "Torvin", "A smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}
	// Both have goals, and the player's are the more tempting to advance.
	for _, s := range []store.NPCState{
		{EntityID: pc.ID, LongTermGoal: "Clear his name", GoalStatus: store.GoalActive},
		{EntityID: npc.ID, LongTermGoal: "Reclaim the forge", ShortTermGoal: "Find leverage", GoalStatus: store.GoalActive},
	} {
		if err := st.SetNPCState(ctx, s); err != nil {
			t.Fatal(err)
		}
	}

	session := NewSessionService(st, NewSettingsService(st), newModelQueues())
	targets, names, err := session.tickTargets(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		if target.id == pc.ID {
			t.Fatal("the world tick would advance the player's own goals off-screen")
		}
	}
	if len(targets) != 1 || targets[0].name != "Torvin" {
		t.Errorf("targets = %+v", targets)
	}
	for _, n := range names {
		if n == "Trancos" {
			t.Error("the player is listed among the world's movers")
		}
	}
}
