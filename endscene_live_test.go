package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/store"
)

// End-to-end scene close against a live model. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveEndScene -v
//
// This exists because the bug it covers was invisible from the inside: the chronicle error
// was discarded, only successful passes were logged, and the UI reported nothing either way,
// so a failing scene close looked exactly like a working one.
func TestLiveEndSceneRecordsAndReports(t *testing.T) {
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

	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Trancos",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}
	torvin, err := st.CreateNPC(ctx, c.ID, "Torvin", "A greying smith.", "Blunt.")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetNPCState(ctx, store.NPCState{
		EntityID: torvin.ID, LongTermGoal: "Reclaim his family's forge",
		ShortTermGoal: "Collect some gold", GoalStatus: store.GoalActive,
	}); err != nil {
		t.Fatal(err)
	}

	scene, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The transcript that produced the report of "nothing happens".
	for _, turn := range []struct{ role, speaker, content string }{
		{store.RolePlayer, "", "*Trancos cast a fireball at the upcoming bandit*"},
		{store.RoleNarrator, "", "A sudden surge of unstable magic erupts from your fingertips, scorching the bandit."},
		{store.RolePlayer, "", "*Trancos hits the bandit with his sword*"},
		{store.RoleNarrator, "", "The heavy blade bites deep into the bandit's shoulder."},
		{store.RolePlayer, "", "*I come back to the Town and ask at the forge for some help*"},
		{store.RoleNPC, "Torvin", "Bandits? This town has had them for years. Empty pockets don't pay for steel."},
		{store.RolePlayer, "", `"Shit... I have no money on me right now... would you help anyway?"`},
		{store.RoleNPC, "Torvin", "Empty pockets don't pay for steel. Come back when they aren't."},
	} {
		if _, err := st.AppendTurn(ctx, c.ID, scene.ID, turn.role, turn.speaker, turn.content, "", 0); err != nil {
			t.Fatal(err)
		}
	}

	report, err := session.EndScene(ctx, c.ID)
	if err != nil {
		t.Fatalf("EndScene returned an error: %v", err)
	}

	t.Logf("errorCode=%q recorded=%d", report.ErrorCode, len(report.Recorded))
	for _, line := range report.Recorded {
		t.Logf("  %s", line)
	}

	// The report must say something either way; silence is what made this look broken.
	if report.ErrorCode == "" && len(report.Recorded) == 0 {
		t.Error("scene closed with neither a record nor an error — the player learns nothing")
	}
	if report.ErrorCode != "" {
		t.Fatalf("chronicle failed: %s", report.ErrorCode)
	}

	// Whatever happened must be in the audit trail, which is the point of having one.
	var logged int
	if err := st.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM chronicle_log WHERE campaign_id = ?`, c.ID).Scan(&logged); err != nil {
		t.Fatal(err)
	}
	if logged != 1 {
		t.Errorf("chronicle_log has %d rows, want 1", logged)
	}

	// And the scene is genuinely remembered.
	summaries, _ := st.Summaries(ctx, c.ID, store.LevelScene, 10)
	if len(summaries) == 0 {
		t.Error("no scene summary written")
	} else {
		t.Logf("summary: %s", summaries[0].Text)
	}
	facts, _ := st.FactsKnownBy(ctx, c.ID, pc.ID, "", 10)
	t.Logf("%d facts the player witnessed", len(facts))

	// The scene is closed regardless.
	if s, _ := st.CurrentScene(ctx, c.ID); s.ID == scene.ID {
		t.Error("the scene did not close")
	}
}
