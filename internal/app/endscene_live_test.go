package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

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
	session := NewSessionService(st, settings, NewModelQueues())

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
		if _, err := st.AppendTurn(ctx, store.TurnDraft{CampaignID: c.ID, SceneID: scene.ID, Role: turn.role, Speaker: turn.speaker, Content: turn.content}); err != nil {
			t.Fatal(err)
		}
	}

	// Timed, because the pass grew: the chronicler now proposes places, items and quest
	// movement in the same call, and that was appended to a grammar already running without
	// anybody putting a clock on the result. TestLiveChroniclerArrayCost isolates what the
	// arrays cost the chronicler alone; this is the whole scene close the player waits on —
	// chronicle, plot check, then the Narrator's opening beat for the next scene. The design
	// note has it at about fifteen seconds for an eight-turn scene, which is this fixture.
	start := time.Now()
	report, err := session.EndScene(ctx, c.ID)
	took := time.Since(start)
	if err != nil {
		t.Fatalf("EndScene returned an error: %v", err)
	}
	t.Logf("SCENE CLOSE took %v for an eight-turn scene", took.Round(time.Millisecond))
	// Not a target, a ceiling. Every stage here is best-effort and a scene must always be
	// closable, so the failure this guards against is the pass quietly doubling and the button
	// looking broken again — which is how this test came to exist in the first place.
	//
	// Raised 45s → 75s in the same commit that added the PLANNER to this close, and raised
	// deliberately rather than left to flake. The close was ~18-22s with four generations in
	// it — chronicle, plot check, sometimes a fold, sometimes a tick — and the planner is a
	// fifth at roughly the objectives pass's cost. A ceiling that fires on the loaded closes
	// but not the light ones is worse than a wrong one: it reports a real regression and a
	// busy close identically, and the next person to see it red learns to ignore it.
	if took > 75*time.Second {
		t.Errorf("closing a scene took %v, which is long enough to read as nothing happening", took)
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
	next, _ := st.CurrentScene(ctx, c.ID)
	if next.ID == scene.ID {
		t.Fatal("the scene did not close")
	}

	// And the next one is open with a beat of narration in it. Ending a scene that leaves the
	// same eight turns on screen is a button that visibly does nothing, which is how this was
	// reported the second time.
	if report.OpenErrorCode != "" {
		t.Fatalf("the next scene was not opened: %s", report.OpenErrorCode)
	}
	if got := len(report.View.Turns); got != 1 {
		t.Fatalf("the new scene holds %d turns, want just the opening", got)
	}
	opening := report.View.Turns[0]
	if opening.Role != store.RoleNarrator || opening.SceneID != next.ID {
		t.Errorf("opening turn = %+v", opening)
	}
	t.Logf("opening: %s", opening.Content)

	// The journal reads the campaign back: the closed scene named and written down, the new
	// one marked as the one being played.
	journal, err := session.Journal(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(journal) != 2 {
		t.Fatalf("journal has %d scenes, want 2", len(journal))
	}
	if !journal[0].Current || journal[1].Current {
		t.Errorf("journal marked the wrong scene as current: %+v", journal)
	}
	closed := journal[1]
	if closed.Scene.Title == "" {
		t.Error("the closed scene has no title, so the journal has nothing to call it")
	}
	if closed.Scene.Summary == "" {
		t.Error("the closed scene has no summary on its row")
	}
	if closed.Turns != 8 {
		t.Errorf("closed scene turns = %d, want 8", closed.Turns)
	}
	t.Logf("journal: %q (%d turns, %d facts) — %s",
		closed.Scene.Title, closed.Turns, len(closed.Facts), closed.Scene.Summary)
}
