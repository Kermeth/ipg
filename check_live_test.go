package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/store"
)

// The headline mechanic, end to end. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveWound -v
//
// Wound a bandit and the next attack against it really is easier. Every part of that was
// covered by a unit test and the whole of it was still broken: the skill check built its list
// of possible targets from tag OWNERS, so an enemy with no tags yet was never offered as a
// target, and an op owned by "target" is dropped when there is no target. An unmarked enemy
// could never take its first wound, which meant no enemy ever took one at all.
func TestLiveWoundLandsAndThenHelps(t *testing.T) {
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
	session := NewSessionService(st, settings, newModelQueues())

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Trancos",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}
	bandit, err := st.CreateNPC(ctx, c.ID, "Bandit", "A scarred road-thief.", "Snarling.")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := session.Submit(ctx, c.ID, "I swing my sword at the bandit's shoulder.", ""); err != nil {
		t.Fatalf("first attack: %v", err)
	}

	tags, err := st.ActiveTags(ctx, c.ID, bandit.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) == 0 {
		t.Fatal("the bandit came through an attack completely unmarked: the check found no target")
	}
	t.Logf("after one attack the bandit carries %v", tags)

	// The second attack must SEE those tags. A target's tags are read from the actor's point
	// of view, so the bandit's wounded(-1) is worth +1 to whoever is swinging at it.
	if _, err := session.Submit(ctx, c.ID, "I strike at the bandit again.", ""); err != nil {
		t.Fatalf("second attack: %v", err)
	}

	turns, err := st.RecentTurns(ctx, c.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	second := turns[len(turns)-1].Outcome
	t.Logf("second attack: %s", second)
	if second == "" {
		t.Fatal("the second attack threw no dice at all")
	}

	// Any of the bandit's conditions appearing in the arithmetic proves the target was
	// resolved and its tags were read. Which one the referee picks is the model's call.
	found := false
	for _, tag := range tags {
		if strings.Contains(second, tag.Slug) {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("none of the bandit's tags %v reached the second roll: %q", tags, second)
	}
}

// A character the story invented, wounded and then forgotten. Skipped unless IPG_KOBOLD_URL
// is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveWalkOn -v
//
// The campaign starts with an empty cast, exactly as it does when the Narrator has just
// described a bandit stepping out of the trees: there is no bandit in the world, only in the
// prose. Attacking one has to bring them into being, or the blow lands on nobody.
func TestLiveWalkOnIsInventedWoundedAndForgotten(t *testing.T) {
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
	session := NewSessionService(st, settings, newModelQueues())

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Trancos",
		Brief: "A kingdom rots from its capital outward. Bandits hold the forest road.",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Nobody exists but the player.
	npcs, err := st.NPCs(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(npcs) != 0 {
		t.Fatalf("the cast should start empty, got %+v", npcs)
	}

	if _, err := session.Submit(ctx, c.ID, "I swing my sword at the bandit blocking the road.", ""); err != nil {
		t.Fatalf("Submit: %v", err)
	}

	npcs, err = st.NPCs(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(npcs) == 0 {
		t.Fatal("attacking a character who existed only in prose created nobody: the blow landed on no one")
	}
	invented := npcs[0]
	if !invented.Ephemeral {
		t.Errorf("%q was created but not marked as a walk-on", invented.Name)
	}
	tags, err := st.ActiveTags(ctx, c.ID, invented.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("the story invented %q, now carrying %v", invented.Name, tags)

	// Nothing was ever recorded about them, so ending the scene should let them go.
	forgotten, err := st.ForgetWalkOns(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("forgotten at scene end: %v", forgotten)
	if len(forgotten) != 1 || forgotten[0] != invented.Name {
		t.Errorf("forgot %v, want just %q", forgotten, invented.Name)
	}

	left, err := st.NPCs(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("%d walk-ons lingered in the cast", len(left))
	}
}

// Speaking to someone the cast has never held. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveSpeakTo -v
//
// The other half of the same gap: the router used to fall back to narration whenever the
// player addressed anyone outside the cast, so a character the story had just introduced
// could be talked at but never talked to.
func TestLiveSpeakingToSomeoneInventsThem(t *testing.T) {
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
	session := NewSessionService(st, settings, newModelQueues())

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Trancos",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Addressing by name works even with an empty cast: the player is pointing at someone
	// the prose has established, and that instruction is honoured rather than classified.
	reply, err := session.Submit(ctx, c.ID, "Who sent you?", "the innkeeper")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if reply.Role != store.RoleNPC {
		t.Fatalf("answered by %q, want an npc turn", reply.Role)
	}
	t.Logf("%s: %s", reply.Speaker, truncateForLog(reply.Content))

	npcs, err := st.NPCs(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(npcs) != 1 || !npcs[0].Ephemeral {
		t.Fatalf("cast after speaking to a stranger: %+v", npcs)
	}
	// The article comes off, so "the innkeeper" and "Innkeeper" are one person and not two.
	if npcs[0].Name != "Innkeeper" {
		t.Errorf("invented %q, want %q", npcs[0].Name, "Innkeeper")
	}

	// Speaking to them again must reach the SAME character, not create a second one.
	if _, err := session.Submit(ctx, c.ID, "And where did they go?", "Innkeeper"); err != nil {
		t.Fatalf("second line: %v", err)
	}
	npcs, err = st.NPCs(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(npcs) != 1 {
		t.Errorf("the cast grew to %d: the same person was invented twice", len(npcs))
	}
}
