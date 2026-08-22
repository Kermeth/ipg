package store

import (
	"context"
	"testing"
)

// A scene is the unit the player reads. Ending one must actually clear what the transcript
// shows, or "end scene" is a button that changes nothing visible — which is exactly how it
// was reported.
func TestSceneTurnsStopAtTheSceneBoundary(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	first, err := s.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"I enter the tavern.", "The room falls quiet."} {
		if _, err := s.AppendTurn(ctx, TurnDraft{CampaignID: c.ID, SceneID: first.ID, Role: RoleNarrator, Content: line}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.EndScene(ctx, c.ID); err != nil {
		t.Fatal(err)
	}

	second, err := s.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID == first.ID {
		t.Fatal("asking for the current scene after ending one returned the closed scene")
	}
	if _, err := s.AppendTurn(ctx, TurnDraft{CampaignID: c.ID, SceneID: second.ID, Role: RoleNarrator, Content: "Morning, and the road."}); err != nil {
		t.Fatal(err)
	}

	turns, err := s.SceneTurns(ctx, c.ID, second.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 1 || turns[0].Content != "Morning, and the road." {
		t.Fatalf("new scene carried %d turns: %+v", len(turns), turns)
	}

	// The campaign-wide read still sees everything: it is what a retry uses to find the reply
	// it is about to rewrite, and that must not stop at a boundary.
	all, err := s.RecentTurns(ctx, c.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("campaign-wide turns = %d, want 3", len(all))
	}
}

func TestSceneRecordAndJournalOrdering(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	c, _ := newCampaign(t, s)

	first, _ := s.CurrentScene(ctx, c.ID)
	if _, err := s.AppendTurn(ctx, TurnDraft{CampaignID: c.ID, SceneID: first.ID, Role: RoleNarrator, Content: "The tavern."}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSceneRecord(ctx, first.ID, "The Hollow Crown", "Trancos cornered the man."); err != nil {
		t.Fatal(err)
	}
	if err := s.EndScene(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	second, _ := s.CurrentScene(ctx, c.ID)

	scenes, err := s.Scenes(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(scenes) != 2 {
		t.Fatalf("scenes = %d, want 2", len(scenes))
	}
	// Newest first: the journal reads backwards from where the player is.
	if scenes[0].ID != second.ID {
		t.Errorf("journal did not lead with the current scene")
	}
	if scenes[1].Title != "The Hollow Crown" || scenes[1].Summary != "Trancos cornered the man." {
		t.Errorf("scene record = %+v", scenes[1])
	}

	// An empty title must not blank a title an earlier pass wrote.
	if err := s.SetSceneRecord(ctx, first.ID, "", "A second, better account."); err != nil {
		t.Fatal(err)
	}
	scenes, _ = s.Scenes(ctx, c.ID)
	if scenes[1].Title != "The Hollow Crown" {
		t.Errorf("empty title overwrote %q", scenes[1].Title)
	}
	if scenes[1].Summary != "A second, better account." {
		t.Errorf("summary = %q", scenes[1].Summary)
	}

	counts, err := s.TurnsPerScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if counts[first.ID] != 1 || counts[second.ID] != 0 {
		t.Errorf("turn counts = %+v", counts)
	}
}
