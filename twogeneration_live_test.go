package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/store"
)

// What a narrated turn actually costs now that somebody may answer it.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveNarratedTurnCost -v
//
// Once the Narrator stopped writing everyone's dialogue, a narrated beat somebody answers
// became TWO prose generations on a server that does one thing at a time — the Director's
// choice, the Narrator's paragraph, then the character's line out of their own digest. The
// design note put that at roughly 10s against 5s and said so as an estimate: no live test
// timed the two-generation turn, and how often the Director names somebody once it is allowed
// to is exactly the number that decides whether the ceiling is 10s or 7s on average.
//
// This is that number. Nothing here asserts a rate — the right one is a judgement, and the
// prompt spends most of its words arguing for silence rather than for a quota. What is
// asserted is the ceiling on a single turn, and the rule that rations it: voiceSlots caps a
// beat at MaxVoices lines, so a beat holding more than that means the budget is not being
// enforced and every turn in the game has just acquired another generation.
//
// That assertion used to be "never two NPC rows back to back", which was the old boolean rule
// read off the transcript. Two in a beat is now the POINT — a scene with three people in it
// sounded like a scene with one — so what is guarded is the cap rather than the adjacency.
func TestLiveNarratedTurnCost(t *testing.T) {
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
		Name: "The Hollow Crown", CharacterName: "Kess",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Two people with wants, because a scene with nobody in it has nobody to answer and would
	// measure the cheap case and report it as the average.
	for _, npc := range []struct{ name, persona, voice, long, short string }{
		{"Sera Vane", "A harbour factor with a ledger she wants back.", "Clipped.",
			"Keep the harbour books out of guild hands", "Get the ledger back from Kess"},
		{"Torvin", "A greying smith working off a debt he did not incur.", "Blunt.",
			"Reclaim his family's forge", "Find out what the guild offered"},
	} {
		made, err := st.CreateNPC(ctx, c.ID, npc.name, npc.persona, npc.voice)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.SetNPCState(ctx, store.NPCState{
			EntityID: made.ID, LongTermGoal: npc.long, ShortTermGoal: npc.short,
			GoalStatus: store.GoalActive,
		}); err != nil {
			t.Fatal(err)
		}
	}

	// The scene opens with a beat that has both of them standing in it, and that is not
	// scene-setting for the reader — it is load-bearing for the measurement.
	//
	// There is no presence model. presentIn approximates the room as whoever has SPOKEN in
	// this scene or been NAMED by its prose, and it reads the turns from before the current
	// input. A campaign whose transcript is empty therefore has nobody present, so nobody to
	// press with, so nothing for the Director to name — and because the Narrator is then
	// never given a cast either, the prose does not name them on the next turn, and the scene
	// stays empty of people who are in fact standing in it. Measured cold, this fixture
	// returned "somebody answered on 0 of 6" and the reason was that the second generation
	// was structurally unreachable, not that the model chose silence. A real campaign is
	// never cold here: EndScene has the Narrator open every scene, and that beat names people.
	scene, err := st.CurrentScene(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendTurn(ctx, store.TurnDraft{
		CampaignID: c.ID, SceneID: scene.ID, Role: store.RoleNarrator,
		Content: "*The back room of the counting house smells of wet rope.* " +
			"*Sera Vane has the ledger open in front of her and has not looked up.* " +
			"*Torvin stands by the door with his arms folded, waiting for somebody to say something.*",
	}); err != nil {
		t.Fatal(err)
	}

	// Deliberately none of these is a check and none is addressed at anybody: a check adds the
	// referee's call and a named addressee skips the Director entirely, and either would be
	// measuring a different turn.
	inputs := []string{
		"I set the ledger down on the table between us and take my hand off it.",
		"I look around the room for the other way out.",
		"I count what is left in my purse without taking it out.",
		"I watch Sera's hands rather than her face.",
		"I let the silence run and wait for Torvin to fill it.",
		"I move to put my back to the wall.",
	}

	var answered, narratedOnly []time.Duration
	for _, input := range inputs {
		// Who the turn about to run thinks is in the room, read the same way the turn reads
		// it. Logged rather than asserted: an empty room is a legitimate scene, but it makes
		// every number below meaningless, and without this the symptom is a silent zero.
		before, err := st.SceneTurns(ctx, c.ID, scene.ID, HistoryTurns)
		if err != nil {
			t.Fatal(err)
		}
		present := session.presentIn(ctx, c.ID, "", before, MaxPressures)

		start := time.Now()
		turn, err := session.Submit(ctx, c.ID, input, "")
		took := time.Since(start)
		if err != nil {
			t.Fatalf("%q: %v", input, err)
		}
		if turn.Role == store.RoleNPC {
			answered = append(answered, took)
			t.Logf("%-62s %8v  present=%d  answered by %s",
				input, took.Round(time.Millisecond), len(present), turn.Speaker)
		} else {
			narratedOnly = append(narratedOnly, took)
			t.Logf("%-62s %8v  present=%d  narration only",
				input, took.Round(time.Millisecond), len(present))
		}
		// One turn is one turn. A player watching a spinner does not care about the average.
		if took > 25*time.Second {
			t.Errorf("%q took %v, which is past anything a turn loop can carry", input, took)
		}
	}

	mean := func(ds []time.Duration) time.Duration {
		if len(ds) == 0 {
			return 0
		}
		var sum time.Duration
		for _, d := range ds {
			sum += d
		}
		return (sum / time.Duration(len(ds))).Round(time.Millisecond)
	}
	all := append(append([]time.Duration{}, answered...), narratedOnly...)
	t.Logf("SOMEBODY ANSWERED on %d of %d narrated turns", len(answered), len(inputs))
	t.Logf("MEAN: answered %v (n=%d), narration only %v (n=%d), overall %v",
		mean(answered), len(answered), mean(narratedOnly), len(narratedOnly), mean(all))

	// The rationing rule, read back off the transcript rather than off voiceSlots' unit test:
	// this is the only place it is exercised through the whole turn loop. A beat runs from one
	// player line to the next, and no beat may hold more than MaxVoices character lines.
	turns, err := st.RecentTurns(ctx, c.ID, 100)
	if err != nil {
		t.Fatal(err)
	}
	inBeat := 0
	for _, turn := range turns {
		switch turn.Role {
		case store.RolePlayer:
			inBeat = 0
		case store.RoleNPC:
			inBeat++
			if inBeat > MaxVoices {
				t.Errorf("a beat holds %d answers against a budget of %d, so voiceSlots is not "+
					"rationing anything: %q", inBeat, MaxVoices, turn.Content)
			}
		}
	}
}
