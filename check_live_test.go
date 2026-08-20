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
	session := NewSessionService(st, settings)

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
