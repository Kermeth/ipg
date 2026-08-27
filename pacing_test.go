package main

import (
	"testing"

	"ipg/internal/agents"
	"ipg/internal/rules"
	"ipg/internal/store"
)

// The pacing rule reads the transcript, so it can only be tested where the transcript is: the
// store writes the rows, agents.AllowedMoves reads them, and for one milestone the two agreed
// on a format that made the rule do nothing at all.
//
// PatienceLimit exists so that a scene where nobody rolls can still go wrong. It never fired.
// Submit appends the player's line BEFORE the Director runs, RecentMoves returned that row as
// an empty string, and runOf stops at the first slug it does not recognise — so every run was
// length zero on every turn in every campaign. Neither half is visibly wrong on its own, which
// is why both packages' own tests passed: the store's asserted the blanks came back, and the
// agent's fed it a hand-built list that had none.
//
// The symptom was a world that could foreshadow and never land anything. Measured on a real
// campaign: 32 turns, seven moves, every one of them soft.
func TestThreeSoftBeatsLightTheFuseThroughTheRealTranscript(t *testing.T) {
	_, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}
	scene, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}

	// A talking scene: three soft beats, each answered, and a player line last — which is
	// exactly where Submit leaves the transcript when it calls the Director.
	for _, spec := range []struct{ role, move string }{
		{store.RolePlayer, ""},
		{store.RoleNarrator, "reveal-an-unwelcome-truth"},
		{store.RoleNPC, ""},
		{store.RolePlayer, ""},
		{store.RoleNarrator, "show-a-sign-of-an-approaching-threat"},
		{store.RoleNPC, ""},
		{store.RolePlayer, ""},
		{store.RoleNarrator, "a-quiet-moment"},
		{store.RoleNPC, ""},
		{store.RolePlayer, ""},
	} {
		if _, err := st.AppendTurn(ctx, store.TurnDraft{
			CampaignID: c.ID, SceneID: scene.ID,
			Role: spec.role, Content: "Something is said.", Move: spec.move,
		}); err != nil {
			t.Fatal(err)
		}
	}

	recent, err := st.RecentMoves(ctx, c.ID, scene.ID, RecentBeats)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 3 {
		t.Fatalf("the pacing rule saw %v, not the three beats in the scene", recent)
	}

	// No dice: the band every turn of that scene resolved to, and the only band patience can
	// unlock anything on.
	//
	// A move carrying a condition is the sharpest evidence available from outside the agents
	// package, and it needs no exported view of hardness: the catalog panics at load unless a
	// move with a condition is hard, and both such entries are miss/partial-only. So one
	// appearing on a bandless turn can have arrived by no route but the fuse.
	allowed := agents.AllowedMoves(agents.BandKey(rules.Miss, false), recent, agents.PaceEven)
	costly := 0
	for _, slug := range allowed {
		if agents.MoveCondition(slug) != "" {
			costly++
		}
	}
	if costly == 0 {
		t.Errorf("three soft beats bought no pressure: %v — the world can still only foreshadow", allowed)
	}
}

// And the window is counted in beats, not turns — six turns of a talking scene holds one beat,
// which cannot show a run of anything to any rule that reads it.
func TestTheWindowSpansTheConversationBetweenBeats(t *testing.T) {
	_, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}
	scene, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.AppendTurn(ctx, store.TurnDraft{
		CampaignID: c.ID, SceneID: scene.ID,
		Role: store.RoleNarrator, Content: "The roof groans.", Move: "inflict-a-cost",
	}); err != nil {
		t.Fatal(err)
	}
	// Twenty turns of conversation. The beat is still the last thing the world did.
	for i := 0; i < 20; i++ {
		role := store.RolePlayer
		if i%2 == 1 {
			role = store.RoleNPC
		}
		if _, err := st.AppendTurn(ctx, store.TurnDraft{
			CampaignID: c.ID, SceneID: scene.ID, Role: role, Content: "Talk.",
		}); err != nil {
			t.Fatal(err)
		}
	}

	recent, err := st.RecentMoves(ctx, c.ID, scene.ID, RecentBeats)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 1 || recent[0] != "inflict-a-cost" {
		t.Errorf("a beat twenty turns of talk back came back as %v", recent)
	}
}

// And a curtain is not a press: the fuse has to survive a scene ending.
//
// The second half of the same defect. store.RecentMoves is scene-scoped, correctly, because
// the Director's prompt says "already made in this scene" and means it — but AllowedMoves was
// reading the same window, so `patient` was false on the first beat of every scene in the
// game. The four moves that actually take something away were unreachable there, and a scene
// rarely holds PatienceLimit beats before the curtain wipes them.
//
// The reported symptom was a monster foreshadowed across three scenes that never once arrived.
// Three scenes of soft beats, and a fuse that could not count past one.
func TestPatienceSurvivesTheCurtain(t *testing.T) {
	_, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}

	// Two soft beats, then the scene ends, then a third in the scene that follows. The world
	// has been patient for three beats; the player has merely watched a curtain come down.
	soft := []string{"show-a-sign-of-an-approaching-threat", "reveal-an-unwelcome-truth"}
	for _, move := range soft {
		scene, err := st.CurrentScene(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.AppendTurn(ctx, store.TurnDraft{
			CampaignID: c.ID, SceneID: scene.ID,
			Role: store.RoleNarrator, Content: "Something is said.", Move: move,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.EndScene(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	next, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendTurn(ctx, store.TurnDraft{
		CampaignID: c.ID, SceneID: next.ID,
		Role: store.RoleNarrator, Content: "A new scene opens.", Move: "a-quiet-moment",
	}); err != nil {
		t.Fatal(err)
	}

	// The window the Director's prompt reads is still this scene's, and still holds one beat:
	// that half is correct and must not change, or the prompt starts telling the model not to
	// repeat a move made before a boundary the player has been shown.
	inScene, err := st.RecentMoves(ctx, c.ID, next.ID, RecentBeats)
	if err != nil {
		t.Fatal(err)
	}
	if len(inScene) != 1 {
		t.Errorf("the Director's prompt reached back across the curtain: %v", inScene)
	}

	// The window the RULE reads is the campaign's, and holds all three.
	pacing, err := st.PacingMoves(ctx, c.ID, RecentBeats)
	if err != nil {
		t.Fatal(err)
	}
	if len(pacing) != 3 {
		t.Fatalf("the pacing rule saw %v, not the three beats behind it", pacing)
	}

	// Same evidence as the test above: a move carrying a condition on a bandless turn can have
	// arrived by no route but the fuse.
	allowed := agents.AllowedMoves(agents.BandKey(rules.Miss, false), pacing, agents.PaceEven)
	costly := 0
	for _, slug := range allowed {
		if agents.MoveCondition(slug) != "" {
			costly++
		}
	}
	if costly == 0 {
		t.Errorf("three soft beats across a scene boundary bought no pressure: %v — a threat "+
			"built up over several scenes is still forgotten at every curtain", allowed)
	}
}

// The scene on screen has to carry the pace the engine reads, and this catches both ways it
// could not.
//
// store.CurrentScene returns a HAND-BUILT struct rather than a re-read of the row it just
// inserted, so a new column can be present in both SELECTs, correct in the database, and still
// arrive empty at the first reader after a scene opens — which is openScene's own, on the very
// next line of the close. And the column's default is a literal in migration 023 while the
// vocabulary lives in Go, because internal/store does not import internal/agents and must not
// start. Nothing but a test spanning both packages can see either drift.
func TestANewSceneCarriesThePaceTheEngineReads(t *testing.T) {
	_, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}

	scene, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if scene.Pace != agents.PaceEven {
		t.Fatalf("a freshly opened scene carries pace %q, want %q — either the hand-built "+
			"struct forgot the field or migration 023's default has drifted from the Go "+
			"vocabulary", scene.Pace, agents.PaceEven)
	}

	// And the same row read back through the other SELECT agrees.
	all, err := st.Scenes(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 || all[0].Pace != agents.PaceEven {
		t.Errorf("the journal's read of the same scene disagrees: %+v", all)
	}

	// A pace the player set survives the round trip, and reaches the rule as itself.
	if err := st.SetScenePace(ctx, c.ID, scene.ID, agents.PacePressing); err != nil {
		t.Fatal(err)
	}
	again, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Pace != agents.PacePressing {
		t.Errorf("the pace did not survive the write: %q", again.Pace)
	}
	// The proof that it is the pace the ENGINE reads and not merely a string on a row: one
	// soft beat is enough to press at this pace and is not at an even one.
	oneSoft := []string{"a-quiet-moment"}
	costly := func(allowed []string) bool {
		for _, slug := range allowed {
			if agents.MoveCondition(slug) != "" {
				return true
			}
		}
		return false
	}
	if !costly(agents.AllowedMoves(agents.BandKey(rules.Miss, false), oneSoft, again.Pace)) {
		t.Error("the stored pace bought nothing when the rule read it back")
	}
}
