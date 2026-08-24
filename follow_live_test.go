package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/store"
)

// The rail following the prose, end to end. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveSceneFollows -v
//
// internal/agents measures whether the wayfinder can READ a beat. This measures the other
// half, which is the half that has been broken before in this app: whether the answer reaches
// the database. The scan, the handles, the resolution back to a store id and the write are
// four steps between a correct reading and a rail that still says the taproom.
//
// Written as a travel instruction rather than a fixed beat, because the beat has to come from
// the Narrator for this to prove anything — a hand-written paragraph would test the agent
// again and the turn loop not at all.
func TestLiveSceneFollowsTheNarrationIntoANewPlace(t *testing.T) {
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

	crow, err := st.CreatePlace(ctx, c.ID, store.NewPlace{
		Name: "The Drowned Crow", Description: "A low tavern, all smoke and wet wool.",
	})
	if err != nil {
		t.Fatal(err)
	}
	cellar, err := st.CreatePlace(ctx, c.ID, store.NewPlace{
		Name: "Salt Cellar", Description: "Brine-cold storage under the tavern, reached by a stair.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetPlaceLink(ctx, crow.ID, cellar.ID, "Down the stair behind the bar."); err != nil {
		t.Fatal(err)
	}

	scene, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetScenePlace(ctx, c.ID, scene.ID, crow.ID); err != nil {
		t.Fatal(err)
	}

	// A beat with nothing in it about the cellar must leave the scene exactly where it was —
	// and must not have cost a call at all, which is what the Go scan is for.
	if _, err := session.Submit(ctx, c.ID, "I look around the room and finish my drink.", ""); err != nil {
		t.Fatalf("first turn: %v", err)
	}
	if here, _, _ := st.ScenePlace(ctx, c.ID, scene.ID); here.ID != crow.ID {
		t.Fatalf("an ordinary beat moved the scene to %q", here.Name)
	}

	// Up to three turns of going down, because ONE beat need not finish the journey and that
	// is not a defect: a real run came back with the lamp on the stairwell and the noise still
	// below, which is a Narrator writing tension and a wayfinder correctly answering "not
	// there yet". What must not happen is a player who keeps walking and a rail that never
	// follows.
	inputs := []string{
		"I take a lamp and go down the stair into the salt cellar.",
		"I keep going down until I am standing in the cellar itself.",
		"I walk into the middle of the cellar floor and look around.",
	}
	for i, input := range inputs {
		turn, err := session.Submit(ctx, c.ID, input, "")
		if err != nil {
			t.Fatalf("turn %d: %v", i+2, err)
		}
		t.Logf("beat %d: %s", i+1, turn.Content)

		here, _, err := st.ScenePlace(ctx, c.ID, scene.ID)
		if err != nil {
			t.Fatal(err)
		}
		if here.ID == cellar.ID {
			t.Logf("the scene followed the prose after %d beat(s)", i+1)
			return
		}
		t.Logf("  still in %q", here.Name)
	}
	t.Error("three beats of walking down a stair and the rail never left the taproom")
}
