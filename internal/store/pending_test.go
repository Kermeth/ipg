package store

import (
	"context"
	"testing"
)

// seedScene puts a campaign and a scene in place, which is the minimum a pending check needs:
// both columns are foreign keys, and the ON DELETE CASCADE on each is what stops a withdrawn
// campaign or a closed scene leaving a question nobody can answer.
func seedScene(t *testing.T, s *Store) (string, string) {
	t.Helper()
	ctx := context.Background()
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO campaigns (id, name, seed, created_at) VALUES ('c1','Test',1,0)`); err != nil {
		t.Fatalf("seed campaign: %v", err)
	}
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO scenes (id, campaign_id, started_turn) VALUES ('s1','c1',0)`); err != nil {
		t.Fatalf("seed scene: %v", err)
	}
	return "c1", "s1"
}

func TestPendingCheckRoundTrips(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	campaignID, sceneID := seedScene(t, s)

	if _, ok, err := s.PendingCheck(ctx, campaignID); err != nil || ok {
		t.Fatalf("a fresh campaign has nothing pending: ok=%v err=%v", ok, err)
	}

	want := NewPendingCheck{
		SceneID: sceneID, AtTurn: 7, Input: "I slip past the guard",
		PlanJSON: `{"kind":"sneak"}`, PreviewJSON: `{"net":1}`,
	}
	written, err := s.SetPendingCheck(ctx, campaignID, want)
	if err != nil {
		t.Fatalf("SetPendingCheck: %v", err)
	}

	got, ok, err := s.PendingCheck(ctx, campaignID)
	if err != nil || !ok {
		t.Fatalf("reading it back: ok=%v err=%v", ok, err)
	}
	if got.ID != written.ID || got.SceneID != sceneID || got.AtTurn != 7 ||
		got.Input != want.Input || got.PlanJSON != want.PlanJSON || got.PreviewJSON != want.PreviewJSON {
		t.Fatalf("round trip lost something: %+v", got)
	}

	if err := s.ClearPendingCheck(ctx, campaignID); err != nil {
		t.Fatalf("ClearPendingCheck: %v", err)
	}
	if _, ok, _ := s.PendingCheck(ctx, campaignID); ok {
		t.Fatal("still pending after being cleared")
	}
}

// The state the whole feature rests on is "this campaign is waiting for exactly ONE answer",
// and it is enforced by the schema rather than by a check in the service.
func TestOnlyOneCheckPendsPerCampaign(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	campaignID, sceneID := seedScene(t, s)

	if _, err := s.SetPendingCheck(ctx, campaignID,
		NewPendingCheck{SceneID: sceneID, AtTurn: 1, Input: "first"}); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := s.SetPendingCheck(ctx, campaignID,
		NewPendingCheck{SceneID: sceneID, AtTurn: 2, Input: "second"}); err != nil {
		t.Fatalf("second should replace, not fail: %v", err)
	}

	var n int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT count(*) FROM pending_checks WHERE campaign_id = ?`, campaignID).Scan(&n); err != nil {
		t.Fatalf("counting: %v", err)
	}
	if n != 1 {
		t.Fatalf("%d pending checks, want 1", n)
	}
	got, _, _ := s.PendingCheck(ctx, campaignID)
	if got.Input != "second" || got.AtTurn != 2 {
		t.Fatalf("the newest question should be the live one, got %+v", got)
	}
}

// Clearing something that was never there is the withdraw path and a double click at once.
func TestClearingNothingIsNotAnError(t *testing.T) {
	s := openTest(t)
	campaignID, _ := seedScene(t, s)
	if err := s.ClearPendingCheck(context.Background(), campaignID); err != nil {
		t.Fatalf("clearing nothing: %v", err)
	}
}

// at_turn is written down precisely so that what the player does while deciding cannot move
// the dice they were shown the odds for. Appending turns is the thing that moves the live
// counter, so this is the assertion that matters.
func TestPendingAtTurnSurvivesTheCounterMoving(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	campaignID, sceneID := seedScene(t, s)

	before, err := s.Campaign(ctx, campaignID)
	if err != nil {
		t.Fatalf("Campaign: %v", err)
	}
	if _, err := s.SetPendingCheck(ctx, campaignID,
		NewPendingCheck{SceneID: sceneID, AtTurn: before.TurnCounter}); err != nil {
		t.Fatalf("SetPendingCheck: %v", err)
	}

	// Whatever the player does while the question is on screen. Travel appends one of these.
	for i := 0; i < 3; i++ {
		if _, err := s.AppendTurn(ctx, TurnDraft{
			CampaignID: campaignID, SceneID: sceneID, Role: RoleSystem, Content: "meanwhile",
		}); err != nil {
			t.Fatalf("AppendTurn: %v", err)
		}
	}

	after, err := s.Campaign(ctx, campaignID)
	if err != nil {
		t.Fatalf("Campaign: %v", err)
	}
	if after.TurnCounter == before.TurnCounter {
		t.Fatal("the counter did not move, so this test proves nothing")
	}
	got, ok, _ := s.PendingCheck(ctx, campaignID)
	if !ok || got.AtTurn != before.TurnCounter {
		t.Fatalf("at_turn moved with the counter: %d, want %d", got.AtTurn, before.TurnCounter)
	}
}

// A campaign going away must take its unanswered question with it.
func TestPendingCheckCascadesWithTheCampaign(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	campaignID, sceneID := seedScene(t, s)
	if _, err := s.SetPendingCheck(ctx, campaignID,
		NewPendingCheck{SceneID: sceneID, AtTurn: 1}); err != nil {
		t.Fatalf("SetPendingCheck: %v", err)
	}
	if err := s.DeleteCampaign(ctx, campaignID); err != nil {
		t.Fatalf("DeleteCampaign: %v", err)
	}
	var n int
	if err := s.DB().QueryRowContext(ctx, `SELECT count(*) FROM pending_checks`).Scan(&n); err != nil {
		t.Fatalf("counting: %v", err)
	}
	if n != 0 {
		t.Fatalf("%d orphaned pending checks", n)
	}
}
