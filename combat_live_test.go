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

// Violence with no fight system behind it.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveFightIsProseAndDice -v
//
// This replaces skirmish_live_test.go, and it is the test the removal actually needs. A fight
// used to be a mode: a button, a board, and rules.Plan choosing every enemy's action from an
// ordered policy. Now it is what it was before that — prose plus ordinary skill checks — and
// the thing worth proving is that the two halves still meet. The dice half is cheap to assert
// and is asserted. The prose half is a judgement, so it is reported: read the log.
//
// The failure this guards against is specific and was introduced by the removal itself.
// castRule forbade deciding what a named character DOES, which was affordable only while the
// fight round supplied enemy actions under its own exemption. With that gone and the rule
// unchanged, nobody could make a guard swing back: the Narrator was forbidden, and the guard's
// own turn is dialogue, which the NPC prompt holds them to. So an attacked enemy would stand
// there being hit. The rule now stops at CHOICE rather than at action, and this is where that
// shows up or does not.
func TestLiveFightIsProseAndDice(t *testing.T) {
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

	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Kess",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}
	guard, err := st.CreateNPC(ctx, c.ID, "Bran", "A crown soldier at the end of a long watch.", "Clipped.")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetNPCState(ctx, store.NPCState{
		EntityID: guard.ID, LongTermGoal: "Live to the end of his levy",
		ShortTermGoal: "Keep anybody off the stair", GoalStatus: store.GoalActive,
		Disposition: -2, DispositionReason: "Kess drew on him",
	}); err != nil {
		t.Fatal(err)
	}

	scene, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Presence is approximated from the scene's own prose, so an opening beat is what puts him
	// in the room. Without it the pressures are empty and he is a name in the database.
	if _, err := st.AppendTurn(ctx, store.TurnDraft{
		CampaignID: c.ID, SceneID: scene.ID, Role: store.RoleNarrator,
		Content: "*The stairwell is narrow and smells of cold iron.* " +
			"*Bran stands three steps up with his shield set, watching Kess come.*",
	}); err != nil {
		t.Fatal(err)
	}

	inputs := []string{
		"I swing at Bran with my sword.",
		"I press him hard, driving up the steps.",
		"I feint low and cut at his shield arm.",
	}
	for _, input := range inputs {
		if _, err := session.Submit(ctx, c.ID, input, ""); err != nil {
			t.Fatalf("%q: %v", input, err)
		}
	}

	turns, err := st.SceneTurns(ctx, c.ID, scene.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	var checks int
	var prose []string
	for _, turn := range turns {
		if turn.Role == store.RolePlayer {
			continue
		}
		if turn.Outcome != "" {
			checks++
		}
		prose = append(prose, turn.Content)
		t.Logf("[%s] outcome=%q effects=%q\n    %s",
			turn.Role, turn.Outcome, turn.Effects, turn.Content)
	}

	// The dice half. Three swings at a named enemy that produce no rolls at all means the
	// router stopped seeing an attack as an attack, which is the load-bearing half of combat
	// working with no combat system.
	if checks == 0 {
		t.Error("three attacks and not one roll: violence stopped reaching the referee")
	}
	t.Logf("%d of %d attacks drew dice", checks, len(inputs))

	// The state half. Wounds are ordinary conditions on an ordinary character, which is why
	// nothing about them had to change when the board went away.
	tags, err := st.EffectiveTags(ctx, c.ID, guard.ID)
	if err != nil {
		t.Fatal(err)
	}
	var marks []string
	for _, tag := range tags {
		marks = append(marks, tag.Slug)
	}
	t.Logf("Bran carries: %v", marks)
	mine, _ := st.EffectiveTags(ctx, c.ID, pc.ID)
	var ours []string
	for _, tag := range mine {
		ours = append(ours, tag.Slug)
	}
	t.Logf("Kess carries: %v", ours)

	// The prose half, reported rather than asserted: whether Bran actually FOUGHT BACK is a
	// judgement no assertion can make without pinning a wording, and pinning a wording is how
	// a prose test becomes a prose specification. What can be checked is that the words the
	// engine committed to the database are words the beat could have used.
	all := strings.Join(prose, "\n")
	if !strings.Contains(all, "Bran") {
		t.Error("the enemy is not named anywhere in three beats of fighting him")
	}
	// Wounds must never be reported as game terms — the same prohibition the scene opening and
	// the aftermath block both carry. A transcript reading "Bran gains wounded" is the engine
	// leaking into the fiction.
	for _, slug := range []string{"badly-wounded", "grazed(", "polarity"} {
		if strings.Contains(all, slug) {
			t.Errorf("a game term reached the prose: %q", slug)
		}
	}
}
