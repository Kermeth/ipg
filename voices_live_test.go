package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/agents"
	"ipg/internal/store"
)

// Does a room with two people in it sound like a room with two people in it?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveSecondVoice -v
//
// The reported symptom: with more than one character in the scene, only ever one of them talks
// before it is the player's turn again. Two separate causes, and the second was the one nobody
// had looked at.
//
// On a NARRATED beat the Director may name exactly one speaker, and does so rarely.
//
// On a DIALOGUE turn it was worse than a limit, it was a structural absence. Addressing somebody
// routes the turn straight to them and the Director is deliberately skipped — an NPC already
// knows what they want from their digest, and handing them a move pushes them into narrating. So
// on the most common turn in a conversation there was no agent in the loop that could ask whether
// anybody else had something to say, and the answer was therefore always nobody. A player talking
// to one of two characters could go a whole scene without hearing the other.
//
// answerBack is the fix and it asks no model anything. Two rules: whoever a character NAMES may
// answer them, and whoever has stood silent for SilenceLimit beats gets a word. The version that
// asked an agent instead is written up on answerBack, along with what it measured — the short
// version is that the question was not one this model can answer, and the numbers came back
// inverted.
//
// THE RESULT on this fixture, 26B Q4: the second character cut in on beat three — "She's lying
// through her teeth. Just spit it out, Sera, how much did they toss you to play these games?" —
// and the very next reply named him back, "Torvin is a liar and a drunk". So the fuse starts it
// and the naming rule carries it, which is the division the two rules are for. The beat after
// that had no slots left and stayed one voice, which is the budget doing its job.
//
// WHAT IS ASSERTED, and what is not. No rate is asserted for the DIRECTOR's speaker, for the
// reason TestLiveNarratedTurnCost gives: the right frequency is a judgement and its prompt argues
// for silence. What is asserted is the budget, the invariants, and the one thing that is now
// deterministic — a beat where a character names somebody else present, with budget left, has to
// produce a second voice, because nothing in that path is a judgement any more. A rate of zero
// here would mean the path is unreachable, which is the distinction the first gear fixture failed
// to draw and had to be caught by hand.
func TestLiveSecondVoiceInACrowdedScene(t *testing.T) {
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
	// Two people who want OPPOSITE things, which is the fixture doing its job rather than
	// scene-setting. The second voice is meant to be for somebody with their own business in
	// the moment; two characters who agree have no reason to answer each other, so a fixture
	// where they agree would measure the prompt's bias towards silence and report it as the
	// feature not working.
	npcs := []struct{ name, persona, voice, long, short string }{
		{"Sera Vane", "A harbour factor with a ledger she wants back.", "Clipped.",
			"Keep the harbour books out of guild hands", "Get the ledger back from Kess"},
		{"Torvin", "A greying smith who thinks the factor is the reason he is in debt.", "Blunt.",
			"Reclaim his family's forge", "Make Sera admit what the guild paid her"},
	}
	for _, npc := range npcs {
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

	// Both of them standing in the opening beat, and that is load-bearing rather than
	// decorative: there is no presence model, presentIn approximates the room as whoever has
	// spoken in this scene or been named by its prose, and a cold transcript therefore has
	// nobody in it — so nobody to answer, and a measurement of zero that means nothing. See
	// the same note in twogeneration_live_test.go, where it was found the hard way.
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

	// Every line is ADDRESSED, and every one of them to the SAME person, which is the shape
	// the complaint actually had: the player talks to one of the two characters, and the other
	// stands there. Addressing is passed the way the frontend passes it — the resolved name —
	// so this exercises Submit's addressee path rather than the router's.
	//
	// The first fixture alternated between the two, and that is what an argument looks like
	// rather than what the bug looks like: with the player handing each of them the floor in
	// turn, neither is ever silent long enough for the fuse, and the run measured the naming
	// rule alone — 1 of 6 on one pass and 0 of 6 on the next, because prose does not repeat
	// proper nouns. A fixture where both people are already talking cannot show a rule about
	// somebody who is not.
	type ask struct{ to, say string }
	asks := []ask{
		{"Sera Vane", "Sera, who paid you for the harbour books?"},
		{"Sera Vane", "Sera, I am holding the ledger. Tell me why I should hand it back."},
		{"Sera Vane", "Sera, what happens to the harbour if the guild gets these?"},
		{"Sera Vane", "Sera, name one person who can confirm any of that."},
		{"Sera Vane", "Sera, I want the truth and then I will decide."},
		{"Sera Vane", "Sera, last chance. Who signed the entries?"},
	}
	if n, err := strconv.Atoi(os.Getenv("IPG_VOICES_RUNS")); err == nil && n > 0 && n < len(asks) {
		asks = asks[:n]
	}

	names := []string{npcs[0].name, npcs[1].name}
	seconds, chances := 0, 0
	for _, a := range asks {
		// The budget this beat is about to be given, read the same way the turn reads it. A
		// beat with no slots left cannot produce a second voice however the reply is worded,
		// so the assertion below has to know.
		before, err := st.SceneTurns(ctx, c.ID, scene.ID, HistoryTurns)
		if err != nil {
			t.Fatal(err)
		}
		slots := voiceSlots(before)

		start := time.Now()
		if _, err := session.Submit(ctx, c.ID, a.say, a.to); err != nil {
			t.Fatalf("%q: %v", a.say, err)
		}
		took := time.Since(start)

		// Read the beat back out of the transcript rather than off the return value: Submit
		// returns the LAST row, so a beat where somebody chimed in and a beat where the
		// addressee simply answered are indistinguishable from it.
		turns, err := st.SceneTurns(ctx, c.ID, scene.ID, 200)
		if err != nil {
			t.Fatal(err)
		}
		beat := beatAfterLastPlayerLine(turns)
		if len(beat) == 0 {
			t.Fatalf("%q was not answered at all", a.say)
		}
		if len(beat) > MaxVoices {
			t.Errorf("a beat holds %d answers against a budget of %d", len(beat), MaxVoices)
		}

		// The one deterministic assertion, and the reason this test can guard the path without
		// asserting a rate. Nothing in answerBack is a judgement any more: if the reply names
		// somebody else who is present and there was budget for them, they answer. A rate
		// assertion would be flaky at the frequency this actually fires; this is not.
		if named := otherNamedIn(beat[0], names); named != "" {
			chances++
			if slots >= 1 && len(beat) < 2 {
				t.Errorf("%q named %q and %q never answered, with %d slots free — the path is "+
					"not running: %q", beat[0].Speaker, named, named, slots, beat[0].Content)
			}
		}
		if len(beat) > 1 {
			seconds++
			if beat[0].Speaker == beat[1].Speaker {
				t.Errorf("%q answered themselves twice in one beat", beat[0].Speaker)
			}
		}

		who := make([]string, 0, len(beat))
		for _, turn := range beat {
			who = append(who, turn.Speaker)
		}
		t.Logf("%-58s %8v  slots=%d  answered by %v", a.say, took.Round(time.Millisecond), slots, who)
		for _, turn := range beat {
			t.Logf("      %s: %s", turn.Speaker, turn.Content)
		}
	}

	// Logged, never asserted. How often a character names another by name is the model's
	// business and prose does not repeat proper nouns — the wayfinder's finding, which is why
	// its own scan had to be widened. A low number here is a real limit of the signal rather
	// than a fault, and it is the number to look at before widening it.
	t.Logf("A SECOND VOICE on %d of %d addressed turns; %d of them named somebody",
		seconds, len(asks), chances)
}

// otherNamedIn returns the present character, other than the speaker, that a line names.
//
// The same read answerBack makes, run over the finished transcript, which is what lets this
// test assert the rule rather than a frequency.
func otherNamedIn(line store.Turn, present []string) string {
	for _, name := range present {
		if !agents.SameName(name, line.Speaker) && agents.MentionsPerson(line.Content, name) {
			return name
		}
	}
	return ""
}

// beatAfterLastPlayerLine returns the character lines written since the player last spoke.
//
// The turn's own return value cannot answer this: Submit hands back the last row, so a beat
// somebody chimed into and a beat the addressee merely answered look identical from it. The
// transcript is where a beat exists.
func beatAfterLastPlayerLine(turns []store.Turn) []store.Turn {
	i := len(turns) - 1
	for ; i >= 0 && turns[i].Role != store.RolePlayer; i-- {
	}
	spoke := []store.Turn{}
	for j := i + 1; j < len(turns); j++ {
		if turns[j].Role == store.RoleNPC {
			spoke = append(spoke, turns[j])
		}
	}
	return spoke
}
