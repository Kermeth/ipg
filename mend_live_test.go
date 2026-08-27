package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/rules"
	"ipg/internal/store"
)

// The reported defect, end to end, reconstructed from the campaign it happened in.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveMendEndToEnd -v
//
// A player asked a healer to tend a wound. The line routed to npc_talk, she answered in prose
// that she would tend it, and nothing rolled — so `wounded` stayed on him for twenty-eight
// turns and two scenes while the fiction described him mending. Three separate things had to be
// true for that, and all three were:
//
//   - the router sent a spoken request to dialogue, because the player had spoken;
//   - resolveCheck hardcoded the player as the actor, so the only roll it could have built was
//     the player healing himself;
//   - and the referee's grammar had no removal in it at all, so even a perfect roll could not
//     lift a condition. `wounded` is until-healed, which ExpiresAt never clears, and the only
//     removal path in the app was the character sheet's manual button.
//
// This asserts the first two and reports the third, because whether the dice let the heal land
// on any given turn is the dice's business — the point of the change is that it can now fail
// as well as work.
func TestLiveMendEndToEnd(t *testing.T) {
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
		Name: "The Hollow Crown", CharacterName: "Trancos",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}
	sera, err := st.CreateNPC(ctx, c.ID, "Seraphina",
		"A caring and protective guardian of the enchanted forest.", "Warm and unhurried.")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetNPCState(ctx, store.NPCState{
		EntityID: sera.ID, LongTermGoal: "Keep the forest whole",
		ShortTermGoal: "Get Trancos back on his feet", GoalStatus: store.GoalActive,
		Disposition: 2, DispositionReason: "He spared the grove",
	}); err != nil {
		t.Fatal(err)
	}
	// The wound he has been carrying, and the thing no roll could ever take off him.
	if _, err := st.AddTag(ctx, c.ID, rules.Tag{
		OwnerID: pc.ID, Slug: "wounded", Label: "wounded",
		Polarity: -1, Scope: rules.ScopeUntilHealed,
	}); err != nil {
		t.Fatal(err)
	}

	scene, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Presence is read off the scene's own prose, so an opening beat is what puts her in it.
	if _, err := st.AppendTurn(ctx, store.TurnDraft{
		CampaignID: c.ID, SceneID: scene.ID, Role: store.RoleNarrator,
		Content: "*The cellar smells of damp earth.* *Seraphina sits upright on a crate, " +
			"watching the door while Trancos leans against the cold stone, a blood-soaked rag " +
			"pressed to his side.*",
	}); err != nil {
		t.Fatal(err)
	}

	// The player's line, verbatim from the campaign this came from.
	const ask = `"I might need some healing..." *I let her check my wounded arm*`

	var rolls, byHer, seen, made int
	var healed bool
	for attempt := range 4 {
		made++
		if _, err := session.Submit(ctx, c.ID, ask, ""); err != nil {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
		turns, err := st.SceneTurns(ctx, c.ID, scene.ID, 100)
		if err != nil {
			t.Fatal(err)
		}
		// EVERY new row, not just the last one. One player line is no longer one reply: when
		// the Director lets somebody answer, the beat is a narration carrying the roll AND an
		// NPC row after it — so reading only the final turn finds a row with no dice on it and
		// reports the check as never having happened. That misreading is what made this look
		// like a routing failure, and it alternated exactly as the voice budget does. The router was
		// right eighteen times out of eighteen on this line.
		var rolled *store.Turn
		for i := seen; i < len(turns); i++ {
			turn := turns[i]
			if turn.Role == store.RolePlayer {
				continue
			}
			if turn.Roll != nil {
				rolled = &turns[i]
			}
			t.Logf("attempt %d  [%s/%s] %s", attempt, turn.Role, turn.Speaker, turn.Outcome)
			if turn.Effects != "" {
				t.Logf("           effects: %s", strings.SplitN(turn.Effects, "\n", 2)[0])
			}
			t.Logf("           %s", turn.Content)
		}
		seen = len(turns)

		if rolled != nil {
			rolls++
			if rolled.Roll.Actor == "Seraphina" {
				byHer++
			}
			t.Logf("attempt %d  ROLL kind=%s actor=%q target=%q",
				attempt, rolled.Roll.Kind, rolled.Roll.Actor, rolled.Roll.Target)
		} else {
			t.Logf("attempt %d  NO ROLL", attempt)
		}

		// Any rung, not just the one he started with: a partial can trade `wounded` for
		// `badly-wounded`, which is a real outcome and emphatically not "healed".
		tags, _ := st.EffectiveTags(ctx, c.ID, pc.ID)
		if !hurt(tags) {
			healed = true
			t.Logf("           nothing is left on him after %d attempt(s)", attempt+1)
			break
		}
	}

	// The two things that were structurally impossible, and are the point of the change.
	if rolls == 0 {
		t.Error("four requests for healing and not one roll: a spoken request still never " +
			"reaches the referee")
	}
	if byHer == 0 {
		t.Error("every roll was the player's: an NPC still cannot be the one attempting " +
			"something, so the healer is not the one who succeeds or fails")
	}
	// Reported, not asserted. Whether any given roll lands is the dice's business, and a heal
	// that CAN fail is the thing that was asked for — a test that demanded success would be
	// asserting the opposite.
	t.Logf("SUMMARY: %d of %d attempts rolled, %d of those were Seraphina's, healed=%v",
		rolls, made, byHer, healed)
	if !healed {
		t.Log("she did not manage it in four tries; the wound is still there, which is a " +
			"legitimate outcome and was not reachable before")
	}
}

func hurt(tags []rules.Tag) bool {
	for _, tg := range tags {
		switch tg.Slug {
		case "grazed", "wounded", "badly-wounded", "down", "bleeding":
			return true
		}
	}
	return false
}
