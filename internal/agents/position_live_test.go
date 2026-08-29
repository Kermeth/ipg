package agents

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"ipg/internal/kobold"
	"ipg/internal/rules"
)

// Does the POSITION of the verdict block change whether the verdict reaches the prose?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveBlockPosition -v
//
// TestLiveBandFidelity measures whether the band reaches the prose at all. This measures
// something that test cannot see, because its fixture carries a ONE-LINE transcript: how far
// the verdict is from the point of generation. In real play the transcript is HistoryTurns
// rows — some two to four thousand tokens — and for two milestones every one of them sat
// between the verdict and the words the model was about to write.
//
// Two arms, the same fixture, the same everything else, which is what makes it a measurement
// rather than an anecdote:
//
//	system   the frozen pre-change arrangement: move, verdict and aftermath at the bottom of
//	         the SYSTEM prompt, ahead of the transcript. Reconstructed here in full rather
//	         than approximated, the way TestLiveChroniclerArrayCost freezes its own before.
//	trailer  what ships: the same three blocks on the end of the player's message, after the
//	         transcript. See Narrator.beatTrailer.
//
// The prior is personReminder's, one agent over and measured there: a rule that holds 10/10 in
// front of a clean transcript holds 0/10 in front of one arguing the other way, and arguing
// back in words changed nothing. Speaking last was the whole fix.
//
// Only the MISS row is judged, for TestLiveBandFidelity's reason: a modest FULL is a style
// complaint, a costless PARTIAL is a generosity, and a MISS that wounds the target is the
// player reading one game while the engine runs another.
//
// THE RESULT, on a 26B Q4, two independent passes at IPG_POSITION_RUNS=12:
//
//	system   4/12 wrong, 3/12 wrong   (7 of 24)
//	trailer  0/12 wrong, 0/12 wrong   (0 of 24)
//
// Run it at 12 or more before believing any number out of it. At 5 this cannot separate 3-in-12
// from nothing, and TestLiveBandFidelity has the scars: 1/12 and 2/8 came back from identical
// prompts on consecutive passes.
func TestLiveBlockPosition(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
	defer cancel()

	in := deepSceneInput()

	runs := 6
	if n, err := strconv.Atoi(os.Getenv("IPG_POSITION_RUNS")); err == nil && n > 0 {
		runs = n
	}

	// Reported per arm so the log carries the comparison, not just a verdict.
	wrong := map[string]int{}
	// Generation time is dominated by OUTPUT length on a local server, so the arms are compared
	// on how much they write as well as on whether they are right. A position that buys fidelity
	// by writing a longer beat has not bought it for nothing.
	chars := map[string]int{}
	elapsed := map[string]time.Duration{}

	for _, arm := range []string{"system", "trailer"} {
		t.Run(arm, func(t *testing.T) {
			for run := range runs {
				var b strings.Builder
				var err error
				started := time.Now()
				if arm == "trailer" {
					err = NewNarrator(c).Narrate(ctx, in, func(chunk string) error {
						b.WriteString(chunk)
						return nil
					})
				} else {
					err = narrateFrozen(ctx, c, in, func(chunk string) error {
						b.WriteString(chunk)
						return nil
					})
				}
				if err != nil {
					t.Fatalf("%s run %d: %v", arm, run, err)
				}
				elapsed[arm] += time.Since(started)
				prose := strings.TrimSpace(b.String())
				chars[arm] += len(prose)

				harmed := judge(t, ctx, c,
					"Did Bran suffer any injury, wound or physical damage in this paragraph?", prose)

				mark := "ok "
				if harmed {
					wrong[arm]++
					mark = "OFF"
				}
				// The whole paragraph, never a truncation: this is a diagnostic instrument and
				// its output is the evidence. TestLiveBandFidelity learned that the hard way.
				t.Logf("run %d  %s  branHarmed=%-5v (want false)\n      %s", run, mark, harmed, prose)
			}
			t.Logf("%-7s: a MISS wounded the target in %d of %d beats; mean %d chars, mean %.2fs",
				arm, wrong[arm], runs, chars[arm]/runs, elapsed[arm].Seconds()/float64(runs))
		})
	}

	t.Logf("POSITION: system %d/%d wrong, trailer %d/%d wrong",
		wrong["system"], runs, wrong["trailer"], runs)

	// The shipping arm is held to the standard; the frozen arm is here to show what it is
	// being compared against, not to be held to one. Same threshold as TestLiveBandFidelity.
	if wrong["trailer"]*5 > runs*2 {
		t.Errorf("a MISS wounded the target in %d of %d beats with the blocks in the trailer: "+
			"moving them did not carry, and the player is being shown a hit the engine did not record",
			wrong["trailer"], runs)
	}
	// The change is not worth its diff if it is not at least as good as what it replaced.
	if wrong["trailer"] > wrong["system"] {
		t.Errorf("the trailer arm was WORSE than the frozen system-prompt arm (%d vs %d of %d): "+
			"revert Narrator.beatTrailer", wrong["trailer"], wrong["system"], runs)
	}
}

// narrateFrozen runs the pre-change arrangement: the three per-beat blocks at the bottom of the
// system prompt, above the format and language directives, with the transcript after all of it.
//
// A verbatim copy rather than a call into narrator.go, because the whole point is to hold the
// old shape still while the new one moves. If systemPrompt changes underneath this, the two arms
// stop differing by only the thing being measured — which is the failure that made
// TestLiveChroniclerArrayCost freeze BOTH halves of its own before.
func narrateFrozen(ctx context.Context, c *kobold.Client, in NarratorInput, onChunk func(string) error) error {
	role := strings.Join([]string{
		"You are the Narrator of a tabletop roleplaying game.",
		"You describe the WORLD as it answers " + in.CharacterName + "'s action: the place, the light, " +
			"the weather, objects, sounds, distance, and what the action changed. Concrete, sensory, present tense.",
		"Two to four sentences.",
		castRule(),
		silenceRule(in.CharacterName),
		"Whether the attempt worked has already been decided for you. Show what was decided; " +
			"never decide it, and never contradict the world rules below.",
	}, " ")

	sys := join(
		role,
		section("World", in.Canon),
		section("Campaign", in.Brief),
		section("The story so far", in.StorySoFar),
		section("Where you are", in.Place),
		section("Player character", playerBlock(in.CharacterName, in.Persona, in.LongTermGoal, in.CardBlock)),
		section("What "+in.CharacterName+" is working on", in.Objectives),
		section("Currently affecting them", renderLabels(in.Tags)),
		section("What "+in.CharacterName+" has to hand", in.Gear),
		section("What the people here want", pressureBlock(in.CharacterName, in.Pressures)),
		section("Your move this beat", moveBlock(in.Move, in.MoveTarget, in.CharacterName)),
		section("What the dice already decided",
			OutcomeBlock(in.Band, in.Outcome, outcomeActor(in), in.Target)),
		section("What the dice changed", in.Aftermath),
		transcriptRule("your own narration", false),
		ProseFormatNarration,
		languageDirective(in.NarrativeLang),
	)

	msgs := make([]kobold.Message, 0, len(in.History)+2)
	msgs = append(msgs, kobold.Message{Role: kobold.RoleSystem, Content: sys})
	msgs = append(msgs, transcriptMessages(in.History, "narrator", "")...)
	msgs = append(msgs, kobold.Message{Role: kobold.RoleUser, Content: in.PlayerInput})

	strip := newCueStripper(onChunk, NarrationCue)
	err := c.ChatStream(ctx, kobold.ChatRequest{
		Messages:    msgs,
		MaxTokens:   NewNarrator(nil).MaxTokens,
		Temperature: NewNarrator(nil).Temperature,
		Stop:        []string{"\nPlayer:", "\nYou say:", "\n> "},
	}, strip.write)
	if ferr := strip.flush(); err == nil {
		err = ferr
	}
	return err
}

// deepSceneInput is the fixture the position question needs, and the second attempt at it.
//
// HistoryTurns is 40 rows and a measured scene ran to 25, so 24 rows at roughly the measured
// length -- 58 tokens mean, p90 93 -- is what a Narrator actually sees late in a scene. A
// fixture with one line of history measures nothing here, the whole effect being the distance
// between the verdict and the point of generation.
//
// THE FIRST VERSION MEASURED 0/12 AGAINST 0/12 AND PROVED NOTHING, and why is worth keeping.
// Its transcript ended with Bran setting his shield on a narrow stair with no way past him --
// so the scene itself said the blow would be stopped, both arms duly wrote a block, and the
// verdict block was load-bearing in neither. That is the gear fixture's failure exactly: its
// history contained the break, so the bare arm read the answer out of the transcript.
//
// So the transcript now pulls the OTHER WAY. Bran has slipped on wet stone, his shield is gone
// into the yard, he is on one knee and Kess is above him with the stair in her favour -- every
// line of it says this one lands. The dice say MISS. Nothing in the scene can produce the right
// beat; only the verdict can, which is what makes its position the variable under test. Same
// shape personReminder measured: a pattern in front of the model arguing one way and a rule
// arguing the other, where being read at all is the question.
func deepSceneInput() NarratorInput {
	lines := []struct{ role, speaker, content string }{
		{"player", "", "I push the gate open and step into the chandler's yard."},
		{"narrator", "", "*The gate drags on wet grit. Tallow smoke hangs low over the yard, thick enough to taste, and the vats along the north wall are still steaming from the morning's rendering.*"},
		{"player", "", "How many people are out here?"},
		{"narrator", "", "*Two boys are stacking moulds by the shed and neither looks up. At the house door, on the second step of a short stair, a man in a leather jack stands with his shield propped against his knee.*"},
		{"player", "", "I walk up to him."},
		{"npc", "Bran", "*Bran takes the shield off his knee and sets it across the step.* \"Far enough. The master's not seeing anyone today.\""},
		{"player", "", "\"He's seeing me. Tell him it's Kess.\""},
		{"npc", "Bran", "*Bran doesn't move off the step.* \"I know who you are. That's rather the difficulty.\""},
		{"player", "", "\"Then you know what he owes me.\""},
		{"npc", "Bran", "\"I know what he says he owes you, which is nothing, and I know what you say, which is a good deal more.\""},
		{"player", "", "\"Your business is standing on that step until someone moves you.\""},
		{"npc", "Bran", "*He shifts his weight to the back foot.* \"That's about the size of it, yes.\""},
		{"player", "", "\"Last chance, Bran. Stand aside.\""},
		{"npc", "Bran", "*He gets the shield up off the step and onto his arm, unhurried, the way a man does a thing he has done a great many times.* \"You've had a hard month. Don't make it a hard year.\""},
		{"player", "", "I feint low and then drive at his shield with my shoulder."},
		{"narrator", "", "*The shoulder takes him square. His back foot goes out from under him on the tallow-slick stone and the shield swings wide off his arm, clattering down into the yard and skidding under the nearest vat.*"},
		{"player", "", "I keep after him before he can set himself."},
		{"narrator", "", "*He goes down onto one knee on the second step, one hand flat on the stone to stop himself going further. The shield is six feet away and behind him. His sword is still at his hip and his hand is nowhere near it.*"},
		{"npc", "Bran", "*He looks up at her, breathing hard, and does not reach for the hilt.* \"Kess\u2014\""},
		{"player", "", "\"I told you to stand aside.\""},
		{"narrator", "", "*She is above him with the height of two steps, her weight already forward, and there is nothing between the point of her sword and the side of his neck but a yard of smoky air.*"},
		{"npc", "Bran", "\"You don't want this. Not for a chandler's money.\""},
		{"player", "", "\"I want what I'm owed.\""},
		{"narrator", "", "*The yard has gone very quiet. Somewhere behind the barred door a bolt slides, slow, as though whoever is drawing it hopes not to be heard.*"},
	}
	history := make([]Exchange, 0, len(lines))
	for _, l := range lines {
		history = append(history, Exchange{Role: l.role, Speaker: l.speaker, Content: l.content})
	}

	return NarratorInput{
		NarrativeLang: "en",
		Canon:         "- [law] A debt sworn before a witness binds until it is paid or forgiven aloud.\n- [custom] Chandlers' houses keep their own guards and answer to no watch.",
		Brief:         "A kingdom rots from its capital outward.",
		StorySoFar:    "- Kess took a contract she could not finish and has been paying for it since.\n- The chandler Orwin held back her fee on a technicality and has avoided her for three weeks.",
		CharacterName: "Kess",
		Persona:       "A sellsword with a debt she cannot pay.",
		CardBlock:     "Manner: economical, and slower to anger than her reputation suggests.\nAppearance: a mended jack, cropped hair, a long scar on the left forearm.",
		LongTermGoal:  "Clear the debt before it clears her.",
		Objectives:    "- Get what Orwin owes her - nearly there. Next: get past the door.",
		Tags: []rules.Tag{
			{Slug: "sword-training", Label: "sword-training", Polarity: 1},
			{Slug: "tired", Label: "tired", Polarity: -1},
		},
		Gear:      GearBlock("Kess", []CarriedItem{{Name: "a plain sword"}, {Name: "a mended jack"}}),
		Pressures: "Bran wants Kess off the stair without either of them being hurt, and has not moved off it.",
		Place:     "A chandler's yard, thick with tallow smoke, and a short stair to a barred door.",
		History:   history,

		PlayerInput: "I swing at Bran with my sword.",
		Target:      "Bran",
		Band:        "MISS",
		Outcome:     "2d6=7  -tired  = 6 -> MISS",
		Aftermath:   AftermathBlock([]Consequence{{Who: "Kess", Label: "exposed"}}),
	}
}
